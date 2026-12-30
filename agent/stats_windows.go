package main

import (
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	iphlpapi = sysDLL("iphlpapi.dll")
	pdh      = sysDLL("pdh.dll")
	gdi32    = sysDLL("gdi32.dll")

	procQuerySystem   = ntdll.NewProc("NtQuerySystemInformation")
	procQuerySystemEx = ntdll.NewProc("NtQuerySystemInformationEx")
	procGroupCount    = kernel32.NewProc("GetActiveProcessorGroupCount")
	procMemoryStatus  = kernel32.NewProc("GlobalMemoryStatusEx")
	procTickCount     = kernel32.NewProc("GetTickCount64")
	procDrives        = kernel32.NewProc("GetLogicalDrives")
	procDriveType     = kernel32.NewProc("GetDriveTypeW")
	procDiskSpace     = kernel32.NewProc("GetDiskFreeSpaceExW")
	procIfTable       = iphlpapi.NewProc("GetIfTable2")
	procFreeMib       = iphlpapi.NewProc("FreeMibTable")
	procPdhOpen       = pdh.NewProc("PdhOpenQueryW")
	procPdhAdd        = pdh.NewProc("PdhAddEnglishCounterW")
	procPdhCollect    = pdh.NewProc("PdhCollectQueryData")
	procPdhArray      = pdh.NewProc("PdhGetFormattedCounterArrayW")
	procEnumAdapters  = gdi32.NewProc("D3DKMTEnumAdapters2")
	procQueryAdapter  = gdi32.NewProc("D3DKMTQueryAdapterInfo")
)

const (
	cpuKey     = `HARDWARE\DESCRIPTION\System\CentralProcessor\0`
	versionKey = `SOFTWARE\Microsoft\Windows NT\CurrentVersion`
)

type platform struct {
	baseMHz float64
	pdh     uintptr
	perf    uintptr
	queue   uintptr
	engines uintptr
	vram    uintptr
	thermal uintptr
	items   []pdhItem
	gpu     *adapter
	load    [3]float64
	loaded  bool
	drives  []string
	scanned time.Time
	nvme    *float64
	nvmeAt  time.Time
	procBuf []uint64
	proc    map[int]*process
	session uint32
}

func regValue(path, name string) []byte {
	var k syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, utf16(path), 0, syscall.KEY_READ, &k) != nil {
		return nil
	}
	defer syscall.RegCloseKey(k)
	b := make([]byte, 1024)
	n := uint32(len(b))
	if syscall.RegQueryValueEx(k, utf16(name), nil, nil, &b[0], &n) != nil {
		return nil
	}
	return b[:n]
}

func regText(path, name string) string {
	b := regValue(path, name)
	if len(b) < 2 {
		return ""
	}
	return strings.TrimSpace(wide(uintptr(unsafe.Pointer(&b[0])), len(b)/2))
}

func regNumber(path, name string) uint32 {
	b := regValue(path, name)
	if len(b) != 4 {
		return 0
	}
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func (c *collector) identify() {
	build := regText(versionKey, "CurrentBuildNumber")
	c.os = regText(versionKey, "ProductName")
	if c.os == "" {
		c.os = "Windows"
	}
	if n, _ := strconv.Atoi(build); n >= 22000 {
		c.os = strings.Replace(c.os, "Windows 10", "Windows 11", 1)
	}
	c.kernel = strconv.Itoa(int(regNumber(versionKey, "CurrentMajorVersionNumber"))) + "." +
		strconv.Itoa(int(regNumber(versionKey, "CurrentMinorVersionNumber"))) + "." + build + "." +
		strconv.Itoa(int(regNumber(versionKey, "UBR")))
	c.model = strings.Join(strings.Fields(regText(cpuKey, "ProcessorNameString")), " ")
	c.baseMHz = float64(regNumber(cpuKey, "~MHz"))
	c.session = ownSession()

	if r, _, _ := procPdhOpen.Call(0, 0, uintptr(unsafe.Pointer(&c.pdh))); r != 0 {
		c.pdh = 0
		return
	}
	c.perf = c.counter(`\Processor Information(_Total)\% Processor Performance`)
	c.queue = c.counter(`\System\Processor Queue Length`)
	c.thermal = c.counter(`\Thermal Zone Information(*)\High Precision Temperature`)
	if c.gpu = findAdapter(); c.gpu != nil {
		c.engines = c.counter(`\GPU Engine(*)\Utilization Percentage`)
		c.vram = c.counter(`\GPU Adapter Memory(*)\Dedicated Usage`)
	}
}

func (c *collector) counter(path string) (h uintptr) {
	if r, _, _ := procPdhAdd.Call(c.pdh, uintptr(unsafe.Pointer(utf16(path))), 0, uintptr(unsafe.Pointer(&h))); r != 0 {
		return 0
	}
	return h
}

type pdhItem struct {
	name   uintptr
	status uint32
	_      uint32
	value  float64
}

func (c *collector) values(counter uintptr, each func(name string, v float64)) {
	if counter == 0 {
		return
	}
	const double, noCap, moreData = 0x200, 0x8000, 0x800007d2
	if len(c.items) == 0 {
		c.items = make([]pdhItem, 64)
	}
	for try := 0; try < 3; try++ {
		size := uint32(len(c.items)) * uint32(unsafe.Sizeof(pdhItem{}))
		var n uint32
		r, _, _ := procPdhArray.Call(counter, double|noCap, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&c.items[0])))
		if uint32(r) == moreData {
			c.items = make([]pdhItem, int(size)/int(unsafe.Sizeof(pdhItem{}))+64)
			continue
		}
		if r != 0 {
			return
		}
		for _, it := range c.items[:n] {
			if it.status <= 1 && !math.IsNaN(it.value) {
				each(wideZ(it.name), it.value)
			}
		}
		return
	}
}

