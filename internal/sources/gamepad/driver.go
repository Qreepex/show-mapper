package gamepad

import (
	"errors"
	"time"

	"github.com/Qreepex/show-mapper/internal/core"
)

// ErrUnsupported is returned by NewHW on platforms without a Linux evdev
// backend (Windows/macOS). It is permanent: retrying cannot succeed.
var ErrUnsupported = errors.New("no game controller backend available on this platform — Linux (evdev), Windows (XInput) and macOS (IOKit) are supported; release binaries include the backend")

// PermanentNoCGO reports the CGO-less macOS case (IOKit needs CGO).
func PermanentNoCGO() error {
	return errors.New("the gamepad connector needs CGO on macOS (IOKit). A CGO_ENABLED=0 build has no controller support - use a release binary or build with CGO_ENABLED=1")
}

// RawEvent is one decoded device event (Type/Code/Value plus the axis range for
// analog axes). Exported so the `gamepad monitor` helper can render it.
type RawEvent struct {
	Type  uint16
	Code  uint16
	Value int32
	Min   int32
	Max   int32
	When  time.Time
}

// DeviceInfo describes one visible controller.
type DeviceInfo struct {
	Name       string   `json:"name"`
	Path       string   `json:"path"`     // /dev/input/eventN
	Joystick   string   `json:"joystick"` // /dev/input/jsN, when present
	VendorID   uint16   `json:"vendorId"`
	ProductID  uint16   `json:"productId"`
	Physical   string   `json:"physical"`
	Axes       int      `json:"axes"`
	Buttons    int      `json:"buttons"`
	ControlIDs []string `json:"controlIds,omitempty"`
}

// OpenRequest selects which device to open.
type OpenRequest struct {
	// Name is a case-insensitive substring of the kernel device name.
	Name string
	// Path is an exact evdev node; wins over Name.
	Path string
}

// Conn is an open controller connection.
type Conn interface {
	Name() string
	Path() string
	// Controls is the capability-derived control inventory of the device.
	Controls() []core.Control
	Close() error
}

// HW abstracts the OS gamepad stack (Linux evdev today).
type HW interface {
	// Devices lists controllers currently present.
	Devices() ([]DeviceInfo, error)
	// Open opens one controller; onEvent is invoked for every event.
	Open(req OpenRequest, onEvent func(RawEvent)) (Conn, error)
}
