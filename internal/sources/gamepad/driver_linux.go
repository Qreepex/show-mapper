//go:build linux

package gamepad

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/Qreepex/show-mapper/internal/core"
)

// This file is the Linux evdev backend. Everything is pure Go: ioctls and the
// event read loop go through syscall directly, so no CGO (and therefore no
// C/C++ toolchain) is needed - `make build-nocgo` and the CI matrix keep
// working.
//
// Two kinds of file handles are used on purpose:
//   - probe handles (os.File): short-lived, used for the ioctls that describe
//     a device. os.File.Fd() flips a file to blocking mode, which is fine here
//     because these are closed immediately.
//   - the event stream (syscall.Open with O_NONBLOCK + poll): the long-lived
//     descriptor. It must stay pollable, so it never goes through os.File.Fd().

// NewHW returns the Linux evdev hardware backend.
func NewHW() (HW, error) { return evdevHW{}, nil }

// --- ioctl plumbing ---------------------------------------------------------

// inputEvent is struct input_event with the 64-bit time_t layout Linux
// userspace sees on amd64/arm64.
type inputEvent struct {
	Sec   int64
	Usec  int64
	Type  uint16
	Code  uint16
	Value int32
}

type inputID struct {
	Bustype uint16
	Vendor  uint16
	Product uint16
	Version uint16
}

type inputAbsInfo struct {
	Value      int32
	Minimum    int32
	Maximum    int32
	Fuzz       int32
	Flat       int32
	Resolution int32
}

const (
	eviocgid = 0x80084502
	evKeyMax = 0x2ff
	evAbsMax = 0x3f
)

// maxEventBytes is the size of an evdev capability bit set.
const maxEventBytes = (evKeyMax + 8) / 8

// ioc builds an _IOC() request value.
func ioc(dir, typ, nr, size uintptr) uintptr {
	return (dir << 30) | (typ << 8) | nr | ((size & 0x3fff) << 16)
}

// eviocgbit builds EVIOCGBIT(ev, len).
func eviocgbit(ev, length uintptr) uintptr { return ioc(2, 'E', 0x20+ev, length) }

// eviocgname builds EVIOCGNAME(len).
func eviocgname(length uintptr) uintptr { return ioc(2, 'E', 0x06, length) }

// eviocgabs builds EVIOCGABS(axis).
func eviocgabs(axis uintptr) uintptr {
	return ioc(2, 'E', 0x40+axis, unsafe.Sizeof(inputAbsInfo{}))
}

func ioctl(fd, req uintptr, ptr unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(ptr))
	if errno != 0 {
		return errno
	}
	return nil
}

func hasBit(bits []byte, code uint16) bool {
	idx := int(code) / 8
	if idx >= len(bits) {
		return false
	}
	return bits[idx]&(1<<(code%8)) != 0
}

// listCodes returns all set codes in a capability bit set.
func listCodes(bits []byte, max uint16) []uint16 {
	out := []uint16{}
	for code := uint16(0); code <= max; code++ {
		if hasBit(bits, code) {
			out = append(out, code)
		}
	}
	return out
}

// --- device enumeration -----------------------------------------------------

type evdevHW struct{}

func (evdevHW) Devices() ([]DeviceInfo, error) {
	entries, err := filepath.Glob("/dev/input/event*")
	if err != nil {
		return nil, err
	}
	out := []DeviceInfo{}
	for _, path := range entries {
		if di, ok := probePath(path); ok {
			out = append(out, di)
		}
	}
	return out, nil
}

// probePath reports whether path is a game controller and, if so, its info.
// Unreadable nodes (permissions) are skipped silently.
func probePath(path string) (DeviceInfo, bool) {
	f, err := os.Open(path)
	if err != nil {
		return DeviceInfo{}, false
	}
	defer func() { _ = f.Close() }()
	fd := f.Fd()
	keys, axes, id := caps(fd)
	padKeys := filterJoystickKeys(keys)
	if len(padKeys) == 0 {
		return DeviceInfo{}, false // keyboard, mouse, touchpad, ...
	}
	return deviceInfo(fd, path, keys, axes, id), true
}

// caps reads the capability bit sets and the vendor/product id of an evdev fd.
func caps(fd uintptr) (keys, abs []uint16, id inputID) {
	_ = ioctl(fd, eviocgid, unsafe.Pointer(&id))

	keyBits := make([]byte, maxEventBytes)
	_ = ioctl(fd, eviocgbit(evTypeKey, uintptr(len(keyBits))), unsafe.Pointer(&keyBits[0]))

	absBits := make([]byte, maxEventBytes)
	_ = ioctl(fd, eviocgbit(evTypeAbs, uintptr(len(absBits))), unsafe.Pointer(&absBits[0]))

	return listCodes(keyBits, evKeyMax), listCodes(absBits, evAbsMax), id
}

