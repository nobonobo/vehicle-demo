//go:build !windows && !js

package input

import (
	"log/slog"

	"github.com/nobonobo/inputkit"
	"github.com/nobonobo/inputkit/keyboard"
)

// attachEngineKeyboard starts the platform keyboard
// source through the engine and returns its tracker. No
// desktop platform besides Windows is supported yet, so
// this reports the keyboard unavailable there.
func attachEngineKeyboard(e *inputkit.Engine) *keyboard.Tracker {
	t, err := e.AttachKeyboard()
	if err != nil {
		slog.Warn("input: keyboard unavailable", "error", err)
		return nil
	}
	return t
}

// rawInputState is empty off Windows: there is no port
// to install.
type rawInputState struct{}

// serviceRawInput is a no-op off Windows.
func (p *Provider) serviceRawInput() {}
