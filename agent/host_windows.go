package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = sysDLL("user32.dll")
	advapi32 = sysDLL("advapi32.dll")

	procAttachConsole   = kernel32.NewProc("AttachConsole")
	procSetPriority     = kernel32.NewProc("SetPriorityClass")
	procFindWindow      = user32.NewProc("FindWindowW")
	procPostMessage     = user32.NewProc("PostMessageW")
	procWindowProcess   = user32.NewProc("GetWindowThreadProcessId")
	procRegisterClass   = user32.NewProc("RegisterClassExW")
	procCreateWindow    = user32.NewProc("CreateWindowExW")
	procDefWindow       = user32.NewProc("DefWindowProcW")
	procGetMessage      = user32.NewProc("GetMessageW")
	procDispatchMessage = user32.NewProc("DispatchMessageW")
	procDispatcher      = advapi32.NewProc("StartServiceCtrlDispatcherW")
	procRegisterHandler = advapi32.NewProc("RegisterServiceCtrlHandlerExW")
	procServiceStatus   = advapi32.NewProc("SetServiceStatus")

	asService = flag.Bool("service", false, "run as a Windows service, stats only (used by the installer)")
	stopAgent = flag.Bool("stop", false, "stop the running agent and exit")

	stopSignal chan<- os.Signal
	stopped    = make(chan struct{})
	left       = make(chan struct{})
)

const agentName = "deckmon-agent"

// The agent is built without a console window, so output has to be connected to the terminal it was started from.
func init() {
	if t, _ := syscall.GetFileType(syscall.Handle(os.Stdout.Fd())); t != syscall.FILE_TYPE_UNKNOWN {
		return
	}
	const parent = ^uintptr(0)
	if r, _, _ := procAttachConsole.Call(parent); r != 0 {
		if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			os.Stdout, os.Stderr = f, f
			log.SetOutput(f)
			return
		}
	}
	d, err := os.UserCacheDir()
	if err != nil {
		return
	}
	path := filepath.Join(d, "deckmon", "agent.log")
	os.MkdirAll(filepath.Dir(path), 0o755)
	mode := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(path); err == nil && st.Size() > 256<<10 {
		mode |= os.O_TRUNC
	}
	if f, err := os.OpenFile(path, mode, 0o644); err == nil {
		os.Stdout, os.Stderr = f, f
		log.SetOutput(f)
	}
}

func setDeadPeerTimeout(fd uintptr) {
	const maxRetransmitSeconds = 5
	syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_TCP, maxRetransmitSeconds, deadPeerMs/1000)
}

func hasDesktop() bool { return !*asService }

func hostCommand() bool {
	if !*stopAgent {
		return false
	}
	w, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(utf16(agentName))), 0)
	if w == 0 {
		return true
	}
	var pid uint32
	procWindowProcess.Call(w, uintptr(unsafe.Pointer(&pid)))
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, pid)
	const closeWindow = 0x10
	procPostMessage.Call(w, closeWindow, 0, 0)
	if err == nil {
		syscall.WaitForSingleObject(h, 5000)
		syscall.CloseHandle(h)
	}
	return true
}

func hostStart(sig chan<- os.Signal) {
	stopSignal = sig
	const belowNormal = 0x4000
	self, _ := syscall.GetCurrentProcess()
	procSetPriority.Call(uintptr(self), belowNormal)
	if *asService {
		go serviceMain()
	} else {
		go windowMain()
	}
}

func hostStopped() {
	close(stopped)
	if *asService {
		select {
		case <-left:
		case <-time.After(2 * time.Second):
		}
	}
}

func requestStop() {
	select {
	case stopSignal <- syscall.SIGTERM:
	default:
	}
}

// A hidden window is how Windows tells a program without a console that the computer is shutting down.
func windowMain() {
	runtime.LockOSThread()
	const closeWindow, queryEnd, end = 0x10, 0x11, 0x16
	proc := syscall.NewCallback(func(w, msg, wp, lp uintptr) uintptr {
		switch uint32(msg) {
		case closeWindow:
			requestStop()
			return 0
		case queryEnd:
			return 1
		case end:
			if wp != 0 {
				requestStop()
				select {
				case <-stopped:
				case <-time.After(4 * time.Second):
				}
			}
			return 0
		}
		r, _, _ := procDefWindow.Call(w, msg, wp, lp)
		return r
	})
	class := struct {
		size, style             uint32
		proc                    uintptr
		extraClass, extraWindow int32
		instance, icon, cursor  uintptr
		background, menu        uintptr
		name                    *uint16
		smallIcon               uintptr
	}{proc: proc, name: utf16(agentName)}
	class.size = uint32(unsafe.Sizeof(class))
	procRegisterClass.Call(uintptr(unsafe.Pointer(&class)))
	name := uintptr(unsafe.Pointer(class.name))
	w, _, err := procCreateWindow.Call(0, name, name, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	runtime.KeepAlive(class.name)
	if w == 0 {
		log.Printf("no shutdown notice: %v", err)
		return
	}
	var msg [8]uint64
	for {
		if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

type serviceStatus struct {
	kind, state, accepts, exit, specific, checkpoint, wait uint32
}

func serviceMain() {
	runtime.LockOSThread()
	defer close(left)
	const (
		ownProcess                 = 0x10
		stopCode, shutdownCode     = 1, 5
		isStopped, stopping, ready = 1, 3, 4
	)
	var handle uintptr
	report := func(state, accepts uint32) {
		s := serviceStatus{kind: ownProcess, state: state, accepts: accepts}
		if state == stopping {
			s.wait = 5000
		}
		procServiceStatus.Call(handle, uintptr(unsafe.Pointer(&s)))
	}
	handler := syscall.NewCallback(func(code, _, _, _ uintptr) uintptr {
		if code == stopCode || code == shutdownCode {
			report(stopping, 0)
			requestStop()
		}
		return 0
	})
	name := utf16(agentName)
	entry := syscall.NewCallback(func(_, _ uintptr) uintptr {
		handle, _, _ = procRegisterHandler.Call(uintptr(unsafe.Pointer(name)), handler, 0)
		report(ready, 1|4)
		<-stopped
		report(isStopped, 0)
		return 0
	})
	table := [4]uintptr{uintptr(unsafe.Pointer(name)), entry}
	if r, _, err := procDispatcher.Call(uintptr(unsafe.Pointer(&table))); r == 0 {
		log.Printf("not started by the service manager: %v", err)
	}
	runtime.KeepAlive(name)
}