func deviceInfo(fd uintptr, path string, keys, axes []uint16, id inputID) DeviceInfo {
	padKeys := filterJoystickKeys(keys)
	ctrlIDs := make([]string, 0, len(padKeys)+len(axes))
	for _, c := range ControlsFromCaps(padKeys, axes) {
		ctrlIDs = append(ctrlIDs, c.ID)
	}
	di := DeviceInfo{
		Name:       readName(fd),
		Path:       path,
		VendorID:   id.Vendor,
		ProductID:  id.Product,
		Axes:       len(axes),
		Buttons:    len(padKeys),
		ControlIDs: ctrlIDs,
	}
	di.Joystick = joydevFor(path)
	return di
}

// filterJoystickKeys keeps only gamepad/joystick buttons; combo HID devices
// (a pad that also emulates a keyboard) would otherwise flood the inventory.
func filterJoystickKeys(keys []uint16) []uint16 {
	out := make([]uint16, 0, len(keys))
	for _, k := range keys {
		if isJoystickButton(k) {
			out = append(out, k)
		}
	}
	return out
}

func readName(fd uintptr) string {
	buf := make([]byte, 256)
	if err := ioctl(fd, eviocgname(uintptr(len(buf))), unsafe.Pointer(&buf[0])); err != nil {
		return ""
	}
	if i := strings.IndexByte(string(buf), 0); i >= 0 {
		buf = buf[:i]
	}
	return strings.TrimSpace(string(buf))
}

// joydevFor finds the legacy /dev/input/jsN node of the same device via sysfs.
// Informational only (shown in the UI / `gamepad list`).
func joydevFor(eventPath string) string {
	base := filepath.Base(eventPath)
	patterns := []string{
		filepath.Join("/sys/class/input", base, "device", "input", "input*", "js*"),
		filepath.Join("/sys/class/input", base, "device", "js*"),
	}
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		if len(matches) > 0 {
			return "/dev/input/" + filepath.Base(matches[0])
		}
	}
	return ""
}

// --- opening a device -------------------------------------------------------

type evdevConn struct {
	f        *os.File // probe handle, kept open for EVIOCGABS metadata only
	raw      int      // non-blocking event stream descriptor
	name     string
	path     string
	controls []core.Control
	absInfo  map[uint16]inputAbsInfo
	closeMu  sync.Mutex
	closed   bool
	done     chan struct{}
}

func (c *evdevConn) Name() string             { return c.name }
func (c *evdevConn) Path() string             { return c.path }
func (c *evdevConn) Controls() []core.Control { return c.controls }

func (c *evdevConn) Close() error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	close(c.done)
	_ = syscall.Close(c.raw) // wakes the poll in readLoop
	if c.f != nil {
		_ = c.f.Close()
	}
	return nil
}

func (evdevHW) Open(req OpenRequest, onEvent func(RawEvent)) (Conn, error) {
	chosen, err := pickDevice(req)
	if err != nil {
		return nil, err
	}

	// Probe handle: ioctls only.
	f, err := os.Open(chosen)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, fmt.Errorf("permission denied opening %s - add your user to the \"input\" group (sudo usermod -aG input $USER, then log out and back in)", chosen)
		}
		return nil, err
	}

	fd := f.Fd()
	keys, axes, id := caps(fd)
	if len(filterJoystickKeys(keys)) == 0 {
		_ = f.Close()
		return nil, fmt.Errorf("%s is not a game controller", chosen)
	}
	di := deviceInfo(fd, chosen, keys, axes, id)

	// Cache axis ranges so values can be normalized without re-ioctl.
	absInfo := map[uint16]inputAbsInfo{}
	for _, code := range axes {
		var ai inputAbsInfo
		if err := ioctl(fd, eviocgabs(uintptr(code)), unsafe.Pointer(&ai)); err == nil {
			absInfo[code] = ai
		}
	}

	// Event stream: a separate, NON-BLOCKING descriptor driven by poll(2).
	raw, err := syscall.Open(chosen, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EACCES) {
			return nil, fmt.Errorf("permission denied opening %s - add your user to the \"input\" group (sudo usermod -aG input $USER, then log out and back in)", chosen)
		}
		return nil, err
	}

	conn := &evdevConn{
		f:        f,
		raw:      raw,
		name:     di.Name,
		path:     chosen,
		controls: ControlsFromCaps(filterJoystickKeys(keys), axes),
		absInfo:  absInfo,
		done:     make(chan struct{}),
	}

	go conn.readLoop(onEvent)
	return conn, nil
}

