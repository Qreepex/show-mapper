package gamepad

// InspectDevices enumerates the controllers the OS currently exposes. It is
// registered as the connector's inspector, powering `GET /api/sources/gamepad/
// inspect` and `show-mapper gamepad list`.
func InspectDevices() (any, error) {
	hw, err := NewHW()
	if err != nil {
		return nil, err
	}
	devices, err := hw.Devices()
	if err != nil {
		return nil, err
	}
	return DeviceList{Devices: devices}, nil
}

// DeviceList is the result of InspectDevices.
type DeviceList struct {
	Devices []DeviceInfo `json:"devices"`
}
