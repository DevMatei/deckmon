package main

import (
	"errors"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	clsidDeviceEnumerator = syscall.GUID{Data1: 0xbcde0395, Data2: 0xe52f, Data3: 0x467c, Data4: [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidDeviceEnumerator   = syscall.GUID{Data1: 0xa95664d2, Data2: 0x9614, Data3: 0x4f35, Data4: [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	iidSessionManager     = syscall.GUID{Data1: 0x77aa99a0, Data2: 0x1bd6, Data3: 0x484f, Data4: [8]byte{0x8b, 0xc7, 0x2c, 0x65, 0x4c, 0x9a, 0x9b, 0x6f}}
	iidSessionControl     = syscall.GUID{Data1: 0xbfb7ff88, Data2: 0x7239, Data3: 0x4fc9, Data4: [8]byte{0x8f, 0xa2, 0x07, 0xc9, 0x50, 0xbe, 0x9c, 0x6d}}
	iidEndpointVolume     = syscall.GUID{Data1: 0x5cdf2c82, Data2: 0x841e, Data3: 0x4546, Data4: [8]byte{0x97, 0x22, 0x0c, 0xf7, 0x40, 0x78, 0x22, 0x9a}}
	iidAudioClient        = syscall.GUID{Data1: 0x1cb9ad4c, Data2: 0xdbfa, Data3: 0x4c32, Data4: [8]byte{0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}}
	iidCaptureClient      = syscall.GUID{Data1: 0xc8adbd64, Data2: 0xe71e, Data3: 0x48a0, Data4: [8]byte{0xa4, 0xde, 0x18, 0x5c, 0x39, 0x5c, 0xd3, 0x17}}
)

// Windows can't add an audio output without a driver. Instead the current output is muted
// and what would have played there is recorded and sent to the phone.
type output struct {
	mu       sync.Mutex
	on       bool
	id       string
	device   *com
	volume   *com
	sessions *com
	wasMuted bool
	level    float32
	moved    time.Time
	turns    int
}

func (o *output) start() bool {
	comInit()
	o.unmuteLeftover()
	return true
}

func deviceEnumerator() (*com, error) {
	return createObject(&clsidDeviceEnumerator, &iidDeviceEnumerator)
}

func defaultDevice() (*com, string, error) {
	enum, err := deviceEnumerator()
	if err != nil {
		return nil, "", err
	}
	defer enum.release()
	var dev *com
	if err := enum.call(4, 0, 0, uintptr(unsafe.Pointer(&dev))); err != nil {
		return nil, "", err
	}
	var p uintptr
	if err := dev.call(5, uintptr(unsafe.Pointer(&p))); err != nil {
		dev.release()
		return nil, "", err
	}
	defer procTaskMemFree.Call(p)
	return dev, wideZ(p), nil
}

func activate(dev *com, iid *syscall.GUID) (*com, error) {
	var out *com
	err := dev.call(3, uintptr(unsafe.Pointer(iid)), 0x17, 0, uintptr(unsafe.Pointer(&out)))
	return out, err
}

func setMute(volume *com, on bool) error {
	v := uintptr(0)
	if on {
		v = 1
	}
	return volume.call(14, v, 0)
}

// Remembers which output was muted, so it can be undone after a crash or power cut.
func mutedFile() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "deckmon", "muted")
}

func (o *output) unmuteLeftover() {
	b, err := os.ReadFile(mutedFile())
	if err != nil {
		return
	}
	enum, err := deviceEnumerator()
	if err != nil {
		return
	}
	defer enum.release()
	var dev *com
	if enum.call(5, uintptr(unsafe.Pointer(utf16(string(b)))), uintptr(unsafe.Pointer(&dev))) != nil {
		return
	}
	defer dev.release()
	if volume, err := activate(dev, &iidEndpointVolume); err == nil {
		if setMute(volume, false) == nil {
			os.Remove(mutedFile())
		}
		volume.release()
	}
}

func (o *output) present() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.on
}

func (o *output) remove() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.on = false
	o.detach()
}

func (o *output) attach(dev *com, id string) error {
	volume, err := activate(dev, &iidEndpointVolume)
	if err != nil {
		dev.release()
		return err
	}
	o.device, o.volume, o.id = dev, volume, id
	o.sessions, _ = activate(dev, &iidSessionManager)
	var muted int32
	volume.call(15, uintptr(unsafe.Pointer(&muted)))
	o.wasMuted = muted != 0
	o.level = o.readLevel()
	o.turns++
	if !o.wasMuted {
		if f := mutedFile(); f != "" {
			os.MkdirAll(filepath.Dir(f), 0o755)
			os.WriteFile(f, []byte(id), 0o644)
		}
		return setMute(volume, true)
	}
	return nil
}

func (o *output) detach() {
	if o.volume == nil {
		return
	}
	if !o.wasMuted && setMute(o.volume, false) == nil {
		os.Remove(mutedFile())
	}
	o.volume.release()
	o.sessions.release()
	o.device.release()
	o.device, o.volume, o.sessions, o.id = nil, nil, nil, ""
	o.turns++
}

func (o *output) readLevel() (db float32) {
	o.volume.call(8, uintptr(unsafe.Pointer(&db)))
	return
}