// pickDevice resolves the OpenRequest to a concrete evdev path.
func pickDevice(req OpenRequest) (string, error) {
	if req.Path != "" {
		return req.Path, nil
	}
	devices, err := evdevHW{}.Devices()
	if err != nil {
		return "", err
	}
	needle := strings.ToLower(req.Name)
	for _, d := range devices {
		if needle == "" || strings.Contains(strings.ToLower(d.Name), needle) {
			return d.Path, nil
		}
	}
	if needle != "" {
		return "", fmt.Errorf("no controller matching %q (found: %s)", req.Name, describeList(devices))
	}
	return "", errors.New("no controller found - connect one and check `show-mapper gamepad list`")
}

func describeList(list []DeviceInfo) string {
	if len(list) == 0 {
		return "none"
	}
	names := make([]string, 0, len(list))
	for _, d := range list {
		names = append(names, fmt.Sprintf("%q (%s)", d.Name, d.Path))
	}
	return strings.Join(names, ", ")
}

var eventSize = int(unsafe.Sizeof(inputEvent{}))

// readLoop waits for readability with select(2) and a short timeout, so the
// goroutine notices Close() (via c.done) without relying on a signal
// interrupting a blocked read. 10 wakeups/second cost nothing and keep
// shutdown deterministic.
func (c *evdevConn) readLoop(onEvent func(RawEvent)) {
	buf := make([]byte, eventSize*64)
	var tv syscall.Timeval
	for {
		select {
		case <-c.done:
			return
		default:
		}

		tv = syscall.Timeval{Sec: 0, Usec: 100_000} // 100 ms
		var rset syscall.FdSet
		setFdBit(&rset, c.raw)
		n, err := syscall.Select(c.raw+1, &rset, nil, nil, &tv)
		if err != nil {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			return
		}
		if n == 0 {
			continue // timeout: nothing to read, re-check done
		}

		// Drain everything currently available on the descriptor.
		for {
			read, err := syscall.Read(c.raw, buf)
			if err != nil {
				if errors.Is(err, syscall.EINTR) {
					continue
				}
				if errors.Is(err, syscall.EAGAIN) {
					break
				}
				return // device gone (pad asleep / unplugged)
			}
			if read <= 0 {
				break
			}
			for off := 0; off+eventSize <= read; off += eventSize {
				ie := *(*inputEvent)(unsafe.Pointer(&buf[off]))
				c.dispatch(ie, onEvent)
			}
		}
	}
}

// setFdBit sets fd in a select(2) fd_set.
func setFdBit(set *syscall.FdSet, fd int) {
	set.Bits[fd/64] |= 1 << (uint(fd) % 64)
}

func (c *evdevConn) dispatch(ie inputEvent, onEvent func(RawEvent)) {
	when := time.Unix(ie.Sec, ie.Usec*1000)
	switch ie.Type {
	case evTypeKey:
		onEvent(RawEvent{Type: ie.Type, Code: ie.Code, Value: ie.Value, When: when})
	case evTypeAbs:
		if ie.Code == absHat0X || ie.Code == absHat0Y {
			c.dispatchHat(ie, when, onEvent)
			return
		}
		var min, max int32
		if ai, ok := c.absInfo[ie.Code]; ok {
			min, max = ai.Minimum, ai.Maximum
		}
		onEvent(RawEvent{Type: ie.Type, Code: ie.Code, Value: ie.Value, Min: min, Max: max, When: when})
	}
}

// dispatchHat decodes a d-pad hat axis into four button-like controls
// (btn-up/btn-down/btn-left/btn-right).
func (c *evdevConn) dispatchHat(ie inputEvent, when time.Time, onEvent func(RawEvent)) {
	negative, positive := "left", "right"
	if ie.Code == absHat0Y {
		negative, positive = "up", "down"
	}
	emit := func(code uint16, down bool) {
		v := int32(0)
		if down {
			v = 1
		}
		onEvent(RawEvent{Type: evTypeKey, Code: code, Value: v, When: when})
	}
	emit(hatCode(negative), ie.Value < 0)
	emit(hatCode(positive), ie.Value > 0)
}
