package main

import (
	"crypto/sha1"
	"encoding/hex"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	iidManagerStatics = syscall.GUID{Data1: 0x2050c4ee, Data2: 0x11a0, Data3: 0x57de, Data4: [8]byte{0xae, 0xd7, 0xc9, 0x7c, 0x70, 0x33, 0x82, 0x45}}
	iidStream         = syscall.GUID{Data1: 0xc, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellItem      = syscall.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
)

const (
	statusChanging = 2
	statusPlaying  = 4
	statusPaused   = 5
)

var (
	repeatNames = map[int32]string{0: "None", 1: "Track", 2: "Playlist"}
	repeatModes = map[string]uintptr{"loop_none": 0, "loop_track": 1, "loop_playlist": 2}
)

type cover struct {
	track   string
	key     string
	data    []byte
	reads   int
	checked time.Time
}

type mediaSource struct {
	manager   *com
	failUntil time.Time
	names     map[string]string
	cover     cover
}

func newMediaSource() mediaSource { return mediaSource{names: map[string]string{}} }

func (m *mediaState) sessions() []*com {
	if time.Now().Before(m.failUntil) || !hasDesktop() {
		return nil
	}
	if m.manager == nil {
		statics, err := activationFactory("Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager", &iidManagerStatics)
		if err == nil {
			m.manager, err = awaitResult(statics.get(6))
			statics.release()
		}
		if err != nil {
			m.manager = nil
			m.failUntil = time.Now().Add(15 * time.Second)
			return nil
		}
	}
	list, err := m.manager.get(7)
	if err != nil {
		m.manager.release()
		m.manager = nil
		return nil
	}
	defer list.release()
	var out []*com
	for i := int32(0); i < list.int32(7); i++ {
		var s *com
		if list.call(6, uintptr(i), uintptr(unsafe.Pointer(&s))) == nil && s != nil {
			out = append(out, s)
		}
	}
	return out
}

func releaseAll(list []*com) {
	for _, p := range list {
		p.release()
	}
}

func (m *mediaState) refresh() {
	m.poll.Lock()
	defer m.poll.Unlock()
	sessions := m.sessions()
	defer releaseAll(sessions)
	m.mu.Lock()
	current, held, before := m.bus, time.Now().Before(m.holdUntil), m.now
	m.mu.Unlock()

	var session *com
	var app string
	var status int32
	best := 0
	for _, s := range sessions {
		info, err := s.get(9)
		if err != nil {
			continue
		}
		st := info.int32(7)
		info.release()
		id := s.text(6)
		if st == statusChanging && id == current && before != nil && before.Playing {
			st = statusPlaying
		}
		rank := 0
		switch st {
		case statusPlaying:
			rank = 3
		case statusPaused, statusChanging:
			rank = 1
		default:
			continue
		}
		if id == current {
			rank++
			if held {
				rank = 5
			}
		}
		if rank > best {
			best, session, app, status = rank, s, id, st
		}
	}
	if session == nil {
		m.set(nil, "", "")
		return
	}

	props, err := awaitResult(session.get(7))
	if err != nil {
		return
	}
	defer props.release()
	now := &Media{
		Player:  m.identity(app),
		Playing: status == statusPlaying,
		Title:   props.text(6),
		Artist:  props.text(9),
		Album:   props.text(10),
	}
	if now.Artist == "" {
		now.Artist = props.text(8)
	}
	rate := 1.0
	if info, err := session.get(9); err == nil {
		readOptions(now, info)
		if r, err := info.get(10); err == nil {
			var v float64
			if r.call(6, uintptr(unsafe.Pointer(&v))) == nil && v > 0 {
				rate = v
			}
			r.release()
		}
		info.release()
	}
	if t, err := session.get(8); err == nil {
		readTimeline(now, t, rate)
		t.release()
	}
	if now.Title == "" {
		m.set(nil, app, "")
		return
	}
	m.set(now, app, m.coverKey(app+"\x00"+now.Title+"\x00"+now.Artist+"\x00"+now.Album, props))
}

func readOptions(now *Media, info *com) {
	controls, err := info.get(6)
	if err != nil {
		return
	}
	defer controls.release()
	if controls.bool(17) {
		if ref, err := info.get(11); err == nil {
			on := ref.bool(6)
			now.Shuffle = &on
			ref.release()
		}
	}
	if controls.bool(18) {
		if ref, err := info.get(9); err == nil {
			now.Loop = repeatNames[ref.int32(6)]
			ref.release()
		}
	}
}

func readTimeline(now *Media, t *com, rate float64) {
	const perMs = 10000
	start := t.int64(6)
	now.LengthMs = max(0, (t.int64(7)-start)/perMs)
	now.PositionMs = max(0, (t.int64(10)-start)/perMs)
	if now.Playing {
		ft := t.int64(11)
		updated := syscall.Filetime{LowDateTime: uint32(ft), HighDateTime: uint32(ft >> 32)}
		if since := time.Since(time.Unix(0, updated.Nanoseconds())); ft > 0 && since > 0 && since < 24*time.Hour {
			now.PositionMs += int64(float64(since.Milliseconds()) * rate)
		}
	}
	if now.LengthMs > 0 {
		now.PositionMs = min(now.PositionMs, now.LengthMs)
	}
}

// Players often publish the new title a moment before the new cover, so a fresh track is read a few times.
func (m *mediaState) coverKey(track string, props *com) string {
	c := &m.cover
	if c.track != track {
		c.track, c.reads = track, 0
	}
	if c.reads >= 5 && time.Since(c.checked) < 15*time.Second {
		return c.key
	}
	c.reads++
	c.checked = time.Now()
	data := readCover(props)
	key := ""
	if len(data) > 0 {
		h := sha1.Sum(data)
		key = hex.EncodeToString(h[:])
	}
	m.artMu.Lock()
	c.key, c.data = key, data
	m.artMu.Unlock()
	return key
}

func readCover(props *com) []byte {
	ref, err := props.get(15)
	if err != nil {
		return nil
	}
	defer ref.release()
	ras, err := awaitResult(ref.get(6))
	if err != nil {
		return nil
	}
	defer ras.release()
	var stream *com
	r, _, _ := procStreamOverRAS.Call(uintptr(unsafe.Pointer(ras)), uintptr(unsafe.Pointer(&iidStream)), uintptr(unsafe.Pointer(&stream)))
	if check(r) != nil || stream == nil {
		return nil
	}
	defer stream.release()
	var out []byte
	buf := make([]byte, 64<<10)
	for {
		var n uint32
		if stream.call(3, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n))) != nil {
			return nil
		}
		if n == 0 {
			return out
		}
		if out = append(out, buf[:n]...); len(out) > maxArt {
			return nil
		}
	}
}

