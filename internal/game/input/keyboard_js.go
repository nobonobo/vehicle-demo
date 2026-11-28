//go:build js

package input

import (
	"log/slog"

	"github.com/nobonobo/inputkit"
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

// attachEngineKeyboard starts the platform keyboard
// source (DOM events on the web) through the engine and
// returns its tracker.
func attachEngineKeyboard(e *inputkit.Engine) *keyboard.Tracker {
	t, err := e.AttachKeyboard()
	if err != nil {
		slog.Warn("input: keyboard unavailable", "error", err)
		return nil
	}
	return t
}

// attachEngineMouse starts the platform mouse source
// (DOM events on the web) through the engine and returns
// its tracker. No value is bound to the mouse; the
// tracker exists so the provider can tell whether the
// mouse is in use (see otherSourcesSignificant).
func attachEngineMouse(e *inputkit.Engine) *mouse.Tracker {
	t, err := e.AttachMouse()
	if err != nil {
		slog.Warn("input: mouse unavailable", "error", err)
		return nil
	}
	return t
}

// rawInputState is empty on the web: input arrives as DOM
// events, there is no port to install.
type rawInputState struct{}

// serviceRawInput is a no-op on the web.
func (p *Provider) serviceRawInput() {}
