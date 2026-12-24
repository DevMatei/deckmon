package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"sync"
	"syscall"
	"time"
)

const (
	maxClients   = 16
	heartbeat    = 2 * time.Second
	writeTimeout = 10 * time.Second
	deadPeerMs   = 15000

	tcpUserTimeout = 0x12
)

var byeLine = []byte("{\"type\":\"bye\"}\n")

type client struct {
	conn  net.Conn
	ip    string
	stats chan []byte
	msgs  chan []byte
	quit  chan struct{}
	once  sync.Once
}

func (c *client) close() { c.once.Do(func() { close(c.quit) }) }

func (c *client) send(b []byte) {
	select {
	case c.msgs <- b:
	default:
	}
}

type server struct {
	mu      sync.Mutex
	clients []*client
	last    []byte
	wg      sync.WaitGroup
	wake    chan struct{}
}

func newServer() *server { return &server{wake: make(chan struct{}, 1)} }

func jsonLine(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return append(b, '\n')
}

func (s *server) accept(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		rememberPeer(conn.RemoteAddr())
		go s.serve(conn)
	}
}

func (s *server) add(conn net.Conn) *client {
	ip, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
	c := &client{conn: conn, ip: ip, stats: make(chan []byte, 1), msgs: make(chan []byte, 16), quit: make(chan struct{})}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.clients) >= maxClients {
		return nil
	}
	s.clients = append(s.clients, c)
	s.wg.Add(1)
	if s.last != nil {
		c.stats <- s.last
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return c
}

func (s *server) remove(c *client) {
	s.mu.Lock()
	for i, x := range s.clients {
		if x == c {
			s.clients = append(s.clients[:i], s.clients[i+1:]...)
			break
		}
	}
	s.mu.Unlock()
	s.wg.Done()
}

func (s *server) snapshot() []*client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*client(nil), s.clients...)
}

func (s *server) broadcast(b []byte) {
	for _, c := range s.snapshot() {
		c.send(b)
	}
}

func (s *server) publishStats(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = b
	for _, c := range s.clients {
		select {
		case <-c.stats:
		default:
		}
		c.stats <- b
	}
}

func dropWhenDead(conn net.Conn) {
	tc, ok := conn.(*net.TCPConn)
	if !ok {
		return
	}
	if raw, err := tc.SyscallConn(); err == nil {
		raw.Control(func(fd uintptr) {
			syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpUserTimeout, deadPeerMs)
		})
	}
}

func (s *server) serve(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	first, err := r.Peek(1)
	if err == nil && first[0] == 'A' {
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		line, _ := r.ReadString('\n')
		conn.SetReadDeadline(time.Time{})
		if line == "AUDIO\n" && audio != nil {
			audio.stream(conn)
		}
		return
	}
	if errors.Is(err, io.EOF) {
		return
	}
	conn.SetReadDeadline(time.Time{})

	dropWhenDead(conn)
	c := s.add(conn)
	if c == nil {
		return
	}
	defer s.remove(c)
	log.Printf("phone %s connected", c.ip)
	if audio != nil {
		audio.poke()
	}
	go s.readCommands(c, r)
	log.Printf("phone %s disconnected: %v", c.ip, c.writeLoop())
}

func (c *client) writeLoop() error {
	beat := time.NewTicker(heartbeat)
	defer beat.Stop()
	var msgs chan []byte
	for {
		var b []byte
		select {
		case b = <-msgs:
		case b = <-c.stats:
			msgs = c.msgs
		case <-beat.C:
			b = []byte("\n")
		case <-c.quit:
			c.conn.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
			c.conn.Write(byeLine)
			return errors.New("closed")
		}
		c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
		if _, err := c.conn.Write(b); err != nil {
			return err
		}
	}
}

func (s *server) readCommands(c *client, r io.Reader) {
	defer c.conn.Close()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024), 4096)
	for sc.Scan() {
		var m struct{ Cmd, ID string }
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch m.Cmd {
		case "art":
			go func() {
				if b := media.artLine(m.ID); b != nil {
					c.send(b)
				}
			}()
		case "speaker_on", "speaker_off":
			if audio != nil {
				go audio.choose(c, m.Cmd == "speaker_on")
			}
		default:
			if settle := media.command(m.Cmd); settle != nil {
				go func() {
					settle()
					s.broadcastMedia()
				}()
			}
		}
	}
}

func (s *server) broadcastMedia() {
	s.broadcast(jsonLine(struct {
		Type  string `json:"type"`
		Media *Media `json:"media"`
	}{"media", media.current()}))
}

func (s *server) pollMedia() {
	for range time.Tick(time.Second) {
		if len(s.snapshot()) > 0 {
			media.refresh()
		}
	}
}

func (s *server) pollStats(c *collector, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-s.wake:
			c.collect()
			time.Sleep(250 * time.Millisecond)
		}
		if len(s.snapshot()) == 0 {
			c.last = time.Time{}
			continue
		}
		if b := jsonLine(c.collect()); b != nil {
			s.publishStats(b)
		}
	}
}

func (s *server) shutdown(wait time.Duration) {
	for _, c := range s.snapshot() {
		c.close()
	}
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(wait):
	}
}