// Called with artMu held.
func loadArt(key string) []byte {
	if media.cover.key != key {
		return nil
	}
	return media.cover.data
}

func (m *mediaState) identity(app string) string {
	if n, ok := m.names[app]; ok {
		return n
	}
	n := ""
	var item *com
	r, _, _ := procParsingName.Call(uintptr(unsafe.Pointer(utf16(`shell:AppsFolder\`+app))), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item)))
	if check(r) == nil && item != nil {
		var p uintptr
		if item.call(5, 0, uintptr(unsafe.Pointer(&p))) == nil {
			n = wideZ(p)
			procTaskMemFree.Call(p)
		}
		item.release()
	}
	if n == "" {
		n = app[strings.LastIndexByte(app, '!')+1:]
		n = tidyName(filepath.Base(n))
	}
	m.names[app] = n
	return n
}

func (m *mediaState) send(app, cmd string) {
	m.poll.Lock()
	defer m.poll.Unlock()
	sessions := m.sessions()
	defer releaseAll(sessions)
	for _, s := range sessions {
		if s.text(6) != app {
			continue
		}
		method, arg := 0, uintptr(0)
		switch cmd {
		case "play":
			method = 10
		case "pause":
			method = 11
		case "play_pause":
			method = 20
		case "next":
			method = 16
		case "prev":
			method = 17
		case "shuffle_on":
			method, arg = 23, 1
		case "shuffle_off":
			method = 23
		default:
			method, arg = 21, repeatModes[cmd]
		}
		var op *com
		var err error
		if method > 20 {
			err = s.call(method, arg, uintptr(unsafe.Pointer(&op)))
		} else {
			err = s.call(method, uintptr(unsafe.Pointer(&op)))
		}
		if err == nil && op != nil {
			await(op)
			op.release()
		}
		return
	}
}
