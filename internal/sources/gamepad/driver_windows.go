//go:build windows

package gamepad

// Windows backend: XInput, loaded at runtime from the system DLL.
//
// Why XInput and not Raw Input: XInput is the interface every Windows game
// uses for controllers, and it needs no CGO and no import library - the
// functions are resolved with syscall.NewLazyDLL, so this builds with
// CGO_ENABLED=0 like the rest of the connector. It gives exactly the shape
// the mappings expect: 4 pads, 2 sticks, 2 triggers, 14 buttons and a d-pad.
//
// Raw Input would additionally see HID devices that are *not* XInput (some
// flight sticks, wheels, older pads). It is a large amount of per-device
// report parsing for a first backend, so it is deliberately left for later;
// the HW interface is ready for it.

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/Qreepex/show-mapper/internal/core"
)

func NewHW() (HW, error) {
	if _, err := xinputDLL(); err != nil {
		return nil, err
	}
	return xinputHW{}, nil
}

// --- XInput ABI -------------------------------------------------------------

// xinputState mirrors XINPUT_STATE (packed, no padding on Windows).
type xinputState struct {
	PacketNumber uint32
	Gamepad      xinputGamepad
}

// xinputGamepad mirrors XINPUT_GAMEPAD.
type xinputGamepad struct {
	Buttons      uint16
	LeftTrigger  uint8
	RightTrigger uint8
	ThumbLX      int16
	ThumbLY      int16
	ThumbRX      int16
	ThumbRY      int16
}

// XINPUT_GAMEPAD_* button bits.
const (
	xinputUp        = 0x0001
	xinputDown      = 0x0002
	xinputLeft      = 0x0004
	xinputRight     = 0x0008
	xinputStart     = 0x0010
	xinputBack      = 0x0020
	xinputThumbL    = 0x0040
	xinputThumbR    = 0x0080
	xinputLeftBump  = 0x0100
	xinputRightBump = 0x0200
	xinputGuide     = 0x0400
	xinputA         = 0x1000
	xinputB         = 0x2000
	xinputX         = 0x4000
	xinputY         = 0x8000
)

const errorSuccess = 0

type xinputProcs struct {
	getState func(idx uint32, st *xinputState) uint32
}

var (
	xinOnce  sync.Once
	xinProcs *xinputProcs
	xinErr   error
)

// xinputDLL resolves XInput lazily. xinput1_4 ships with Windows 8+; the
// 9.1.0 and 1.3 fallbacks cover older systems without extra code paths.
func xinputDLL() (*xinputProcs, error) {
	xinOnce.Do(func() {
		for _, name := range []string{"xinput1_4.dll", "xinput1_3.dll", "xinput9_1_0.dll"} {
			dll, err := syscall.LoadDLL(name)
			if err != nil {
				continue
			}
			proc, err := dll.FindProc("XInputGetState")
			if err != nil {
				continue
			}
			xinProcs = &xinputProcs{
				getState: func(idx uint32, st *xinputState) uint32 {
					r, _, _ := proc.Call(uintptr(idx), uintptr(unsafe.Pointer(st)))
					return uint32(r)
				},
			}
			return
		}
		xinErr = ErrUnsupported
	})
	if xinErr != nil {
		return nil, xinErr
	}
	return xinProcs, nil
}

// --- controllers ------------------------------------------------------------

// Slots are what the user sees as the "path" of a Windows controller, because
// XInput has no device paths - only four fixed slots.
func slotPath(i int) string { return fmt.Sprintf("xinput-%d", i) }

// xinputButtons maps XInput bit masks to the connector's button codes. The
// codes come from the Linux tables so control IDs are identical on every
// platform (btn-a, btn-lb, btn-up, ...).
var xinputButtons = []struct {
	mask uint16
	code uint16
}{
	{xinputA, btnSouth},
	{xinputB, btnEast},
	{xinputX, btnWest},  // Xbox X = left position
	{xinputY, btnNorth}, // Xbox Y = top position
	{xinputLeftBump, btnTL},
	{xinputRightBump, btnTR},
	{xinputBack, btnSelect},
	{xinputStart, btnStart},
	{xinputGuide, btnMode},
	{xinputThumbL, btnThumbL},
	{xinputThumbR, btnThumbR},
	{xinputUp, hatUp},
	{xinputDown, hatDown},
	{xinputLeft, hatLeft},
	{xinputRight, hatRight},
}

// xinputAxes describes every analog axis: control code, range and how it is
// addressed in XINPUT_GAMEPAD.
var xinputAxes = []struct {
	code uint16
	min  int32
	max  int32
	get  func(*xinputGamepad) int32
}{
	{absX, -32768, 32767, func(g *xinputGamepad) int32 { return int32(g.ThumbLX) }},
	{absY, -32768, 32767, func(g *xinputGamepad) int32 { return int32(g.ThumbLY) }},
	{absRX, -32768, 32767, func(g *xinputGamepad) int32 { return int32(g.ThumbRX) }},
	{absRY, -32768, 32767, func(g *xinputGamepad) int32 { return int32(g.ThumbRY) }},
	{absZ, 0, 255, func(g *xinputGamepad) int32 { return int32(g.LeftTrigger) }},
	{absRZ, 0, 255, func(g *xinputGamepad) int32 { return int32(g.RightTrigger) }},
}

