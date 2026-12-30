package main

import (
	"errors"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

func sysDLL(name string) *syscall.LazyDLL {
	return syscall.NewLazyDLL(os.Getenv("SystemRoot") + `\System32\` + name)
}

var (
	kernel32 = sysDLL("kernel32.dll")
	ntdll    = sysDLL("ntdll.dll")
	ole32    = sysDLL("ole32.dll")
	combase  = sysDLL("combase.dll")
	shell32  = sysDLL("shell32.dll")
	shcore   = sysDLL("shcore.dll")

	procMTAUsage      = ole32.NewProc("CoIncrementMTAUsage")
	procCreate        = ole32.NewProc("CoCreateInstance")
	procTaskMemFree   = ole32.NewProc("CoTaskMemFree")
	procGetFactory    = combase.NewProc("RoGetActivationFactory")
	procNewString     = combase.NewProc("WindowsCreateString")
	procStringBuffer  = combase.NewProc("WindowsGetStringRawBuffer")
	procDeleteString  = combase.NewProc("WindowsDeleteString")
	procParsingName   = shell32.NewProc("SHCreateItemFromParsingName")
	procStreamOverRAS = shcore.NewProc("CreateStreamOverRandomAccessStream")
)

var comInit = sync.OnceFunc(func() {
	var cookie uintptr
	if procMTAUsage.Find() == nil {
		procMTAUsage.Call(uintptr(unsafe.Pointer(&cookie)))
	}
})

type hresult uint32

func (h hresult) Error() string { return "HRESULT 0x" + hex32(uint32(h)) }

func hex32(v uint32) string {
	const digits = "0123456789abcdef"
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = digits[v&15]
		v >>= 4
	}
	return string(b)
}

func check(r uintptr) error {
	if int32(r) < 0 {
		return hresult(r)
	}
	return nil
}

type com struct{ vtbl *[64]uintptr }

//go:uintptrescapes
func (p *com) call(method int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(p.vtbl[method], append([]uintptr{uintptr(unsafe.Pointer(p))}, args...)...)
	return check(r)
}

func (p *com) get(method int) (*com, error) {
	var out *com
	if err := p.call(method, uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("not available")
	}
	return out, nil
}

func (p *com) query(iid *syscall.GUID) (*com, error) {
	var out *com
	err := p.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	if err == nil && out == nil {
		err = errors.New("not available")
	}
	return out, err
}

func (p *com) release() {
	if p != nil {
		p.call(2)
	}
}

func (p *com) int32(method int) (v int32) {
	p.call(method, uintptr(unsafe.Pointer(&v)))
	return
}

func (p *com) int64(method int) (v int64) {
	p.call(method, uintptr(unsafe.Pointer(&v)))
	return
}

func (p *com) bool(method int) bool {
	var v byte
	return p.call(method, uintptr(unsafe.Pointer(&v))) == nil && v != 0
}

func (p *com) text(method int) string {
	var h uintptr
	if p.call(method, uintptr(unsafe.Pointer(&h))) != nil || h == 0 {
		return ""
	}
	defer procDeleteString.Call(h)
	var n uint32
	r, _, _ := procStringBuffer.Call(h, uintptr(unsafe.Pointer(&n)))
	return wide(r, int(n))
}

func pointer(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func wide(p uintptr, n int) string {
	if p == 0 || n <= 0 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(pointer(p)), n))
}

func wideZ(p uintptr) string {
	if p == 0 {
		return ""
	}
	n := 0
	for *(*uint16)(unsafe.Add(pointer(p), n*2)) != 0 {
		n++
	}
	return wide(p, n)
}

func utf16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func createObject(clsid, iid *syscall.GUID) (*com, error) {
	comInit()
	var out *com
	const all = 0x17
	r, _, _ := procCreate.Call(uintptr(unsafe.Pointer(clsid)), 0, all, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, check(r)
}

func activationFactory(class string, iid *syscall.GUID) (*com, error) {
	comInit()
	if err := procGetFactory.Find(); err != nil {
		return nil, err
	}
	var h uintptr
	r, _, _ := procNewString.Call(uintptr(unsafe.Pointer(utf16(class))), uintptr(len(class)), uintptr(unsafe.Pointer(&h)))
	if err := check(r); err != nil {
		return nil, err
	}
	defer procDeleteString.Call(h)
	var out *com
	r, _, _ = procGetFactory.Call(h, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, check(r)
}

var iidAsyncInfo = syscall.GUID{Data1: 0x36, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}

func await(op *com) error {
	info, err := op.query(&iidAsyncInfo)
	if err != nil {
		return err
	}
	defer info.release()
	for end := time.Now().Add(900 * time.Millisecond); ; time.Sleep(2 * time.Millisecond) {
		switch info.int32(7) {
		case 0:
		case 1:
			return nil
		default:
			return errors.New("operation failed")
		}
		if time.Now().After(end) {
			info.call(9)
			return errors.New("operation timed out")
		}
	}
}

func awaitResult(op *com, err error) (*com, error) {
	if err != nil {
		return nil, err
	}
	defer op.release()
	if err := await(op); err != nil {
		return nil, err
	}
	return op.get(8)
}
