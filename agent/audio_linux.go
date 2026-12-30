package main

import (
	"bufio"
	"encoding/json"
	"io"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const sinkName = "deckmon_phone"

type output struct {
	module   string
	previous string
}

type sinkInput struct {
	Index  int  `json:"index"`
	Sink   int  `json:"sink"`
	Corked bool `json:"corked"`
}

func pactl(args ...string) string {
	out, err := exec.Command("pactl", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func sinkIndex(name string) int {
	for _, l := range strings.Split(pactl("list", "short", "sinks"), "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[1] == name {
			n, _ := strconv.Atoi(f[0])
			return n
		}
	}
	return -1
}

func sinkInputs() (in []sinkInput) {
	json.Unmarshal([]byte(pactl("-f", "json", "list", "sink-inputs")), &in)
	return
}

func removeSinks() {
	for _, l := range strings.Split(pactl("list", "short", "modules"), "\n") {
		if strings.Contains(l, "sink_name="+sinkName) {
			pactl("unload-module", strings.Fields(l)[0])
		}
	}
}

func (o *output) start() bool {
	if _, err := exec.LookPath("pactl"); err != nil {
		return false
	}
	removeSinks()
	return true
}

func (o *output) present() bool { return o.module != "" }

func (o *output) remove() {
	if o.module != "" {
		pactl("unload-module", o.module)
		o.module = ""
	}
}

func (o *output) watch(poke func()) {
	for {
		cmd := exec.Command("pactl", "subscribe")
		out, err := cmd.StdoutPipe()
		if err == nil && cmd.Start() == nil {
			sc := bufio.NewScanner(out)
			for sc.Scan() {
				if strings.Contains(sc.Text(), "sink-input") || strings.Contains(sc.Text(), "on server") {
					poke()
				}
			}
			cmd.Wait()
		}
		time.Sleep(3 * time.Second)
	}
}

func (o *output) poll() (playing, selected, ok bool) {
	if o.module != "" && sinkIndex(sinkName) < 0 {
		o.module = ""
	}
	if o.module == "" {
		o.module = pactl("load-module", "module-null-sink", "sink_name="+sinkName, "rate=48000", "channels=2",
			`sink_properties="device.description='`+sinkLabel+`' device.icon_name='phone' monitor.channel-volumes=true"`)
		if o.module == "" {
			return
		}
		log.Printf("audio: %q output added", sinkLabel)
	}

	index := sinkIndex(sinkName)
	for _, in := range sinkInputs() {
		if in.Sink == index && !in.Corked {
			playing = true
		}
	}
	def := pactl("get-default-sink")
	if def != "" && def != sinkName {
		o.previous = def
	}
	return playing, def == sinkName, true
}

func (o *output) choose(on bool) func() {
	from, to := o.previous, sinkName
	if !on {
		from, to = sinkName, o.previous
	}
	if o.module == "" || to == "" {
		return nil
	}
	return func() {
		pactl("set-default-sink", to)
		src := sinkIndex(from)
		for _, in := range sinkInputs() {
			if in.Sink == src {
				pactl("move-sink-input", strconv.Itoa(in.Index), to)
			}
		}
	}
}

type recorder struct {
	io.Reader
	cmd  *exec.Cmd
	once sync.Once
}

func (r *recorder) Close() error {
	r.once.Do(func() {
		r.cmd.Process.Kill()
		r.cmd.Wait()
	})
	return nil
}

func (o *output) capture() (io.ReadCloser, error) {
	cmd := exec.Command("parec", "-d", sinkName+".monitor", "--raw", "--format=s16le", "--rate=48000", "--channels=2", "--latency-msec=15")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &recorder{Reader: out, cmd: cmd}, nil
}
