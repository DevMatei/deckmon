package main

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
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

func readStr(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readUint(p string) (uint64, bool) {
	v, err := strconv.ParseUint(readStr(p), 10, 64)
	return v, err == nil
}

func r1(v float64) float64 { return math.Round(v*10) / 10 }

func fp(v float64) *float64 { v = r1(v); return &v }

type cpuT struct{ idle, total uint64 }

type collector struct {
	host, os, kernel, model string
	ncpu                    int
	pageSize                uint64

	last   time.Time
	cpu    []cpuT
	rx, tx uint64
	dr, dw uint64
	proc   map[int]uint64
	cg     map[int]string
	gpuDir string
}

func newCollector(name string) *collector {
	c := &collector{host: name, pageSize: uint64(os.Getpagesize()), proc: map[int]uint64{}}
	if c.host == "" {
		c.host, _ = os.Hostname()
	}
	c.kernel = readStr("/proc/sys/kernel/osrelease")
	c.os = "Linux"
	if f, err := os.Open("/etc/os-release"); err == nil {
		s := bufio.NewScanner(f)
		for s.Scan() {
			k, v, ok := strings.Cut(s.Text(), "=")
			if ok && (k == "PRETTY_NAME" || (k == "NAME" && c.os == "Linux")) {
				c.os = strings.Trim(v, `"`)
			}
		}
		f.Close()
	}
	if f, err := os.Open("/proc/cpuinfo"); err == nil {
		s := bufio.NewScanner(f)
		for s.Scan() {
			k, v, ok := strings.Cut(s.Text(), ":")
			k = strings.TrimSpace(k)
			if ok && c.model == "" && (k == "model name" || k == "Model" || k == "Hardware") {
				c.model = strings.Join(strings.Fields(v), " ")
			}
		}
		f.Close()
	}
	if m, _ := filepath.Glob("/sys/class/drm/card*/device/gpu_busy_percent"); len(m) > 0 {
		c.gpuDir = filepath.Dir(m[0])
	}
	return c
}

func readCPU() []cpuT {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return nil
	}
	var out []cpuT
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "cpu") {
			break
		}
		var t cpuT
		for i, s := range strings.Fields(line)[1:] {
			if i >= 8 {
				break
			}
			v, _ := strconv.ParseUint(s, 10, 64)
			t.total += v
			if i == 3 || i == 4 {
				t.idle += v
			}
		}
		out = append(out, t)
	}
	return out
}

func pct(a, b cpuT) float64 {
	dt := float64(b.total - a.total)
	if b.total <= a.total || dt == 0 {
		return 0
	}
	return r1(100 * (dt - float64(b.idle-a.idle)) / dt)
}

func readMem() map[string]uint64 {
	m := map[string]uint64{}
	data, _ := os.ReadFile("/proc/meminfo")
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		n, _ := strconv.ParseUint(f[0], 10, 64)
		m[k] = n * 1024
	}
	return m
}

var skipIface = []string{"lo", "docker", "veth", "br-", "virbr", "tun", "tap", "wg", "tailscale", "zt", "vnet", "cni", "flannel"}

func readNet() (rx, tx uint64, iface string) {
	data, _ := os.ReadFile("/proc/net/dev")
	var best uint64
	for _, line := range strings.Split(string(data), "\n") {
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		skip := false
		for _, p := range skipIface {
			if strings.HasPrefix(name, p) {
				skip = true
				break
			}
		}
		f := strings.Fields(rest)
		if skip || len(f) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(f[0], 10, 64)
		t, _ := strconv.ParseUint(f[8], 10, 64)
		rx += r
		tx += t
		if r+t >= best {
			best, iface = r+t, name
		}
	}
	return
}

var skipBlock = []string{"loop", "ram", "zram", "dm-", "md", "sr", "fd", "nbd"}

func readDiskIO() (r, w uint64) {
	data, _ := os.ReadFile("/proc/diskstats")
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		name := f[2]
		skip := false
		for _, p := range skipBlock {
			if strings.HasPrefix(name, p) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		if _, err := os.Stat("/sys/block/" + name); err != nil {
			continue
		}
		rs, _ := strconv.ParseUint(f[5], 10, 64)
		ws, _ := strconv.ParseUint(f[9], 10, 64)
		r += rs * 512
		w += ws * 512
	}
	return
}

