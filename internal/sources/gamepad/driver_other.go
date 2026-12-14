//go:build !linux && !windows && !darwin

package gamepad

// NewHW fails permanently on platforms without a backend. It keeps
// `go build`/`go test` working everywhere (BSDs, WASM, ...); Linux, Windows and
// macOS each have a real backend behind the same HW interface.
func NewHW() (HW, error) { return nil, ErrUnsupported }
