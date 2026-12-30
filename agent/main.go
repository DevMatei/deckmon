package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"
)

func main() {
	port := flag.Int("port", 47801, "TCP port phones connect to")
	bport := flag.Int("beacon-port", 47800, "UDP port for discovery broadcasts")
	interval := flag.Duration("interval", time.Second, "how often to send stats")
	name := flag.String("name", "", "name shown on the phone (default: hostname)")
	noBeacon := flag.Bool("no-beacon", false, "don't broadcast, phones must add this host by IP")
	noAudio := flag.Bool("no-audio", false, "don't offer the phone as an audio output")
	once := flag.Bool("once", false, "print one frame to stdout and exit")
	flag.Parse()
	debug.SetGCPercent(40)
	if hostCommand() {
		return
	}

	c := newCollector(*name)
	if *once {
		c.collect()
		media.refresh()
		time.Sleep(time.Second)
		b, _ := json.MarshalIndent(c.collect(), "", "  ")
		fmt.Println(string(b))
		return
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	hostStart(sig)
	defer hostStopped()

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%q listening on :%d", c.host, *port)

	loadPeers()
	srv := newServer()
	if !*noAudio && hasDesktop() {
		audio = newPhoneAudio(srv)
		go audio.run()
	}
	go srv.accept(ln)
	go srv.pollMedia()
	go srv.pollStats(c, *interval)

	stop := make(chan struct{})
	beaconDone := make(chan struct{})
	if *noBeacon {
		close(beaconDone)
	} else {
		go beacon(c.host, *port, *bport, stop, beaconDone)
	}

	<-sig
	close(stop)
	ln.Close()
	srv.shutdown(time.Second)
	if audio != nil {
		audio.close()
	}
	<-beaconDone
}
