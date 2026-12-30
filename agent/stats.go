package main

import (
	"math"
	"os"
	"sort"
	"time"
)

type Disk struct {
	M     string `json:"m"`
	Used  uint64 `json:"used"`
	Total uint64 `json:"total"`
}

type Proc struct {
	N   string  `json:"n"`
	CPU float64 `json:"cpu"`
	Mem uint64  `json:"mem"`
}

type Frame struct {
	V         int        `json:"v"`
	Host      string     `json:"host"`
	OS        string     `json:"os"`
	Kernel    string     `json:"kernel"`
	CPUModel  string     `json:"cpu_model"`
	Uptime    int64      `json:"uptime"`
	CPU       float64    `json:"cpu"`
	Cores     []float64  `json:"cores"`
	MHz       int        `json:"mhz"`
	Load      [3]float64 `json:"load"`
	MemTotal  uint64     `json:"mem_total"`
	MemUsed   uint64     `json:"mem_used"`
	SwapTotal uint64     `json:"swap_total"`
	SwapUsed  uint64     `json:"swap_used"`
	TempCPU   *float64   `json:"temp_cpu,omitempty"`
	TempGPU   *float64   `json:"temp_gpu,omitempty"`
	TempNVMe  *float64   `json:"temp_nvme,omitempty"`
	GPU       *float64   `json:"gpu,omitempty"`
	VRAMUsed  uint64     `json:"vram_used,omitempty"`
	VRAMTotal uint64     `json:"vram_total,omitempty"`
	RX        float64    `json:"rx"`
	TX        float64    `json:"tx"`
	Iface     string     `json:"iface"`
	Disks     []Disk     `json:"disks"`
	DR        float64    `json:"dr"`
	DW        float64    `json:"dw"`
	Procs     int        `json:"procs"`
	Top       []Proc     `json:"top"`
	TopKind   string     `json:"top_kind"`
	Media     *Media     `json:"media,omitempty"`
}

func r1(v float64) float64 { return math.Round(v*10) / 10 }

func fp(v float64) *float64 { v = r1(v); return &v }

type cpuT struct{ idle, total uint64 }

type collector struct {
	host, os, kernel, model string
	ncpu                    int

	last   time.Time
	cpu    []cpuT
	rx, tx uint64
	dr, dw uint64
	platform
}

func newCollector(name string) *collector {
	c := &collector{host: name}
	if c.host == "" {
		c.host, _ = os.Hostname()
	}
	c.identify()
	return c
}

func pct(a, b cpuT) float64 {
	dt := float64(b.total - a.total)
	if b.total <= a.total || dt == 0 {
		return 0
	}
	return r1(100 * (dt - float64(b.idle-a.idle)) / dt)
}

func (c *collector) collect() Frame {
	now := time.Now()
	elapsed := now.Sub(c.last).Seconds()
	if c.last.IsZero() || elapsed <= 0 {
		elapsed = 0
	}
	c.last = now

	f := Frame{V: 1, Host: c.host, OS: c.os, Kernel: c.kernel, CPUModel: c.model}

	cpu := readCPU()
	if len(cpu) > 0 {
		c.ncpu = max(1, len(cpu)-1)
		if len(c.cpu) == len(cpu) {
			f.CPU = pct(c.cpu[0], cpu[0])
			f.Cores = make([]float64, len(cpu)-1)
			for i := 1; i < len(cpu); i++ {
				f.Cores[i-1] = pct(c.cpu[i], cpu[i])
			}
		} else {
			f.Cores = make([]float64, len(cpu)-1)
		}
		c.cpu = cpu
	}
	c.readSystem(&f, elapsed)

	rx, tx, iface := readNet()
	dr, dw := c.readDiskIO()
	if elapsed > 0 {
		if rx >= c.rx {
			f.RX = math.Round(float64(rx-c.rx) / elapsed)
		}
		if tx >= c.tx {
			f.TX = math.Round(float64(tx-c.tx) / elapsed)
		}
		if dr >= c.dr {
			f.DR = math.Round(float64(dr-c.dr) / elapsed)
		}
		if dw >= c.dw {
			f.DW = math.Round(float64(dw-c.dw) / elapsed)
		}
	}
	c.rx, c.tx, c.dr, c.dw = rx, tx, dr, dw
	f.Iface = iface

	f.Disks = readDisks()
	f.Procs, f.Top, f.TopKind = c.readProcs(elapsed)
	f.Media = media.current()
	return f
}

func topProcs(procs, apps map[string]*Proc) ([]Proc, string) {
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
	return list, kind
}
