package main

import (
	"bufio"
	"encoding/json"
	"io"
	"log"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sinkName   = "deckmon_phone"
	sinkLabel  = "Phone speaker"
	pcmChunk   = 3840
	pcmQueue   = 15
	idleAfter  = 8 * time.Second
	unloadWait = 20 * time.Second
)

var audio *phoneAudio

type phoneAudio struct {
	srv    *server
	events chan struct{}
	stop   chan struct{}
	done   chan struct{}

	mu       sync.Mutex
	module   string
	previous string
	conn     net.Conn
	target   *client
	sent     map[*client]audioState
	lastSent time.Time
	lastUsed time.Time
	lastSeen time.Time
}

type audioState struct {
	Type     string `json:"type"`
	Ready    bool   `json:"ready"`
	Stream   bool   `json:"stream"`
	Selected bool   `json:"selected"`
}

type sinkInput struct {
	Index  int  `json:"index"`
	Sink   int  `json:"sink"`
	Corked bool `json:"corked"`
}

func newPhoneAudio(s *server) *phoneAudio {
	return &phoneAudio{srv: s, events: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}), sent: map[*client]audioState{}}
}

func pactl(args ...string) string {
	out, err := exec.Command("pactl", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func sinkIndex(name string) int {
	for _, l := range strings.Split(pactl("list", "short", "sinks"), "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[1] == name {
			n, _ := strconv.Atoi(f[0])
			return n
		}
	}
	return -1
}

func sinkInputs() (in []sinkInput) {
	json.Unmarshal([]byte(pactl("-f", "json", "list", "sink-inputs")), &in)
	return
}

func removeSinks() {
	for _, l := range strings.Split(pactl("list", "short", "modules"), "\n") {
		if strings.Contains(l, "sink_name="+sinkName) {
			pactl("unload-module", strings.Fields(l)[0])
		}
	}
}

func (a *phoneAudio) poke() {
	select {
	case a.events <- struct{}{}:
	default:
	}
}

func (a *phoneAudio) run() {
	defer close(a.done)
	if _, err := exec.LookPath("pactl"); err != nil {
		<-a.stop
		return
	}
	removeSinks()
	go a.watch()
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.stop:
			return
		case <-a.events:
		case <-t.C:
		}
		a.update()
	}
}

func (a *phoneAudio) close() {
	close(a.stop)
	<-a.done
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.module != "" {
		pactl("unload-module", a.module)
	}
}

func (a *phoneAudio) watch() {
	for {
		cmd := exec.Command("pactl", "subscribe")
		out, err := cmd.StdoutPipe()
		if err == nil && cmd.Start() == nil {
			sc := bufio.NewScanner(out)
			for sc.Scan() {
				if strings.Contains(sc.Text(), "sink-input") || strings.Contains(sc.Text(), "on server") {
					a.poke()
				}
			}
			cmd.Wait()
		}
		time.Sleep(3 * time.Second)
	}
}

func (a *phoneAudio) update() {
	clients := a.srv.snapshot()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(clients) == 0 {
		if a.module != "" && time.Since(a.lastSeen) > unloadWait {
			pactl("unload-module", a.module)
			a.module = ""
			log.Printf("audio: phone gone, output removed")
		}
		return
	}
	a.lastSeen = time.Now()
	if a.module != "" && sinkIndex(sinkName) < 0 {
		a.module = ""
	}
	if a.module == "" {
		a.module = pactl("load-module", "module-null-sink", "sink_name="+sinkName, "rate=48000", "channels=2",
			`sink_properties="device.description='`+sinkLabel+`' device.icon_name='phone' monitor.channel-volumes=true"`)
		if a.module == "" {
			return
		}
		log.Printf("audio: %q output added", sinkLabel)
	}

	index := sinkIndex(sinkName)
	for _, in := range sinkInputs() {
		if in.Sink == index && !in.Corked {
			a.lastUsed = time.Now()
		}
	}
	def := pactl("get-default-sink")
	if def != "" && def != sinkName {
		a.previous = def
	}

	live := map[*client]bool{}
	for _, c := range clients {
		live[c] = true
	}
	newest := clients[len(clients)-1]
	if !live[a.target] || a.target.ip == newest.ip {
		a.target = newest
	}
	for c := range a.sent {
		if !live[c] {
			delete(a.sent, c)
		}
	}
	wanted := time.Since(a.lastUsed) < idleAfter
	retry := wanted && a.conn == nil && time.Since(a.lastSent) > 2*time.Second
	for _, c := range clients {
		st := audioState{Type: "audio", Ready: true, Stream: wanted && c == a.target, Selected: def == sinkName}
		if a.sent[c] != st || retry {
			a.sent[c] = st
			a.lastSent = time.Now()
			c.send(jsonLine(st))
		}
	}
}

func (a *phoneAudio) choose(c *client, on bool) {
	a.mu.Lock()
	from, to := a.previous, sinkName
	if on {
		a.target = c
	} else {
		from, to = sinkName, a.previous
	}
	ready := a.module != "" && to != ""
	a.mu.Unlock()
	if !ready {
		return
	}
	pactl("set-default-sink", to)
	src := sinkIndex(from)
	for _, in := range sinkInputs() {
		if in.Sink == src {
			pactl("move-sink-input", strconv.Itoa(in.Index), to)
		}
	}
	a.poke()
}

func (a *phoneAudio) stream(conn net.Conn) {
	a.mu.Lock()
	if a.module == "" {
		a.mu.Unlock()
		return
	}
	if a.conn != nil {
		a.conn.Close()
	}
	a.conn = conn
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if a.conn == conn {
			a.conn = nil
		}
		a.mu.Unlock()
		a.poke()
	}()

	cmd := exec.Command("parec", "-d", sinkName+".monitor", "--raw", "--format=s16le", "--rate=48000", "--channels=2", "--latency-msec=15")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		log.Printf("audio: %v", err)
		return
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	go func() {
		io.Copy(io.Discard, conn)
		conn.Close()
	}()
	if tc, ok := conn.(*net.TCPConn); ok {
		tc.SetWriteBuffer(32 << 10)
	}

	log.Printf("audio: streaming to %s", conn.RemoteAddr())
	queue := make(chan []byte, pcmQueue)
	go func() {
		defer close(queue)
		for {
			b := make([]byte, pcmChunk)
			if _, err := io.ReadFull(out, b); err != nil {
				return
			}
			select {
			case queue <- b:
			default:
				select {
				case <-queue:
				default:
				}
				queue <- b
			}
		}
	}()
	for b := range queue {
		conn.SetWriteDeadline(time.Now().Add(writeTimeout))
		if _, err := conn.Write(b); err != nil {
			log.Printf("audio: stopped: %v", err)
			return
		}
	}
	log.Printf("audio: stopped")
}
