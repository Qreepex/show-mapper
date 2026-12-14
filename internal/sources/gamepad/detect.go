package gamepad

// Detection is shared by every platform backend: it turns a device name / path
// request into the concrete device to open, and produces the user-facing error
// messages when nothing matches. Keeping it here (not in the per-OS files)
// guarantees that auto-matching, ordering and hints behave identically on
// Linux/macOS/Windows - only the enumeration and event decoding differ.

import (
	"fmt"
	"strings"

	"github.com/Qreepex/show-mapper/internal/core"
)

// pickDevice resolves an OpenRequest against a device list. `path` wins when
// set; otherwise the first device whose name contains `name`
// (case-insensitive) is taken. An empty name accepts the first device.
func pickDevice(req OpenRequest, devices []DeviceInfo) (DeviceInfo, error) {
	if req.Path != "" {
		for _, d := range devices {
			if strings.EqualFold(d.Path, req.Path) {
				return d, nil
			}
		}
		// A path may be given for a device the enumeration skipped (unreadable
		// node on Linux). The backend can still try to open it directly.
		return DeviceInfo{Path: req.Path}, nil
	}
	needle := strings.ToLower(strings.TrimSpace(req.Name))
	if needle == "" {
		if len(devices) == 0 {
			return DeviceInfo{}, fmt.Errorf("no controller found - connect one and check `show-mapper gamepad list`")
		}
		return devices[0], nil
	}
	for _, d := range devices {
		if strings.Contains(strings.ToLower(d.Name), needle) {
			return d, nil
		}
	}
	return DeviceInfo{}, fmt.Errorf("no controller matching %q (found: %s)", req.Name, describeList(devices))
}

// describeList renders the visible controllers for an error message.
func describeList(devices []DeviceInfo) string {
	if len(devices) == 0 {
		return "none"
	}
	names := make([]string, 0, len(devices))
	for _, d := range devices {
		names = append(names, fmt.Sprintf("%q (%s)", d.Name, d.Path))
	}
	return strings.Join(names, ", ")
}

// controlIDs lists the ids of a control inventory (used by /api/... inspect
// payloads and the UI).
func controlIDs(list []core.Control) []string {
	out := make([]string, 0, len(list))
	for _, c := range list {
		out = append(out, c.ID)
	}
	return out
}

// countKinds splits a control inventory into button and axis counts.
func countKinds(controls []core.Control) (buttons, axes int) {
	for _, c := range controls {
		if strings.HasPrefix(c.ID, "axis-") {
			axes++
		} else {
			buttons++
		}
	}
	return buttons, axes
}
