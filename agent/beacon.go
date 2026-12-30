package main

import (
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const proto = "DECKMON1"

var skipBcast = []string{"docker", "veth", "br-", "virbr", "tun", "tap", "wg", "tailscale", "zt", "vnet", "cni", "flannel", "vethernet", "vmware", "virtualbox"}

func bcastAddrs(port int) []*net.UDPAddr {
	out := []*net.UDPAddr{{IP: net.IPv4bcast, Port: port}}
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagBroadcast == 0 {
			continue
		}
		skip := false
		for _, p := range skipBcast {
			if strings.HasPrefix(strings.ToLower(ifc.Name), p) {
				skip = true
			}
		}
		if skip {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil {
				continue
			}
			ip, mask := n.IP.To4(), n.Mask
			if len(mask) == 16 {
				mask = mask[12:]
			}
			b := make(net.IP, 4)
			for i := range b {
				b[i] = ip[i] | ^mask[i]
			}
			out = append(out, &net.UDPAddr{IP: b, Port: port})
		}
	}
	return out
}

func beacon(name string, tcpPort, bport int, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		log.Printf("beacon disabled: %v", err)
		<-stop
		return
	}
	defer conn.Close()
	warned := map[string]bool{}
	send := func(kind string) {
		msg := []byte(fmt.Sprintf("%s %d %s", kind, tcpPort, name))
		for _, a := range append(bcastAddrs(bport), peerAddrs(bport)...) {
			if _, err := conn.WriteToUDP(msg, a); err != nil && !warned[a.String()] {
				warned[a.String()] = true
				log.Printf("beacon to %s failed: %v", a, err)
			}
		}
	}
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	send(proto)
	for {
		select {
		case <-t.C:
			send(proto)
		case <-stop:
			send(proto + "-BYE")
			send(proto + "-BYE")
			return
		}
	}
}

var (
	peerMu sync.Mutex
	peers  []string
)

func peersFile() string {
	if d := os.Getenv("STATE_DIRECTORY"); d != "" {
		return filepath.Join(d, "peers")
	}
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "deckmon", "peers")
}

func loadPeers() {
	f := peersFile()
	if f == "" {
		return
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return
	}
	for _, l := range strings.Fields(string(b)) {
		if ip := net.ParseIP(l); ip != nil && ip.To4() != nil {
			peers = append(peers, l)
		}
	}
}

func rememberPeer(a net.Addr) {
	ta, ok := a.(*net.TCPAddr)
	if !ok || ta.IP.IsLoopback() {
		return
	}
	ip4 := ta.IP.To4()
	if ip4 == nil {
		return
	}
	ip := ip4.String()
	peerMu.Lock()
	defer peerMu.Unlock()
	for i, p := range peers {
		if p == ip {
			if i == 0 {
				return
			}
			peers = append(peers[:i], peers[i+1:]...)
			break
		}
	}
	peers = append([]string{ip}, peers...)
	if len(peers) > 8 {
		peers = peers[:8]
	}
	if f := peersFile(); f != "" {
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		_ = os.WriteFile(f, []byte(strings.Join(peers, "\n")+"\n"), 0o644)
	}
}

func peerAddrs(port int) []*net.UDPAddr {
	peerMu.Lock()
	defer peerMu.Unlock()
	out := make([]*net.UDPAddr, 0, len(peers))
	for _, p := range peers {
		out = append(out, &net.UDPAddr{IP: net.ParseIP(p), Port: port})
	}
	return out
}