type cpuTimes struct {
	idle, kernel, user, dpc, interrupt int64
	interrupts                         uint32
	_                                  uint32
}

func readCPU() []cpuT {
	const processorPerformance = 8
	groups := 1
	if n, _, _ := procGroupCount.Call(); n > 1 {
		groups = int(n)
	}
	out := []cpuT{{}}
	for g := 0; g < groups; g++ {
		var buf [64]cpuTimes
		var n uint32
		var r uintptr
		if groups == 1 {
			r, _, _ = procQuerySystem.Call(processorPerformance, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n)))
		} else {
			group := uint16(g)
			r, _, _ = procQuerySystemEx.Call(processorPerformance, uintptr(unsafe.Pointer(&group)), 2, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n)))
		}
		if r != 0 {
			return nil
		}
		for _, t := range buf[:int(n)/int(unsafe.Sizeof(buf[0]))] {
			v := cpuT{idle: uint64(t.idle), total: uint64(t.kernel + t.user)}
			out[0].idle += v.idle
			out[0].total += v.total
			out = append(out, v)
		}
	}
	return out
}

func (c *collector) readSystem(f *Frame, elapsed float64) {
	if c.pdh != 0 {
		procPdhCollect.Call(c.pdh)
	}
	f.MHz = int(c.baseMHz)
	c.values(c.perf, func(_ string, v float64) {
		if v > 0 {
			f.MHz = int(c.baseMHz * v / 100)
		}
	})
	ms, _, _ := procTickCount.Call()
	f.Uptime = int64(ms) / 1000
	c.readLoad(f, elapsed)
	readMemory(f)

	hottest := 0.0
	c.values(c.thermal, func(_ string, v float64) { hottest = math.Max(hottest, v/10-273.15) })
	if hottest > 0 && hottest < 150 {
		f.TempCPU = fp(hottest)
	}
	if time.Since(c.nvmeAt) >= 5*time.Second {
		c.nvmeAt = time.Now()
		c.nvme = c.driveTemp()
	}
	f.TempNVMe = c.nvme
	c.readGPU(f)
}

// Windows has no load average, so it is built the same way Linux does it: running plus waiting threads, averaged over 1, 5 and 15 minutes.
func (c *collector) readLoad(f *Frame, elapsed float64) {
	active := f.CPU / 100 * float64(c.ncpu)
	c.values(c.queue, func(_ string, v float64) { active += v })
	for i, minutes := range []float64{1, 5, 15} {
		if !c.loaded {
			c.load[i] = active
		} else {
			k := math.Exp(-elapsed / 60 / minutes)
			c.load[i] = c.load[i]*k + active*(1-k)
		}
		f.Load[i] = math.Round(c.load[i]*100) / 100
	}
	c.loaded = c.loaded || elapsed > 0
}

