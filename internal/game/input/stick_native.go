//go:build !js

package input

import (
	"log/slog"

	"github.com/nobonobo/inputkit/hid"
)

// stickTracker holds the Leonardo joystick's HID device
// while it is attached (native builds only, like the
// wheel: WebHID needs a user gesture to open a device).
type stickTracker struct {
	dev *hid.Device
}

// registerStick registers the Leonardo joystick with the
// HID layer so the reconcile pass can find it.
func (p *Provider) registerStick() {
	_, _ = hid.RequestDevice([]hid.Filter{
		{VendorID: 0x2341, ProductID: 0x8036},
	})
}

// reconcileStick attaches the joystick when it appears
// and detaches it when it goes away.
func (p *Provider) reconcileStick() {
	if p.stick.dev != nil && !p.stick.dev.Connected() {
		p.detachDevice(p.stickName)
		p.stick.dev.Close()
		p.stick.dev = nil
		slog.Info("input: stick detached")
	}
	if p.stick.dev != nil {
		return
	}
	devs, err := hid.Devices()
	if err != nil {
		return
	}
	for _, d := range devs {
		if d.VendorID() != 0x2341 || d.ProductID() != 0x8036 {
			continue
		}
		name, err := p.attachDevice(newStickDevice(d))
		if err != nil {
			slog.Warn("input: stick attach failed", "error", err)
			return
		}
		p.stick.dev = d
		slog.Info("input: stick attached", "name", name)
		if name != p.stickName {
			// The adapter type was renamed: rewrite the
			// wirings' sources and rebuild the mappings
			// against the real name.
			p.renameSource(p.stickName, name)
			p.ui.renameSource(p.stickName, name)
			p.stickName = name
			p.applyMapping()
			p.ui.applyMapping()
		}
		return
	}
}
