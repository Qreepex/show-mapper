//go:build !linux

package gamepad

// NewHW fails permanently in non-Linux builds: this connector reads Linux
// evdev devices. The stub keeps `go build`, `go test` and the web UI working
// everywhere (Windows/macOS support is a separate backend behind the same HW
// interface).
func NewHW() (HW, error) { return nil, ErrUnsupported }
