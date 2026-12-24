package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	mprisPrefix = "org.mpris.MediaPlayer2."
	mprisPath   = "/org/mpris/MediaPlayer2"
	mprisRoot   = "org.mpris.MediaPlayer2"
	mprisPlayer = "org.mpris.MediaPlayer2.Player"
	maxArt      = 3 << 20
)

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
	poll      sync.Mutex
	players   []string
	listedAt  time.Time
	failUntil time.Time
	names     map[string]string

	mu        sync.Mutex
	now       *Media
	bus       string
	holdUntil time.Time
	artURL    string

	artMu   sync.Mutex
	artID   string
	artData []byte
}

var media = &mediaState{names: map[string]string{}}

type variant struct {
	Data json.RawMessage `json:"data"`
}

func (v variant) str() (s string) {
	json.Unmarshal(v.Data, &s)
	return
}

func (v variant) int() int64 {
	var f float64
	json.Unmarshal(v.Data, &f)
	return int64(f)
}

func busctl(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
	defer cancel()
	return exec.CommandContext(ctx, "busctl", append([]string{"--user", "--json=short"}, args...)...).Output()
}

func playerProps(bus string) map[string]variant {
	out, err := busctl("call", bus, mprisPath, "org.freedesktop.DBus.Properties", "GetAll", "s", mprisPlayer)
	if err != nil {
		return nil
	}
	var v struct{ Data []map[string]variant }
	if json.Unmarshal(out, &v) != nil || len(v.Data) == 0 {
		return nil
	}
	return v.Data[0]
}

func (m *mediaState) listPlayers() bool {
	if time.Now().Before(m.failUntil) {
		return false
	}
	if time.Since(m.listedAt) < 3*time.Second {
		return true
	}
	out, err := busctl("call", "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "ListNames")
	if err != nil {
		m.failUntil = time.Now().Add(15 * time.Second)
		return false
	}
	var v struct{ Data [][]string }
	json.Unmarshal(out, &v)
	m.players = m.players[:0]
	for _, names := range v.Data {
		for _, n := range names {
			if strings.HasPrefix(n, mprisPrefix) && n != mprisPrefix+"playerctld" {
				m.players = append(m.players, n)
			}
		}
	}
	m.listedAt = time.Now()
	return true
}

func (m *mediaState) refresh() {
	m.poll.Lock()
	defer m.poll.Unlock()
	if !m.listPlayers() {
		m.set(nil, "", "")
		return
	}
	m.mu.Lock()
	current, held := m.bus, time.Now().Before(m.holdUntil)
	m.mu.Unlock()

	var bus string
	var props map[string]variant
	best := 0
	for _, p := range m.players {
		pr := playerProps(p)
		rank := 0
		switch pr["PlaybackStatus"].str() {
		case "Playing":
			rank = 3
		case "Paused":
			rank = 1
		default:
			continue
		}
		if p == current {
			rank++
			if held {
				rank = 5
			}
		}
		if rank > best {
			best, bus, props = rank, p, pr
		}
	}
	if bus == "" {
		m.set(nil, "", "")
		return
	}

	var meta map[string]variant
	json.Unmarshal(props["Metadata"].Data, &meta)
	var artists []string
	json.Unmarshal(meta["xesam:artist"].Data, &artists)
	now := &Media{
		Player:     m.identity(bus),
		Playing:    props["PlaybackStatus"].str() == "Playing",
		Title:      meta["xesam:title"].str(),
		Artist:     strings.Join(artists, ", "),
		Album:      meta["xesam:album"].str(),
		LengthMs:   meta["mpris:length"].int() / 1000,
		PositionMs: props["Position"].int() / 1000,
		Loop:       props["LoopStatus"].str(),
	}
	if v, ok := props["Shuffle"]; ok {
		var on bool
		if json.Unmarshal(v.Data, &on) == nil {
			now.Shuffle = &on
		}
	}
	if now.Title == "" {
		now = nil
	}
	m.set(now, bus, meta["mpris:artUrl"].str())
}

func (m *mediaState) set(now *Media, bus, art string) {
	if now != nil && art != "" {
		h := sha1.Sum([]byte(art))
		now.ArtID = hex.EncodeToString(h[:6])
	}
	m.mu.Lock()
	m.now, m.bus, m.artURL = now, bus, art
	m.mu.Unlock()
}

func (m *mediaState) identity(bus string) string {
	if n, ok := m.names[bus]; ok {
		return n
	}
	out, err := busctl("get-property", bus, mprisPath, mprisRoot, "Identity")
	if err != nil {
		return ""
	}
	var v variant
	json.Unmarshal(out, &v)
	m.names[bus] = v.str()
	return m.names[bus]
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
	call := func(method string) {
		busctl("call", bus, mprisPath, mprisPlayer, method)
	}
	set := func(prop, sig, val string) {
		busctl("set-property", bus, mprisPath, mprisPlayer, prop, sig, val)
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
		call("Play")
		done = playing(true)
	case "pause":
		call("Pause")
		done = playing(false)
	case "play_pause":
		call("PlayPause")
		done = playing(before == nil || !before.Playing)
	case "next", "prev":
		call(map[string]string{"next": "Next", "prev": "Previous"}[cmd])
		done = func(n *Media) bool { return n != nil && before != nil && n.Title != before.Title }
	case "shuffle_on", "shuffle_off":
		on := cmd == "shuffle_on"
		set("Shuffle", "b", map[bool]string{true: "true", false: "false"}[on])
		done = shuffled(on)
	case "loop_none", "loop_playlist", "loop_track":
		want := map[string]string{"loop_none": "None", "loop_playlist": "Playlist", "loop_track": "Track"}[cmd]
		set("LoopStatus", "s", want)
		done = func(n *Media) bool { return n != nil && n.Loop == want }
	default:
		return nil
	}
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

func loadArt(src string) []byte {
	u, err := url.Parse(src)
	if err != nil {
		return nil
	}
	var r io.ReadCloser
	switch u.Scheme {
	case "file":
		if r, err = os.Open(u.Path); err != nil {
			return nil
		}
	case "http", "https":
		resp, err := (&http.Client{Timeout: 4 * time.Second}).Get(src)
		if err != nil {
			return nil
		}
		r = resp.Body
		if resp.StatusCode != http.StatusOK {
			r.Close()
			return nil
		}
	default:
		return nil
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, maxArt+1))
	if err != nil || len(b) > maxArt {
		return nil
	}
	return b
}