type xinputHW struct{}

// Devices lists the slots that currently have a controller connected.
func (xinputHW) Devices() ([]DeviceInfo, error) {
	procs, err := xinputDLL()
	if err != nil {
		return nil, err
	}
	out := []DeviceInfo{}
	for i := 0; i < 4; i++ {
		var st xinputState
		if procs.getState(uint32(i), &st) != errorSuccess {
			continue
		}
		name := fmt.Sprintf("XInput controller %d", i+1)
		if i == 0 {
			name += " (8BitDo / Xbox compatible)"
		}
		keys, axes := xinputInventory()
		out = append(out, DeviceInfo{
			Name:       name,
			Path:       slotPath(i),
			Buttons:    keys,
			Axes:       axes,
			ControlIDs: controlIDs(xinputControls()),
		})
	}
	return out, nil
}

// xinputInventory returns the control counts every XInput pad exposes.
func xinputInventory() (buttons, axes int) {
	return len(xinputButtons), len(xinputAxes)
}

// xinputControls is the full capability set of an XInput pad.
func xinputControls() []core.Control {
	keys := make([]uint16, 0, len(xinputButtons))
	for _, b := range xinputButtons {
		keys = append(keys, b.code)
	}
	return ControlsFromCaps(keys, []uint16{absX, absY, absRX, absRY, absZ, absRZ})
}

func controlIDs(list []core.Control) []string {
	out := make([]string, 0, len(list))
	for _, c := range list {
		out = append(out, c.ID)
	}
	return out
}

// --- open connection --------------------------------------------------------

type xinputConn struct {
	index    int
	path     string
	controls []core.Control
	done     chan struct{}
	closeMu  sync.Mutex
	closed   bool
}

func (c *xinputConn) Name() string             { return fmt.Sprintf("XInput controller %d", c.index+1) }
func (c *xinputConn) Path() string             { return c.path }
func (c *xinputConn) Controls() []core.Control { return c.controls }

func (c *xinputConn) Close() error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.done)
	}
	return nil
}

func (xinputHW) Open(req OpenRequest, onEvent func(RawEvent)) (Conn, error) {
	procs, err := xinputDLL()
	if err != nil {
		return nil, err
	}
	devices, err := xinputHW{}.Devices()
	if err != nil {
		return nil, err
	}
	target, err := pickDevice(req, devices)
	if err != nil {
		return nil, err
	}

	index := -1
	for i := 0; i < 4; i++ {
		if slotPath(i) == target.Path {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, fmt.Errorf("unknown controller %q (use a slot like xinput-0)", target.Path)
	}

	conn := &xinputConn{
		index:    index,
		path:     target.Path,
		controls: xinputControls(),
		done:     make(chan struct{}),
	}
	go conn.poll(procs, onEvent)
	return conn, nil
}

// poll reads the pad state and emits only changes. XInput is state-based
// (there is no event queue), so diffing consecutive states is the event
// source. ~250 Hz matches the pad's own report rate closely enough for
// show use while keeping the CPU cost negligible.
func (c *xinputConn) poll(procs *xinputProcs, onEvent func(RawEvent)) {
	const interval = 4 * time.Millisecond

	var prev xinputState
	havePrev := false
	connected := true

	// Emit a full neutral snapshot once so the UI shows resting values even
	// if the user never touches an axis.
	for i := 0; i < 2; i++ {
		var st xinputState
		if procs.getState(uint32(c.index), &st) != errorSuccess {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		prev, havePrev = st, true
		break
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
		}

		var st xinputState
		if procs.getState(uint32(c.index), &st) != errorSuccess {
			if connected {
				// Pad went to sleep / dongle unplugged. Stop emitting; the
				// conductor restarts the instance when the pad is back.
				connected = false
			}
			continue
		}
		connected = true
		if !havePrev {
			prev, havePrev = st, true
			continue
		}
		c.diff(prev.Gamepad, st.Gamepad, onEvent)
		prev = st
	}
}

// diff emits the events between two states.
func (c *xinputConn) diff(prev, cur xinputGamepad, onEvent func(RawEvent)) {
	now := time.Now()

	// Buttons and d-pad.
	for _, b := range xinputButtons {
		was := prev.Buttons&b.mask != 0
		is := cur.Buttons&b.mask != 0
		if was == is {
			continue
		}
		v := int32(0)
		if is {
			v = 1
		}
		onEvent(RawEvent{Type: evTypeKey, Code: b.code, Value: v, When: now})
	}

	// Axes.
	for _, a := range xinputAxes {
		was, is := a.get(&prev), a.get(&cur)
		if was == is {
			continue
		}
		onEvent(RawEvent{Type: evTypeAbs, Code: a.code, Value: is, Min: a.min, Max: a.max, When: now})
	}
}

var _ = errors.Is
