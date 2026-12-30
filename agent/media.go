package main

import (
	"crypto/sha1"
	"encoding/hex"
	"sync"
	"time"
)

const maxArt = 3 << 20

type Media struct {
	Player     string `json:"player"`
	Playing    bool   `json:"playing"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album"`
	LengthMs   int64  `json:"length_ms"`
	PositionMs int64  `json:"position_ms"`
	ArtID      string `json:"art_id,omitempty"`
	Shuffle    *bool  `json:"shuffle,omitempty"`
	Loop       string `json:"loop,omitempty"`
}

type mediaState struct {
	poll sync.Mutex
	mediaSource

	mu        sync.Mutex
	now       *Media
	bus       string
	holdUntil time.Time
	artURL    string

	artMu   sync.Mutex
	artID   string
	artData []byte
}

var media = &mediaState{mediaSource: newMediaSource()}

var loopModes = map[string]string{"loop_none": "None", "loop_playlist": "Playlist", "loop_track": "Track"}

func (m *mediaState) set(now *Media, bus, art string) {
	if now != nil && art != "" {
		h := sha1.Sum([]byte(art))
		now.ArtID = hex.EncodeToString(h[:6])
	}
	m.mu.Lock()
	m.now, m.bus, m.artURL = now, bus, art
	m.mu.Unlock()
}

func (m *mediaState) current() *Media {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.now
}

func (m *mediaState) command(cmd string) (settle func()) {
	m.mu.Lock()
	bus := m.bus
	m.holdUntil = time.Now().Add(10 * time.Second)
	before := m.now
	m.mu.Unlock()
	if bus == "" {
		return nil
	}
	var done func(*Media) bool
	playing := func(want bool) func(*Media) bool {
		return func(n *Media) bool { return n != nil && n.Playing == want }
	}
	shuffled := func(want bool) func(*Media) bool {
		return func(n *Media) bool { return n != nil && n.Shuffle != nil && *n.Shuffle == want }
	}
	switch cmd {
	case "play":
		done = playing(true)
	case "pause":
		done = playing(false)
	case "play_pause":
		done = playing(before == nil || !before.Playing)
	case "next", "prev":
		done = func(n *Media) bool { return n != nil && before != nil && n.Title != before.Title }
	case "shuffle_on", "shuffle_off":
		done = shuffled(cmd == "shuffle_on")
	case "loop_none", "loop_playlist", "loop_track":
		want := loopModes[cmd]
		done = func(n *Media) bool { return n != nil && n.Loop == want }
	default:
		return nil
	}
	m.send(bus, cmd)
	return func() {
		for i := 0; i < 8; i++ {
			m.refresh()
			if done(m.current()) {
				return
			}
			time.Sleep(60 * time.Millisecond)
		}
	}
}

func (m *mediaState) artLine(id string) []byte {
	m.mu.Lock()
	src, now := m.artURL, m.now
	m.mu.Unlock()
	if now == nil || id == "" || id != now.ArtID {
		return nil
	}
	m.artMu.Lock()
	defer m.artMu.Unlock()
	if m.artID != id || m.artData == nil {
		m.artID, m.artData = id, loadArt(src)
	}
	if m.artData == nil {
		return nil
	}
	return jsonLine(struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Data []byte `json:"data"`
	}{"art", id, m.artData})
}
