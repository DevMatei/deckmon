package main

import (
	"io"
	"log"
	"net"
	"sync"
	"time"
)

const (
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
	out      output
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

func newPhoneAudio(s *server) *phoneAudio {
	return &phoneAudio{srv: s, events: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}), sent: map[*client]audioState{}}
}

func (a *phoneAudio) poke() {
	select {
	case a.events <- struct{}{}:
	default:
	}
}

func (a *phoneAudio) run() {
	defer close(a.done)
	if !a.out.start() {
		<-a.stop
		return
	}
	go a.out.watch(a.poke)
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
	a.out.remove()
}

func (a *phoneAudio) update() {
	clients := a.srv.snapshot()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(clients) == 0 {
		if a.out.present() && time.Since(a.lastSeen) > unloadWait {
			a.out.remove()
			log.Printf("audio: phone gone, output removed")
		}
		return
	}
	a.lastSeen = time.Now()
	playing, selected, ok := a.out.poll()
	if !ok {
		return
	}
	if playing {
		a.lastUsed = time.Now()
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
		st := audioState{Type: "audio", Ready: true, Stream: wanted && c == a.target, Selected: selected}
		if a.sent[c] != st || retry {
			a.sent[c] = st
			a.lastSent = time.Now()
			c.send(jsonLine(st))
		}
	}
}

func (a *phoneAudio) choose(c *client, on bool) {
	a.mu.Lock()
	if on {
		a.target = c
	}
	change := a.out.choose(on)
	a.mu.Unlock()
	if change == nil {
		return
	}
	change()
	a.poke()
}

func (a *phoneAudio) stream(conn net.Conn) {
	a.mu.Lock()
	if !a.out.present() {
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

	out, err := a.out.capture()
	if err != nil {
		log.Printf("audio: %v", err)
		return
	}
	defer out.Close()
	go func() {
		io.Copy(io.Discard, conn)
		conn.Close()
		out.Close()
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
