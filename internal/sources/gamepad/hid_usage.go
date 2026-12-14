package gamepad

// HID *usage* mappings, shared by the macOS backend (IOKit reports usages) and
// usable by any future HID backend (Windows Raw Input). Usage numbers come from
// the HID Usage Tables (Generic Desktop 0x01, Button 0x09, Simulation 0x02).

// HID Generic Desktop usages for axes.
const (
	usageX        = 0x30
	usageY        = 0x31
	usageZ        = 0x32
	usageRx       = 0x33
	usageRy       = 0x34
	usageRz       = 0x35
	usageHat      = 0x39
	usageThrottle = 0x36
	usageRudder   = 0x37
	usageWheel    = 0x38
)

// HID usage pages.
const (
	hidPageGenericDesktop = 0x01
	hidPageSimulation     = 0x02
	hidPageButton         = 0x09
)

// usageAxisCode maps a HID axis usage to the connector's ABS-style code, so the
// resulting control IDs are identical to the Linux/macOS/Windows ones
// (axis-lx, axis-rt, ...).
func axisCodeForUsage(usage uint32) uint16 {
	switch usage {
	case usageX:
		return absX
	case usageY:
		return absY
	case usageZ:
		return absZ
	case usageRx:
		return absRX
	case usageRy:
		return absRY
	case usageRz:
		return absRZ
	case usageThrottle:
		return absThrottle
	case usageRudder:
		return absRudder
	case usageWheel:
		return absWheel
	case 0x3a: // Brake
		return absBrake
	case usageHat:
		return absHat0X // decoded into d-pad buttons by the backend
	}
	// Unknown usage: keep it addressable rather than dropping it.
	return uint16(0x1000 + usage)
}

// usageButtonCode maps a HID button usage (1-based) to the connector's button
// code. Buttons 1..4 follow the Xbox physical layout (A bottom, B right,
// X left, Y top), then shoulders, then the standard "misc" cluster.
func buttonCodeForUsage(usage uint32) uint16 {
	switch usage {
	case 1:
		return btnSouth // A (bottom)
	case 2:
		return btnEast // B (right)
	case 3:
		return btnWest // X (left)
	case 4:
		return btnNorth // Y (top)
	case 5:
		return btnTL
	case 6:
		return btnTR
	case 7:
		return btnSelect
	case 8:
		return btnStart
	case 9:
		return btnThumbL
	case 10:
		return btnThumbR
	case 11:
		return btnMode
	case 12:
		return btnTL2
	case 13:
		return btnTR2
	}
	// 14+ are device-specific paddles/extra keys: keep them addressable.
	return uint16(0x300 + usage)
}

// decodeHID turns one raw HID (page, usage, value) into connector events.
//
// This is the platform-independent half of a HID backend and is unit-tested
// without any OS: it resolves the control id, decodes buttons into
// pressed/released, translates the hat switch into the four d-pad buttons and
// leaves analog axes as normalized-capable values (the caller's normalizer
// needs a range, which HID backends supply from the element descriptor).
func decodeHID(page, usage uint32, value int32) []RawEvent {
	switch page {
	case hidPageButton:
		kind := int32(0)
		if value != 0 {
			kind = 1
		}
		return []RawEvent{{Type: evTypeKey, Code: buttonCodeForUsage(usage), Value: kind}}

	case hidPageGenericDesktop:
		if usage == usageHat {
			return decodeHat(value)
		}
		code, min, max := axisCodeForUsage(usage), int32(-32768), int32(32767)
		switch usage {
		case usageZ, usageRz, usageThrottle, usageRudder, usageWheel, 0x3a /* brake */ :
			min, max = 0, 255 // one-sided controls (triggers, pedals)
		}
		return []RawEvent{{Type: evTypeAbs, Code: code, Value: value, Min: min, Max: max}}

	case hidPageSimulation:
		// Flight/racing hardware: gas and brake are one-sided 0..255 axes.
		min, max := int32(-32768), int32(32767)
		if usage == 0xc4 /* accelerator */ || usage == 0xc5 /* brake */ {
			min, max = 0, 255
		}
		return []RawEvent{{Type: evTypeAbs, Code: axisCodeForUsage(usage), Value: value, Min: min, Max: max}}
	}
	return nil
}

// decodeHat maps an 8-way hat switch value (0..7, 0 = up, clockwise, 8+ = rest)
// onto the four d-pad buttons. Every direction emits all four buttons so the
// released ones are explicit (state-based HID sources need that).
func decodeHat(value int32) []RawEvent {
	const (
		up = 1 << iota
		right
		down
		left
	)
	mask := 0
	switch value {
	case 0:
		mask = up
	case 1:
		mask = up | right
	case 2:
		mask = right
	case 3:
		mask = right | down
	case 4:
		mask = down
	case 5:
		mask = down | left
	case 6:
		mask = left
	case 7:
		mask = left | up
	}
	emit := func(dir int, code uint16) RawEvent {
		v := int32(0)
		if mask&dir != 0 {
			v = 1
		}
		return RawEvent{Type: evTypeKey, Code: code, Value: v}
	}
	return []RawEvent{
		emit(up, hatUp),
		emit(down, hatDown),
		emit(left, hatLeft),
		emit(right, hatRight),
	}
}
