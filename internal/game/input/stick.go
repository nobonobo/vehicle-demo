package input

import (
	"sync"

	"github.com/nobonobo/inputkit/hid"
	"github.com/nobonobo/inputkit/utils"
)

// stickDevice adapts the Arduino Leonardo joystick
// (VID 0x2341, PID 0x8036) — a pedal and H-pattern shifter
// unit — to the devices.Device interface. It has no force
// output.
//
// The reports are decoded by hand, not with the generic
// HID decoder: the descriptor the firmware presents does
// not match the reports it sends. The descriptor declares
// a 4-bit hat, four 16-bit axes and the buttons at the end
// (bit offsets 0/4/20/36/52/68), but a captured report
// stream (2026-11-28) shows the actual layout is
// byte-aligned:
//
//	byte 0:    the eight buttons, one bit each
//	byte 1:    the hat in the low nibble (8 = neutral)
//	bytes 2-9: four little-endian 16-bit pedal axes,
//	           unipolar 0..65535, in the descriptor's
//	           field order Rz, Ry, Rx, Z
//
// Measured pedal assignment (single-control captures,
// 2026-11-28): Rz is the side brake lever, Ry the
// throttle, Rx the brake and Z the clutch. Axes()
// returns them in report order, so axis 0 = side brake,
// 1 = throttle, 2 = brake, 3 = clutch. Buttons 0..6
// select gears 1..7 and button 7 is reverse.
//
// The axes are the raw travel, 0..1: the pots do not sit
// at exactly zero at rest (measured rests: clutch 4%,
// throttle 0%, brake 5.5%, side brake 12%), and that
// offset is cancelled by the per-binding deadzones in
// params/mapping.json, not here — device adjustments
// belong in the mapping, where they can be tuned without
// a rebuild.
type stickDevice struct {
	dev *hid.Device

	mu      sync.Mutex
	axes    [4]float32
	buttons [8]bool
	hat     uint8
}

func newStickDevice(device *hid.Device) *stickDevice {
	d := &stickDevice{dev: device, hat: hid.HatNeutral}
	device.OnInputReport(func(reportID uint8, data []byte) {
		d.decode(data)
	})
	// Hot-plug policy (see the devices package): an
	// unplugged device reads as zero, not as its last
	// position.
	device.OnDisconnect(func() {
		_ = d.Reset()
	})
	if !device.Opened() {
		_ = device.Open()
	}
	return d
}

// decode parses one input report in the layout described
// above.
func (d *stickDevice) decode(data []byte) {
	if len(data) < 10 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.buttons {
		d.buttons[i] = data[0]&(1<<i) != 0
	}
	d.hat = data[1] & 0x0F
	for i := range d.axes {
		raw := uint16(data[2+2*i]) | uint16(data[3+2*i])<<8
		d.axes[i] = float32(raw) / 65535
	}
}

// Reset clears the decoded state.
func (d *stickDevice) Reset() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.axes = [4]float32{}
	d.buttons = [8]bool{}
	d.hat = hid.HatNeutral
	return nil
}

// Axes returns the four pedal axes in report order
// (Rz = side brake lever, Ry = throttle, Rx = brake,
// Z = clutch) as raw travel, 0..1. While the device is
// disconnected the axes read as zero.
func (d *stickDevice) Axes() []float32 {
	out := make([]float32, 4)
	if d.dev.Connected() {
		d.mu.Lock()
		copy(out, d.axes[:])
		d.mu.Unlock()
	}
	return out
}

// Buttons returns the eight buttons, with the hat's four
// directions appended after them (the devices contract).
// The gear buttons are indices 0..7.
func (d *stickDevice) Buttons() []bool {
	out := make([]bool, 0, 12)
	connected := d.dev.Connected()
	d.mu.Lock()
	buttons, hat := d.buttons, d.hat
	d.mu.Unlock()
	for _, b := range buttons {
		out = append(out, b && connected)
	}
	up, down, left, right := utils.HatDirections(hat)
	if !connected {
		up, down, left, right = false, false, false, false
	}
	return append(out, up, down, left, right)
}

// ButtonValues returns the buttons as analog values,
// aligned with Buttons.
func (d *stickDevice) ButtonValues() []float32 {
	buttons := d.Buttons()
	out := make([]float32, len(buttons))
	for i, b := range buttons {
		if b {
			out[i] = 1
		}
	}
	return out
}

// SetRumble does nothing: the device has no force output.
func (d *stickDevice) SetRumble(axis0, axis1 float32) error { return nil }

func (d *stickDevice) Active() bool { return d.dev.Active() }