// Windows unmutes when the volume goes up, so that is muted again.
// Unmuting without touching the volume means the user wants the sound back on the computer.
func (o *output) guard() {
	if o.volume == nil {
		return
	}
	if db := o.readLevel(); db != o.level {
		o.level, o.moved = db, time.Now()
	}
	var muted int32
	if o.volume.call(15, uintptr(unsafe.Pointer(&muted))) != nil || muted != 0 {
		return
	}
	if time.Since(o.moved) < time.Second {
		setMute(o.volume, true)
		return
	}
	o.on, o.wasMuted = false, false
	o.detach()
}

func (o *output) watch(poke func()) {
	for {
		time.Sleep(500 * time.Millisecond)
		if o.present() {
			poke()
		}
	}
}

func (o *output) poll() (playing, selected, ok bool) {
	dev, id, err := defaultDevice()
	if err != nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.on && id != o.id {
		o.detach()
		if err := o.attach(dev, id); err != nil {
			log.Printf("audio: %v", err)
			o.on = false
			o.detach()
		}
	} else {
		dev.release()
	}
	o.guard()
	return o.on && o.playing(), o.on, true
}

func (o *output) playing() bool {
	if o.sessions == nil {
		return false
	}
	list, err := o.sessions.get(5)
	if err != nil {
		return false
	}
	defer list.release()
	const active = 1
	for i := int32(0); i < list.int32(3); i++ {
		var s *com
		if list.call(4, uintptr(i), uintptr(unsafe.Pointer(&s))) != nil || s == nil {
			continue
		}
		hit := false
		if s.int32(3) == active {
			if s2, err := s.query(&iidSessionControl); err == nil {
				hit = int(s2.int32(14)) != syscall.Getpid()
				s2.release()
			}
		}
		s.release()
		if hit {
			return true
		}
	}
	return false
}

func (o *output) choose(on bool) func() {
	return func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if on == o.on {
			return
		}
		o.on = on
		if !on {
			o.detach()
			return
		}
		dev, id, err := defaultDevice()
		if err == nil {
			err = o.attach(dev, id)
		}
		if err != nil {
			log.Printf("audio: %v", err)
			o.on = false
			o.detach()
		}
	}
}

type loopback struct {
	out     *output
	client  *com
	packets *com
	turn    int
	left    []byte
	buf     []byte
	gain    float64
	checked time.Time
	closed  chan struct{}
	once    sync.Once
}

type waveFormat struct {
	tag, channels    uint16
	rate, bytes      uint32
	align, bits, ext uint16
}

func (o *output) capture() (io.ReadCloser, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.device == nil {
		return nil, errors.New("phone speaker is off")
	}
	client, err := activate(o.device, &iidAudioClient)
	if err != nil {
		return nil, err
	}
	const flags = 0x00020000 | 0x80000000 | 0x08000000 // loopback, convert to our format, good resampling
	const buffer = 200 * 10000
	format := waveFormat{1, 2, 48000, 192000, 4, 16, 0}
	if err = client.call(3, 0, flags, buffer, 0, uintptr(unsafe.Pointer(&format)), 0); err != nil {
		client.release()
		return nil, err
	}
	var packets *com
	if err = client.call(14, uintptr(unsafe.Pointer(&iidCaptureClient)), uintptr(unsafe.Pointer(&packets))); err == nil {
		err = client.call(10)
	}
	if err != nil {
		packets.release()
		client.release()
		return nil, err
	}
	return &loopback{out: o, client: client, packets: packets, turn: o.turns, closed: make(chan struct{})}, nil
}

func (l *loopback) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *loopback) Read(p []byte) (int, error) {
	for {
		select {
		case <-l.closed:
			return 0, l.end(io.EOF)
		default:
		}
		if time.Since(l.checked) > 100*time.Millisecond && !l.follow() {
			return 0, l.end(io.EOF)
		}
		if len(l.left) > 0 {
			n := copy(p, l.left)
			l.left = l.left[n:]
			return n, nil
		}
		if l.client == nil {
			return 0, io.EOF
		}
		if err := l.next(); err != nil {
			return 0, l.end(err)
		}
		if len(l.left) == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func (l *loopback) end(err error) error {
	if l.client != nil {
		l.client.call(11)
		l.packets.release()
		l.client.release()
		l.client, l.packets, l.left = nil, nil, nil
	}
	return err
}

// The recording is taken before the volume control, so the volume is applied here.
func (l *loopback) follow() bool {
	l.checked = time.Now()
	l.out.mu.Lock()
	defer l.out.mu.Unlock()
	if l.out.turns == l.turn {
		l.out.guard()
	}
	l.gain = math.Min(1, math.Pow(10, float64(l.out.level)/20))
	return l.out.turns == l.turn
}

func (l *loopback) next() error {
	var data uintptr
	var frames, flags uint32
	const empty, silent = 0x08890001, 2
	r, _, _ := syscall.SyscallN(l.packets.vtbl[3], uintptr(unsafe.Pointer(l.packets)),
		uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)), uintptr(unsafe.Pointer(&flags)), 0, 0)
	if uint32(r) == empty || check(r) == nil && frames == 0 {
		return nil
	}
	if err := check(r); err != nil {
		return err
	}
	n := int(frames) * 4
	if cap(l.buf) < n {
		l.buf = make([]byte, n)
	}
	l.left = l.buf[:n]
	if flags&silent != 0 {
		clear(l.left)
	} else {
		in := unsafe.Slice((*int16)(pointer(data)), n/2)
		out := unsafe.Slice((*int16)(unsafe.Pointer(&l.left[0])), n/2)
		for i, v := range in {
			out[i] = int16(float64(v) * l.gain)
		}
	}
	return l.packets.call(4, uintptr(frames))
}
