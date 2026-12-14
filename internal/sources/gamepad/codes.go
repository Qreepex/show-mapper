package gamepad

// Linux input event codes (subset of linux/input-event-codes.h).
// Defined here instead of importing a C header so the package stays pure Go
// and builds on every platform.
const (
	evTypeSync = 0x00
	evTypeKey  = 0x01
	evTypeAbs  = 0x03

	// Absolute axes.
	absX        = 0x00
	absY        = 0x01
	absZ        = 0x02
	absRX       = 0x03
	absRY       = 0x04
	absRZ       = 0x05
	absThrottle = 0x06
	absRudder   = 0x07
	absWheel    = 0x08
	absGas      = 0x09
	absBrake    = 0x0a
	absHat0X    = 0x10
	absHat0Y    = 0x11

	absMisc = 0x40 // first driver-specific axis

	// Button codes.
	btnMisc     = 0x100
	btnJoystick = 0x120
	btnGamepad  = 0x130
	btnSouth    = 0x130
	btnEast     = 0x131
	btnC        = 0x132
	btnNorth    = 0x133
	btnWest     = 0x134
	btnZ        = 0x135
	btnTL       = 0x136
	btnTR       = 0x137
	btnTL2      = 0x138
	btnTR2      = 0x139
	btnSelect   = 0x13a
	btnStart    = 0x13b
	btnMode     = 0x13c
	btnThumbL   = 0x13d
	btnThumbR   = 0x13e
)

// axisNames maps ABS codes to the short names used in control IDs.
// The names are chosen so a mapping reads like the physical control:
// axis-lx = left stick X, axis-rt = right trigger, ...
var axisNames = map[uint16]string{
	absX:        "lx",
	absY:        "ly",
	absZ:        "lt",
	absRX:       "rx",
	absRY:       "ry",
	absRZ:       "rt",
	absThrottle: "throttle",
	absRudder:   "rudder",
	absWheel:    "wheel",
	absGas:      "gas",
	absBrake:    "brake",
}

// axisLabels are the human labels shown in the UI (same keys as axisNames).
var axisLabels = map[uint16]string{
	absX:        "Left Stick X",
	absY:        "Left Stick Y",
	absRX:       "Right Stick X",
	absRY:       "Right Stick Y",
	absZ:        "Trigger L",
	absRZ:       "Trigger R",
	absThrottle: "Throttle",
	absRudder:   "Rudder",
	absWheel:    "Wheel",
	absGas:      "Trigger L (gas)",
	absBrake:    "Trigger R (brake)",
}

// buttonNames maps KEY/BTN codes to short control names. The kernel uses
// POSITIONAL names (south/east/north/west), so `y` is the top button and `x`
// the left one - matching the Xbox layout (A/B/X/Y) most pads are labelled
// with. Nintendo-style labels are the same physical buttons.
var buttonNames = map[uint16]string{
	btnSouth:  "a",
	btnEast:   "b",
	btnC:      "c",
	btnNorth:  "y", // position "top"
	btnWest:   "x", // position "left"
	btnZ:      "z",
	btnTL:     "lb",
	btnTR:     "rb",
	btnTL2:    "lt",
	btnTR2:    "rt",
	btnSelect: "back",
	btnStart:  "start",
	btnMode:   "guide",
	btnThumbL: "l3",
	btnThumbR: "r3",
}

// buttonLabels are the human labels shown in the UI.
var buttonLabels = map[uint16]string{
	btnSouth:  "A",
	btnEast:   "B",
	btnC:      "C",
	btnNorth:  "Y (top)",
	btnWest:   "X (left)",
	btnZ:      "Z",
	btnTL:     "LB (L1)",
	btnTR:     "RB (R1)",
	btnTL2:    "LT (L2)",
	btnTR2:    "RT (R2)",
	btnSelect: "Back / Select",
	btnStart:  "Start",
	btnMode:   "Guide / Home",
	btnThumbL: "L3 (left stick click)",
	btnThumbR: "R3 (right stick click)",
}

// isJoystickButton reports whether a KEY code belongs to a game controller
// (as opposed to the keyboard/mouse side of a combo HID device).
func isJoystickButton(code uint16) bool {
	return code >= btnJoystick && code <= btnThumbR
}

// Synthetic key codes for d-pad direction edges. They live outside the real
// evdev KEY range so buttonControlID yields btn-up/btn-down/btn-left/btn-right.
const (
	hatUp    = 0x2f0
	hatDown  = 0x2f1
	hatLeft  = 0x2f2
	hatRight = 0x2f3
)

func init() {
	// Human labels for the synthetic d-pad controls.
	buttonNames[hatUp] = "up"
	buttonNames[hatDown] = "down"
	buttonNames[hatLeft] = "left"
	buttonNames[hatRight] = "right"
	buttonLabels[hatUp] = "D-Pad Up"
	buttonLabels[hatDown] = "D-Pad Down"
	buttonLabels[hatLeft] = "D-Pad Left"
	buttonLabels[hatRight] = "D-Pad Right"
}

// hatCode maps a d-pad direction to its synthetic key code.
func hatCode(dir string) uint16 {
	switch dir {
	case "up":
		return hatUp
	case "down":
		return hatDown
	case "left":
		return hatLeft
	default:
		return hatRight
	}
}
