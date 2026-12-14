package gamepad

import "fmt"

// DescribeRaw renders one device event as a compact, ordered line: the control
// ID first (that is what goes into a binding), then the normalized value.
func DescribeRaw(ev RawEvent) string {
	switch ev.Type {
	case evTypeKey:
		id := buttonControlID(ev.Code)
		state := "released"
		if ev.Value != 0 {
			state = "pressed "
		}
		return fmt.Sprintf("%-14s %s", id, state)
	case evTypeAbs:
		id := axisControlID(ev.Code)
		if ev.Code == absHat0X || ev.Code == absHat0Y {
			return fmt.Sprintf("%-14s hat=%d  raw=%d", id, ev.Value, ev.Value)
		}
		norm := 0.0
		if ev.Max > ev.Min {
			norm = float64(ev.Value-ev.Min) / float64(ev.Max-ev.Min)
		}
		return fmt.Sprintf("%-14s %5.1f%%  raw=%6d (range %d..%d)", id, norm*100, ev.Value, ev.Min, ev.Max)
	}
	return fmt.Sprintf("type=%#x code=%#x value=%d", ev.Type, ev.Code, ev.Value)
}
