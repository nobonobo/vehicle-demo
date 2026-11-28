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
		name, err := p.attachDevice(diysteering.New(d))
		if err != nil {
			slog.Warn("input: steering wheel attach failed", "error", err)
			return
		}
		p.wheel.dev = d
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
