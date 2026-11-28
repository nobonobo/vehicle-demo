//go:build js

package input

// wheelTracker is empty on the web build: WebHID can only
// open a device from a user gesture (the browser's device
// picker), which a reconcile pass cannot provide, so the
// DIY steering wheel is not attached on the web. The
// gamepad and the keyboard work as usual there.
type wheelTracker struct{}

func (p *Provider) registerWheel() {}

func (p *Provider) reconcileWheel() {}

// wheelAttached reports whether the DIY steering wheel
// is currently attached: never, on the web build.
func (p *Provider) wheelAttached() bool { return false }
