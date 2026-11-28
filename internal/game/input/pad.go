package input

import "github.com/nobonobo/inputkit/gamepad"

// padDevice adapts a gamepad.Pad to the devices.Device
// interface so the engine can attach it. The library ships
// no adapter: the Pad's lifecycle (Open / Close) stays
// with the provider, and Reset here just stops the rumble.
type padDevice struct{ pad *gamepad.Pad }

func (d *padDevice) Reset() error { return d.pad.SetRumble(0, 0) }

func (d *padDevice) Axes() []float32 { return d.pad.Axes() }

func (d *padDevice) Buttons() []bool { return d.pad.Buttons() }

func (d *padDevice) ButtonValues() []float32 {
	return d.pad.ButtonValues()
}

func (d *padDevice) SetRumble(axis0, axis1 float32) error {
	return d.pad.SetRumble(axis0, axis1)
}

func (d *padDevice) Active() bool { return d.pad.Active() }