var realFS = map[string]bool{"ext2": true, "ext3": true, "ext4": true, "btrfs": true, "xfs": true, "f2fs": true, "zfs": true, "bcachefs": true, "jfs": true}

func readDisks() []Disk {
	data, _ := os.ReadFile("/proc/mounts")
	seen := map[string]bool{}
	var out []Disk
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || !realFS[f[2]] || seen[f[0]] {
			continue
		}
		mp := strings.ReplaceAll(f[1], `\040`, " ")
		var st syscall.Statfs_t
		if syscall.Statfs(mp, &st) != nil || st.Blocks == 0 {
			continue
		}
		seen[f[0]] = true
		bs := uint64(st.Bsize)
		out = append(out, Disk{M: mp, Total: st.Blocks * bs, Used: (st.Blocks - st.Bfree) * bs})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].M == "/" || out[j].M == "/" {
			return out[i].M == "/"
		}
		return out[i].Total > out[j].Total
	})
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func readTemps() (cpu, gpu, nvme *float64) {
	cpuPri := 99
	dirs, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, d := range dirs {
		name := readStr(d + "/name")
		inputs, _ := filepath.Glob(d + "/temp*_input")
		for _, in := range inputs {
			v, ok := readUint(in)
			if !ok {
				continue
			}
			t := float64(v) / 1000
			label := readStr(strings.TrimSuffix(in, "_input") + "_label")
			pri := 99
			switch name {
			case "k10temp", "zenpower":
				if label == "Tctl" || label == "Tdie" {
					pri = 0
				}
			case "coretemp":
				if strings.HasPrefix(label, "Package") {
					pri = 0
				} else {
					pri = 2
				}
			case "cpu_thermal", "cpu-thermal", "soc_thermal", "cpu0_thermal":
				pri = 1
			case "acpitz":
				pri = 5
			case "amdgpu", "radeon", "nouveau", "i915", "xe":
				if gpu == nil || label == "edge" {
					gpu = fp(t)
				}
			case "nvme":
				if nvme == nil || t > *nvme {
					nvme = fp(t)
				}
			}
			if pri < cpuPri {
				cpuPri, cpu = pri, fp(t)
			}
		}
	}
	if cpu == nil {
		zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*")
		for _, z := range zones {
			ty := readStr(z + "/type")
			if ty == "x86_pkg_temp" || strings.Contains(ty, "cpu") {
				if v, ok := readUint(z + "/temp"); ok {
					cpu = fp(float64(v) / 1000)
					break
				}
			}
		}
	}
	return
}

func readMHz() int {
	files, _ := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq")
	var sum, n uint64
	for _, f := range files {
		if v, ok := readUint(f); ok {
			sum += v
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return int(sum / n / 1000)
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
	f.MHz = readMHz()

	if up := strings.Fields(readStr("/proc/uptime")); len(up) > 0 {
		v, _ := strconv.ParseFloat(up[0], 64)
		f.Uptime = int64(v)
	}
	if la := strings.Fields(readStr("/proc/loadavg")); len(la) >= 3 {
		for i := 0; i < 3; i++ {
			f.Load[i], _ = strconv.ParseFloat(la[i], 64)
		}
	}

	m := readMem()
	f.MemTotal = m["MemTotal"]
	f.MemUsed = m["MemTotal"] - m["MemAvailable"]
	f.SwapTotal = m["SwapTotal"]
	f.SwapUsed = m["SwapTotal"] - m["SwapFree"]

	f.TempCPU, f.TempGPU, f.TempNVMe = readTemps()
	if c.gpuDir != "" {
		if v, ok := readUint(c.gpuDir + "/gpu_busy_percent"); ok {
			f.GPU = fp(float64(v))
			f.VRAMUsed, _ = readUint(c.gpuDir + "/mem_info_vram_used")
			f.VRAMTotal, _ = readUint(c.gpuDir + "/mem_info_vram_total")
		}
	}

	rx, tx, iface := readNet()
	dr, dw := readDiskIO()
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
