package main

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func appIDFromCgroup(cg string) string {
	i := strings.Index(cg, "/app.slice/")
	if i < 0 {
		return ""
	}
	unit := strings.TrimSpace(cg[i+len("/app.slice/"):])
	if j := strings.IndexByte(unit, '/'); j >= 0 {
		unit = unit[:j]
	}
	if !strings.HasPrefix(unit, "app-") {
		return ""
	}
	id := unit[4:]
	switch {
	case strings.HasSuffix(id, ".scope"):
		id = strings.TrimSuffix(id, ".scope")
		if k := strings.LastIndexByte(id, '-'); k > 0 && isHexish(id[k+1:]) {
			id = id[:k]
		}
	case strings.HasSuffix(id, ".service"):
		id = strings.TrimSuffix(id, ".service")
		if k := strings.IndexByte(id, '@'); k > 0 {
			id = id[:k]
		}
	default:
		return ""
	}
	id = strings.TrimPrefix(id, "flatpak-")
	return unescapeUnit(id)
}

func isHexish(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func unescapeUnit(s string) string {
	if !strings.Contains(s, `\x`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

type desktopIndex struct {
	built time.Time
	files map[string]string
	names map[string]string
}

var desktops = &desktopIndex{names: map[string]string{}}

func desktopDirs() []string {
	home, _ := os.UserHomeDir()
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" && home != "" {
		data = filepath.Join(home, ".local/share")
	}
	dirs := []string{}
	if data != "" {
		dirs = append(dirs, filepath.Join(data, "applications"), filepath.Join(data, "flatpak/exports/share/applications"))
	}
	return append(dirs, "/var/lib/flatpak/exports/share/applications", "/usr/local/share/applications", "/usr/share/applications")
}

func (d *desktopIndex) build() {
	d.built = time.Now()
	d.files = map[string]string{}
	for _, dir := range desktopDirs() {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			n := e.Name()
			if !strings.HasSuffix(n, ".desktop") {
				continue
			}
			key := strings.ToLower(strings.TrimSuffix(n, ".desktop"))
			if _, ok := d.files[key]; !ok {
				d.files[key] = filepath.Join(dir, n)
			}
		}
	}
}

func (d *desktopIndex) name(id string) string {
	if n, ok := d.names[id]; ok {
		return n
	}
	if d.files == nil || time.Since(d.built) > time.Minute {
		d.build()
	}
	low := strings.ToLower(id)
	path := d.files[low]
	if path == "" {
		for k, p := range d.files {
			if k[strings.LastIndexByte(k, '.')+1:] == low {
				path = p
				break
			}
		}
	}
	n := ""
	if path != "" {
		n = desktopName(path)
	}
	if n == "" {
		n = id
		if k := strings.LastIndexByte(n, '.'); k >= 0 && k < len(n)-1 {
			n = n[k+1:]
		}
		n = strings.NewReplacer("_", " ", "-", " ").Replace(n)
		if n != "" {
			n = strings.ToUpper(n[:1]) + n[1:]
		}
	}
	d.names[id] = n
	return n
}

func desktopName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	in := false
	for s.Scan() {
		l := strings.TrimSpace(s.Text())
		if strings.HasPrefix(l, "[") {
			in = l == "[Desktop Entry]"
			continue
		}
		if in && strings.HasPrefix(l, "Name=") {
			return strings.TrimPrefix(l, "Name=")
		}
	}
	return ""
}

func (c *collector) readProcs(elapsed float64) (int, []Proc, string) {
	ents, _ := os.ReadDir("/proc")
	now := make(map[int]uint64, len(c.proc))
	cg := make(map[int]string, len(c.proc))
	procs := map[string]*Proc{}
	apps := map[string]*Proc{}
	n := 0
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(b)
		lp, rp := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if lp < 0 || rp < lp {
			continue
		}
		f := strings.Fields(s[rp+1:])
		if len(f) < 22 {
			continue
		}
		n++
		comm := s[lp+1 : rp]
		ut, _ := strconv.ParseUint(f[11], 10, 64)
		st, _ := strconv.ParseUint(f[12], 10, 64)
		rss, _ := strconv.ParseUint(f[21], 10, 64)
		if rss == 0 {
			continue
		}
		ticks := ut + st
		now[pid] = ticks
		var cpu float64
		if prev, ok := c.proc[pid]; ok && ticks >= prev && elapsed > 0 {
			cpu = float64(ticks-prev) / elapsed / float64(c.ncpu)
		}
		mem := rss * c.pageSize

		p := procs[comm]
		if p == nil {
			p = &Proc{N: comm}
			procs[comm] = p
		}
		p.CPU += cpu
		p.Mem += mem

		app, ok := c.cg[pid]
		if !ok {
			app = appIDFromCgroup(readStr("/proc/" + e.Name() + "/cgroup"))
		}
		cg[pid] = app
		if app != "" {
			a := apps[app]
			if a == nil {
				a = &Proc{N: desktops.name(app)}
				apps[app] = a
			}
			a.CPU += cpu
			a.Mem += mem
		}
	}
	c.proc, c.cg = now, cg
	src, kind := procs, "procs"
	if len(apps) > 0 {
		src, kind = apps, "apps"
	}
	list := make([]Proc, 0, len(src))
	for _, p := range src {
		list = append(list, *p)
	}
	sort.Slice(list, func(i, j int) bool {
		if r1(list[i].CPU) != r1(list[j].CPU) {
			return list[i].CPU > list[j].CPU
		}
		return list[i].Mem > list[j].Mem
	})
	if len(list) > 8 {
		list = list[:8]
	}
	for i := range list {
		list[i].CPU = r1(list[i].CPU)
	}
	return n, list, kind
}
