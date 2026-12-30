package main

import (
	"os"
	"syscall"
)

const tcpUserTimeout = 0x12

func setDeadPeerTimeout(fd uintptr) {
	syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, tcpUserTimeout, deadPeerMs)
}

func hostCommand() bool { return false }

func hasDesktop() bool { return true }

func hostStart(chan<- os.Signal) {}

func hostStopped() {}
