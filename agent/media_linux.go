package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	mprisPrefix = "org.mpris.MediaPlayer2."
	mprisPath   = "/org/mpris/MediaPlayer2"
	mprisRoot   = "org.mpris.MediaPlayer2"
	mprisPlayer = "org.mpris.MediaPlayer2.Player"
)

type mediaSource struct {
	players   []string
	listedAt  time.Time
	failUntil time.Time
	names     map[string]string
}

func newMediaSource() mediaSource { return mediaSource{names: map[string]string{}} }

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

func (m *mediaState) send(bus, cmd string) {
	call := func(method string) {
		busctl("call", bus, mprisPath, mprisPlayer, method)
	}
	set := func(prop, sig, val string) {
		busctl("set-property", bus, mprisPath, mprisPlayer, prop, sig, val)
	}
	switch cmd {
	case "play":
		call("Play")
	case "pause":
		call("Pause")
	case "play_pause":
		call("PlayPause")
	case "next":
		call("Next")
	case "prev":
		call("Previous")
	case "shuffle_on":
		set("Shuffle", "b", "true")
	case "shuffle_off":
		set("Shuffle", "b", "false")
	default:
		set("LoopStatus", "s", loopModes[cmd])
	}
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
