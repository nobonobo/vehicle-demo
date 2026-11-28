//go:build !js

package input

import (
	"log/slog"

	"github.com/nobonobo/inputkit/devices/diysteering"
	"github.com/nobonobo/inputkit/hid"
)

// wheelTracker holds the DIY steering wheel's HID device
// while it is attached (native builds only: WebHID needs
// a user gesture to open a device, so the web build does
// not attach the wheel at all).
type wheelTracker struct {
	dev *hid.Device
}

// wheelAttached reports whether the DIY steering wheel
// is currently attached.
func (p *Provider) wheelAttached() bool { return p.wheel.dev != nil }

// registerWheel registers the DIY steering wheel with the
// HID layer so the reconcile pass can find it.
func (p *Provider) registerWheel() {
	_, _ = hid.RequestDevice([]hid.Filter{
		{VendorID: 0x2e8a, ProductID: 0x000a},
	})
}

// reconcileWheel attaches the wheel when it appears and
// detaches it when it goes away.
func (p *Provider) reconcileWheel() {
	if p.wheel.dev != nil && !p.wheel.dev.Connected() {
		p.StopWheelForce()
		p.detachDevice(p.wheelName)
		p.wheel.dev.Close()
		p.wheel.dev = nil
		slog.Info("input: steering wheel detached")
	}
	if p.wheel.dev != nil {
		return
	}
	devs, err := hid.Devices()
	if err != nil {
		return
	}
	for _, d := range devs {
		if d.VendorID() != 0x2e8a || d.ProductID() != 0x000a {
			continue
		}
		wd := diysteering.New(d)
		// While the keyboard, the mouse or the gamepad
		// carries significant values, the wheel is not
		// the device in use: veto its Active so the
		// force feedback stays off (see
		// Provider.otherSourcesSignificant).
		wd.SetSuppressActive(p.otherSourcesSignificant)
		name, err := p.attachDevice(wd)
		if err != nil {
			slog.Warn("input: steering wheel attach failed", "error", err)
			return
		}
		p.wheel.dev = d
		// The firmware's effect pool survives the app:
		// blocks an earlier session created are never
		// freed, and once the pool (8 blocks) fills up,
		// every force fails. Reset the device so each
		// attach starts from an empty pool; the reset
		// also re-enables the actuators.
		if err := wd.Reset(); err != nil {
			slog.Warn("input: steering wheel reset failed", "error", err)
		}
		slog.Info("input: steering wheel attached", "name", name)
		if name != p.wheelName {
			// The device type was renamed: rewrite the
			// wirings' sources and rebuild the mappings
			// against the real name.
			p.renameSource(p.wheelName, name)
			p.ui.renameSource(p.wheelName, name)
			p.wheelName = name
			p.applyMapping()
			p.ui.applyMapping()
		}
		return
	}
}