func readMemory(f *Frame) {
	var m struct {
		length, load                                                   uint32
		total, avail, totalPage, availPage, totalVirt, availVirt, extV uint64
	}
	m.length = uint32(unsafe.Sizeof(m))
	if r, _, _ := procMemoryStatus.Call(uintptr(unsafe.Pointer(&m))); r != 0 {
		f.MemTotal, f.MemUsed = m.total, m.total-m.avail
	}
	const pageFiles = 18
	type pageFile struct {
		next, total, used, peak uint32
		name                    [2]uintptr
	}
	var buf [512]uint64
	var n uint32
	if r, _, _ := procQuerySystem.Call(pageFiles, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n))); r != 0 || n == 0 {
		return
	}
	page := uint64(os.Getpagesize())
	for off := uintptr(0); off+unsafe.Sizeof(pageFile{}) <= unsafe.Sizeof(buf); {
		p := (*pageFile)(unsafe.Add(unsafe.Pointer(&buf[0]), off))
		f.SwapTotal += uint64(p.total) * page
		f.SwapUsed += uint64(p.used) * page
		if p.next == 0 {
			break
		}
		off += uintptr(p.next)
	}
}

type adapter struct {
	handle uint32
	luid   string
	vram   uint64
}

func (a *adapter) query(kind uint32, data unsafe.Pointer, size uintptr) bool {
	q := struct {
		adapter, kind uint32
		data          unsafe.Pointer
		size          uint32
	}{a.handle, kind, data, uint32(size)}
	r, _, _ := procQueryAdapter.Call(uintptr(unsafe.Pointer(&q)))
	return r == 0
}

func findAdapter() *adapter {
	if procEnumAdapters.Find() != nil {
		return nil
	}
	type info struct {
		handle, low uint32
		high        int32
		sources     uint32
		precise     int32
	}
	var list [32]info
	enum := struct {
		n    uint32
		list *info
	}{uint32(len(list)), &list[0]}
	if r, _, _ := procEnumAdapters.Call(uintptr(unsafe.Pointer(&enum))); r != 0 {
		return nil
	}
	const segmentSize, adapterType, software = 3, 15, 1 << 2
	var best *adapter
	for _, i := range list[:min(int(enum.n), len(list))] {
		a := &adapter{handle: i.handle, luid: "luid_0x" + hex32(uint32(i.high)) + "_0x" + hex32(i.low) + "_"}
		var kind uint32
		if a.query(adapterType, unsafe.Pointer(&kind), 4) && kind&software != 0 {
			continue
		}
		var mem struct{ dedicated, system, shared uint64 }
		a.query(segmentSize, unsafe.Pointer(&mem), unsafe.Sizeof(mem))
		a.vram = mem.dedicated
		if best == nil || a.vram > best.vram {
			best = a
		}
	}
	return best
}

func (c *collector) readGPU(f *Frame) {
	if c.gpu == nil {
		return
	}
	if c.engines != 0 {
		engines := map[string]float64{}
		c.values(c.engines, func(name string, v float64) {
			name = strings.ToLower(name)
			if i := strings.Index(name, "_eng_"); i >= 0 && strings.Contains(name, c.gpu.luid) {
				engines[name[i:]] += v
			}
		})
		busiest := 0.0
		for _, v := range engines {
			busiest = math.Max(busiest, v)
		}
		f.GPU = fp(math.Min(100, busiest))
	}
	if c.gpu.vram > 0 {
		f.VRAMTotal = c.gpu.vram
		c.values(c.vram, func(name string, v float64) {
			if strings.Contains(strings.ToLower(name), c.gpu.luid) {
				f.VRAMUsed += uint64(v)
			}
		})
	}
	const perfData = 62
	var p struct {
		index                                        uint32
		memFreq, maxFreq, maxFreqOC, memBand, pcieBW uint64
		fan, power, temp                             uint32
		override                                     uint8
	}
	if c.gpu.query(perfData, unsafe.Pointer(&p), unsafe.Sizeof(p)) && p.temp > 0 && p.temp < 1500 {
		f.TempGPU = fp(float64(p.temp) / 10)
	}
}

type ifRow struct {
	luid        uint64
	index       uint32
	guid        [16]byte
	alias       [257]uint16
	description [257]uint16
	addrLen     uint32
	addrs       [64]byte
	mtu, kind   uint32
	_           [5]uint32
	flags       uint8
	oper, admin uint32
	media       uint32
	network     [16]byte
	connection  uint32
	tx, rx      uint64
	inOctets    uint64
	_           [8]uint64
	outOctets   uint64
	_           [8]uint64
}

