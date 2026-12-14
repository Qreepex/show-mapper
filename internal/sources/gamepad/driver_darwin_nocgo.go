//go:build darwin && !cgo

package gamepad

// NewHW fails permanently in CGO-less macOS builds: the IOKit backend needs
// CGO to talk to the HID manager. Release binaries are built with CGO on
// macOS (see docs/releasing.md), so this only affects local `CGO_ENABLED=0`
// builds - which keep working for the UI, the virtual surface and MIDI-stub
// development.
func NewHW() (HW, error) {
	return nil, PermanentNoCGO()
}
