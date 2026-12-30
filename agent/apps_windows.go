package main

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	version = sysDLL("version.dll")

	procProcessSession = kernel32.NewProc("ProcessIdToSessionId")
	procImageName      = kernel32.NewProc("QueryFullProcessImageNameW")
	procWindowsDir     = kernel32.NewProc("GetWindowsDirectoryW")
	procVersionSize    = version.NewProc("GetFileVersionInfoSizeW")
	procVersionInfo    = version.NewProc("GetFileVersionInfoW")
	procVersionValue   = version.NewProc("VerQueryValueW")
)

type process struct {
	created int64
	ticks   uint64
	name    string
	path    string
	app     string
}

type processInfo struct {
	next, threads         uint32
	privateWorkingSet     int64
	_                     [2]uint32
	_                     uint64
	created, user, kernel int64
	nameLen, _            uint16
	name                  uintptr
	_                     int32
	pid, parent           uintptr
	handles, session      uint32
	_                     uintptr
	_, _                  uintptr
	_                     uint32
	_, workingSet         uintptr
}

func ownSession() (s uint32) {
	procProcessSession.Call(uintptr(syscall.Getpid()), uintptr(unsafe.Pointer(&s)))
	return
}

func (c *collector) readProcs(elapsed float64) (int, []Proc, string) {
	const processes, lengthMismatch = 5, 0xc0000004
	if len(c.procBuf) == 0 {
		c.procBuf = make([]uint64, 64<<10)
	}
	for {
		var n uint32
		r, _, _ := procQuerySystem.Call(processes, uintptr(unsafe.Pointer(&c.procBuf[0])), uintptr(len(c.procBuf)*8), uintptr(unsafe.Pointer(&n)))
		if uint32(r) == lengthMismatch && len(c.procBuf) < 8<<20 {
			c.procBuf = make([]uint64, max(len(c.procBuf)*2, int(n)/8+8<<10))
			continue
		}
		if r != 0 {
			return 0, nil, "procs"
		}
		break
	}

	now := make(map[int]*process, len(c.proc))
	procs := map[string]*Proc{}
	apps := map[string]*Proc{}
	add := func(m map[string]*Proc, name string, cpu float64, mem uint64) {
		p := m[name]
		if p == nil {
			p = &Proc{N: name}
			m[name] = p
		}
		p.CPU += cpu
		p.Mem += mem
	}
	var infos []*processInfo
	for off := uintptr(0); ; {
		p := (*processInfo)(unsafe.Add(unsafe.Pointer(&c.procBuf[0]), off))
		if p.pid != 0 {
			infos = append(infos, p)
			old := c.proc[int(p.pid)]
			if old == nil || old.created != p.created {
				old = &process{created: p.created, ticks: uint64(p.user + p.kernel), name: "System", app: "?"}
				if p.name != 0 {
					old.name = trimExe(wide(p.name, int(p.nameLen)/2))
				}
			}
			now[int(p.pid)] = old
		}
		if p.next == 0 {
			break
		}
		off += uintptr(p.next)
	}
	for _, p := range infos {
		e := now[int(p.pid)]
		if e.app == "?" {
			c.findApp(now, infos, p, 0)
		}
		ticks := uint64(p.user + p.kernel)
		var cpu float64
		if ticks >= e.ticks && elapsed > 0 {
			cpu = float64(ticks-e.ticks) / 1e7 * 100 / elapsed / float64(max(1, c.ncpu))
		}
		e.ticks = ticks
		mem := uint64(p.privateWorkingSet)
		if mem == 0 {
			mem = uint64(p.workingSet)
		}
		add(procs, e.name, cpu, mem)
		if e.app != "" {
			add(apps, e.app, cpu, mem)
		}
	}
	c.proc = now
	list, kind := topProcs(procs, apps)
	return len(infos), list, kind
}

var windowsDir = func() string {
	var b [260]uint16
	procWindowsDir.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return strings.ToLower(syscall.UTF16ToString(b[:])) + `\`
}()

// An app is a program of the signed-in user that isn't part of Windows. Helpers count towards the app that started them.
func (c *collector) findApp(now map[int]*process, infos []*processInfo, p *processInfo, depth int) {
	e := now[int(p.pid)]
	e.app = ""
	if c.session == 0 || p.session != c.session {
		return
	}
	e.path = imagePath(uint32(p.pid))
	low := strings.ToLower(e.path)
	if low == "" || strings.HasPrefix(low, windowsDir) {
		return
	}
	if parent := now[int(p.parent)]; parent != nil && parent != e && parent.created <= p.created && depth < 8 {
		if parent.app == "?" {
			for _, q := range infos {
				if q.pid == p.parent {
					c.findApp(now, infos, q, depth+1)
					break
				}
			}
		}
		dir := strings.ToLower(filepath.Dir(parent.path)) + `\`
		if parent.app != "" && parent.app != "?" && strings.HasPrefix(low, dir) && !strings.Contains(low[len(dir):], `steamapps\common\`) {
			e.app = parent.app
			return
		}
	}
	e.app = programName(e.path)
}

func imagePath(pid uint32) string {
	const queryLimited = 0x1000
	h, err := syscall.OpenProcess(queryLimited, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	var b [1024]uint16
	n := uint32(len(b))
	if r, _, _ := procImageName.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(b[:n])
}

var programNames = map[string]string{}

func programName(path string) string {
	if n, ok := programNames[path]; ok {
		return n
	}
	n := fileDescription(path)
	if n == "" {
		n = tidyName(filepath.Base(path))
	}
	programNames[path] = n
	return n
}

func fileDescription(path string) string {
	name := utf16(path)
	size, _, _ := procVersionSize.Call(uintptr(unsafe.Pointer(name)), 0)
	if size == 0 {
		return ""
	}
	buf := make([]byte, size)
	if r, _, _ := procVersionInfo.Call(uintptr(unsafe.Pointer(name)), 0, size, uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		return ""
	}
	value := func(key string) (p uintptr, n uint32) {
		procVersionValue.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(utf16(key))), uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&n)))
		return
	}
	lang := uint32(0x04b00409)
	if p, n := value(`\VarFileInfo\Translation`); p != 0 && n >= 4 {
		lang = *(*uint32)(pointer(p))
	}
	p, n := value(`\StringFileInfo\` + hex32(lang<<16|lang>>16) + `\FileDescription`)
	return strings.TrimSpace(wide(p, int(n)))
}

func trimExe(s string) string {
	if len(s) > 4 && strings.EqualFold(s[len(s)-4:], ".exe") {
		return s[:len(s)-4]
	}
	return s
}

func tidyName(s string) string {
	s = strings.NewReplacer("_", " ", "-", " ").Replace(trimExe(s))
	if s != "" {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	return s
}
