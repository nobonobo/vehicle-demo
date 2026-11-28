//go:build js

package input

// stickTracker is empty on the web build: WebHID can only
// open a device from a user gesture (the browser's device
// picker), which a reconcile pass cannot provide, so the
// Leonardo joystick is not attached on the web. The
// gamepad and the keyboard work as usual there.
type stickTracker struct{}

func (p *Provider) registerStick() {}

func (p *Provider) reconcileStick() {}