// These layouts come from the Windows headers, so a wrong size should not build.
var (
	_ = [1]struct{}{}[unsafe.Sizeof(ifRow{})-1352]
	_ = [1]struct{}{}[unsafe.Offsetof(ifRow{}.outOctets)-1280]
	_ = [1]struct{}{}[unsafe.Offsetof(processInfo{}.workingSet)-144]
	_ = [1]struct{}{}[unsafe.Sizeof(cpuTimes{})-48]
	_ = [1]struct{}{}[unsafe.Sizeof(pdhItem{})-24]
)

func readNet() (rx, tx uint64, iface string) {
	const hardware, filter, up = 1, 2, 1
	var table uintptr
	if r, _, _ := procIfTable.Call(uintptr(unsafe.Pointer(&table))); r != 0 || table == 0 {
		return
	}
	defer procFreeMib.Call(table)
	n := *(*uint32)(pointer(table))
	rows := unsafe.Slice((*ifRow)(unsafe.Add(pointer(table), 8)), n)
	var best uint64
	for i := range rows {
		r := &rows[i]
		if r.flags&hardware == 0 || r.flags&filter != 0 || r.oper != up {
			continue
		}
		rx += r.inOctets
		tx += r.outOctets
		if sum := r.inOctets + r.outOctets; sum >= best {
			best, iface = sum, syscall.UTF16ToString(r.alias[:])
		}
	}
	return
}

// Opening a drive with no access rights is enough for these queries and needs no admin.
func openDrive(path string) (syscall.Handle, bool) {
	h, err := syscall.CreateFile(utf16(path), 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	return h, err == nil
}

func (c *collector) physicalDrives() []string {
	if c.scanned.IsZero() || time.Since(c.scanned) > 30*time.Second {
		c.scanned = time.Now()
		c.drives = c.drives[:0]
		for i := 0; i < 32; i++ {
			p := `\\.\PhysicalDrive` + strconv.Itoa(i)
			if h, ok := openDrive(p); ok {
				syscall.CloseHandle(h)
				c.drives = append(c.drives, p)
			}
		}
	}
	return c.drives
}

func (c *collector) readDiskIO() (r, w uint64) {
	const diskPerformance = 0x70020
	for _, d := range c.physicalDrives() {
		h, ok := openDrive(d)
		if !ok {
			continue
		}
		var buf [16]uint64
		var n uint32
		if syscall.DeviceIoControl(h, diskPerformance, nil, 0, (*byte)(unsafe.Pointer(&buf[0])), uint32(unsafe.Sizeof(buf)), &n, nil) == nil {
			r += buf[0]
			w += buf[1]
		}
		syscall.CloseHandle(h)
	}
	return
}

func (c *collector) driveTemp() (hottest *float64) {
	const queryProperty, deviceTemperature = 0x2d1400, 52
	for _, d := range c.physicalDrives() {
		h, ok := openDrive(d)
		if !ok {
			continue
		}
		query := [3]uint32{deviceTemperature}
		var out struct {
			version, size     uint32
			critical, warning int16
			count             uint16
			_                 [2]byte
			_                 [2]uint32
			info              [16]struct {
				index             uint16
				temp, over, under int16
				_                 [2]uint32
			}
		}
		var n uint32
		if syscall.DeviceIoControl(h, queryProperty, (*byte)(unsafe.Pointer(&query[0])), 12, (*byte)(unsafe.Pointer(&out)), uint32(unsafe.Sizeof(out)), &n, nil) == nil {
			for _, i := range out.info[:min(int(out.count), len(out.info))] {
				if i.temp > 0 && i.temp < 150 && (hottest == nil || float64(i.temp) > *hottest) {
					hottest = fp(float64(i.temp))
				}
			}
		}
		syscall.CloseHandle(h)
	}
	return
}

func readDisks() []Disk {
	const fixed = 3
	mask, _, _ := procDrives.Call()
	system := strings.ToUpper(os.Getenv("SystemDrive"))
	var out []Disk
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		name := string(rune('A'+i)) + ":"
		root := utf16(name + `\`)
		if t, _, _ := procDriveType.Call(uintptr(unsafe.Pointer(root))); t != fixed {
			continue
		}
		var avail, total, free uint64
		if r, _, _ := procDiskSpace.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&free))); r == 0 || total == 0 {
			continue
		}
		out = append(out, Disk{M: name, Total: total, Used: total - free})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].M == system || out[j].M == system {
			return out[i].M == system
		}
		return out[i].Total > out[j].Total
	})
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}
