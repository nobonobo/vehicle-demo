package car

// Gamepad layout bindings: parsing the "index:source:modifier"
// strings from input.json and resolving them against a connected
// gamepad. The index is the gamepad number 0..3 (the primary pad
// is 0, "*" matches any); the engine exposes this index in
// GamepadEvent.Index and in the Gamepads() array, while it does
// not expose a device name through the Gamepad interface, so the
// index is the reliable way to tell pads apart. The
// standard-layout numbering is shared with the web Gamepad API:
// axis 0/1 = left stick, 2/3 = right stick, 4/5 = triggers;
// button 0..3 = A/B/X/Y, 4/5 = LB/RB, 6/7 = LT/RT, 8/9 =
// Back/Start, 10/11 = stick presses, 12..15 = D-pad.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/mokiat/lacking/app"
	"github.com/mokiat/lacking/ui"
)

// gamepadBinding is one parsed "index:source:modifier" string.
// bound is false for an empty (unbound) string; index is -1 for
// "*" (any gamepad), otherwise the gamepad number 0..3.
type gamepadBinding struct {
	bound    bool
	index    int
	isAxis   bool
	source   int
	modifier string // "-" or "+" for an axis, "+" or "bool" for a button
}

// parseGamepadBinding parses an "index:source:modifier" string.
// An empty string parses to an unbound binding (no error).
func parseGamepadBinding(s string) (gamepadBinding, error) {
	if strings.TrimSpace(s) == "" {
		return gamepadBinding{}, nil
	}
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return gamepadBinding{}, fmt.Errorf("gamepad binding %q must be \"index:source:modifier\"", s)
	}
	b := gamepadBinding{bound: true, modifier: parts[2]}
	if parts[0] == "*" {
		b.index = -1
	} else {
		index, err := strconv.Atoi(parts[0])
		if err != nil || index < 0 || index > 3 {
			return gamepadBinding{}, fmt.Errorf("gamepad binding %q index must be 0..3 or \"*\"", s)
		}
		b.index = index
	}
	source := parts[1]
	switch {
	case strings.HasPrefix(source, "axis"):
		b.isAxis = true
	case strings.HasPrefix(source, "button"):
		b.isAxis = false
	default:
		return gamepadBinding{}, fmt.Errorf("gamepad binding %q source must be axisN or buttonN", s)
	}
	// The source number follows the "axis" (4 chars) or "button"
	// (6 chars) prefix. Using source[4:] for both made every
	// button binding fail to parse ("button7"[4:] is "on7"), so
	// all button actions were silently unbound while axis
	// steering still worked.
	var number string
	if b.isAxis {
		number = source[len("axis"):]
	} else {
		number = source[len("button"):]
	}
	index, err := strconv.Atoi(number)
	if err != nil {
		return gamepadBinding{}, fmt.Errorf("gamepad binding %q has a bad source index: %v", s, err)
	}
	b.source = index
	if b.isAxis {
		if index < 0 || index > 5 {
			return gamepadBinding{}, fmt.Errorf("gamepad binding %q axis index must be 0..5, got %d", s, index)
		}
		if b.modifier != "-" && b.modifier != "+" {
			return gamepadBinding{}, fmt.Errorf("gamepad binding %q axis modifier must be \"-\" or \"+\"", s)
		}
	} else {
		if index < 0 || index > 15 {
			return gamepadBinding{}, fmt.Errorf("gamepad binding %q button index must be 0..15, got %d", s, index)
		}
		if b.modifier != "+" && b.modifier != "bool" {
			return gamepadBinding{}, fmt.Errorf("gamepad binding %q button modifier must be \"+\" or \"bool\"", s)
		}
	}
	return b, nil
}

// validateGamepadBinding reports whether a binding string is
// well-formed (an empty string is a valid unbound binding).
func validateGamepadBinding(s string) error {
	_, err := parseGamepadBinding(s)
	return err
}

// parseGamepadBindingOrEmpty parses a binding string, returning an
// unbound binding when the string is empty or invalid. Layouts are
// validated on load, so this is a safety net for unvalidated input.
func parseGamepadBindingOrEmpty(s string) gamepadBinding {
	b, err := parseGamepadBinding(s)
	if err != nil {
		return gamepadBinding{}
	}
	return b
}

// gamepadAxisRaw returns one standard-layout axis in -1..1:
// 0/1 left stick, 2/3 right stick, 4/5 triggers (converted from
// the 0..1 trigger value).
func gamepadAxisRaw(gp app.Gamepad, index int) float64 {
	switch index {
	case 0:
		return gp.LeftStickX()
	case 1:
		return gp.LeftStickY()
	case 2:
		return gp.RightStickX()
	case 3:
		return gp.RightStickY()
	case 4:
		return gp.LeftTrigger()*2.0 - 1.0
	case 5:
		return gp.RightTrigger()*2.0 - 1.0
	}
	return 0
}

// gamepadButtonRaw returns one standard-layout button as an analog
// value (0..1) and whether it counts as pressed. Triggers report
// their analog travel; digital buttons report 1.0 / 0.0.
func gamepadButtonRaw(gp app.Gamepad, index int) (analog float64, pressed bool) {
	switch index {
	case 0:
		pressed = gp.ActionDownButton()
	case 1:
		pressed = gp.ActionRightButton()
	case 2:
		pressed = gp.ActionLeftButton()
	case 3:
		pressed = gp.ActionUpButton()
	case 4:
		pressed = gp.LeftBumper()
	case 5:
		pressed = gp.RightBumper()
	case 6:
		analog = gp.LeftTrigger()
		return analog, analog > 0.5
	case 7:
		analog = gp.RightTrigger()
		return analog, analog > 0.5
	case 8:
		pressed = gp.BackButton()
	case 9:
		pressed = gp.ForwardButton()
	case 10:
		pressed = gp.LeftStickButton()
	case 11:
		pressed = gp.RightStickButton()
	case 12:
		pressed = gp.DpadUpButton()
	case 13:
		pressed = gp.DpadDownButton()
	case 14:
		pressed = gp.DpadLeftButton()
	case 15:
		pressed = gp.DpadRightButton()
	}
	if pressed {
		return 1.0, true
	}
	return 0.0, false
}

// applyStickDeadzone drops stick deflection inside the deadzone
// and rescales the rest so the deadzone edge maps to 0.
func applyStickDeadzone(v, deadzone float64) float64 {
	if v > deadzone {
		return (v - deadzone) / (1.0 - deadzone)
	}
	if v < -deadzone {
		return (v + deadzone) / (1.0 - deadzone)
	}
	return 0
}

// matches reports whether the binding applies to the gamepad
// with this index (-1 in the binding means any gamepad).
func (b gamepadBinding) matches(index int) bool {
	return b.bound && (b.index < 0 || b.index == index)
}

// value resolves the binding to a 0..1 amount for the gamepad
// with this index: how far the bound axis half is deflected, or
// how far the bound button is pressed. A binding for another
// gamepad resolves to 0.
func (b gamepadBinding) value(gp app.Gamepad, index int, deadzone float64) float64 {
	if !b.matches(index) {
		return 0
	}
	if b.isAxis {
		raw := gamepadAxisRaw(gp, b.source)
		if b.source == 4 || b.source == 5 {
			// Trigger as an axis: raw is -1 (released) .. +1
			// (pressed); "+" is the pressed amount.
			t := (raw + 1.0) / 2.0
			if b.modifier == "+" {
				return t
			}
			return 1.0 - t
		}
		v := applyStickDeadzone(raw, deadzone)
		if b.modifier == "-" {
			if v < 0 {
				return -v
			}
			return 0
		}
		if v > 0 {
			return v
		}
		return 0
	}
	analog, pressed := gamepadButtonRaw(gp, b.source)
	if b.modifier == "+" {
		return analog
	}
	if pressed {
		return 1.0
	}
	return 0
}

// pressed reports whether the binding counts as pressed for the
// gamepad with this index (for "bool" buttons, and for axes
// deflected past half travel). A binding for another gamepad is
// never pressed.
func (b gamepadBinding) pressed(gp app.Gamepad, index int) bool {
	if !b.matches(index) {
		return false
	}
	if b.isAxis {
		return b.value(gp, index, 0) > 0.5
	}
	_, pressed := gamepadButtonRaw(gp, b.source)
	return pressed
}

// uiButton maps a button binding to the ui.GamepadButton the
// play screen receives in ButtonDown events, so the screen can
// match a binding without hardcoding a button. Axis bindings
// and unbound bindings map to GamepadButtonNone.
func (b gamepadBinding) uiButton() ui.GamepadButton {
	if !b.bound || b.isAxis {
		return ui.GamepadButtonNone
	}
	switch b.source {
	case 0:
		return ui.GamepadButtonActionDown
	case 1:
		return ui.GamepadButtonActionRight
	case 2:
		return ui.GamepadButtonActionLeft
	case 3:
		return ui.GamepadButtonActionUp
	case 4:
		return ui.GamepadButtonLeftBumper
	case 5:
		return ui.GamepadButtonRightBumper
	case 6:
		return ui.GamepadButtonLeftTrigger
	case 7:
		return ui.GamepadButtonRightTrigger
	case 8:
		return ui.GamepadButtonBack
	case 9:
		return ui.GamepadButtonForward
	case 10:
		return ui.GamepadButtonLeftStick
	case 11:
		return ui.GamepadButtonRightStick
	case 12:
		return ui.GamepadButtonDpadUp
	case 13:
		return ui.GamepadButtonDpadDown
	case 14:
		return ui.GamepadButtonDpadLeft
	case 15:
		return ui.GamepadButtonDpadRight
	}
	return ui.GamepadButtonNone
}

// gamepadLayout is a GamepadLayout with every binding parsed and
// ready to resolve against a connected gamepad.
type gamepadLayout struct {
	left, right, throttle, brake, shiftUp, shiftDown, camera, recover, menu, action gamepadBinding
}

// resolve parses every binding of the layout; an empty or
// invalid string becomes an unbound action.
func (l GamepadLayout) resolve() gamepadLayout {
	return gamepadLayout{
		left:      parseGamepadBindingOrEmpty(l.Left),
		right:     parseGamepadBindingOrEmpty(l.Right),
		throttle:  parseGamepadBindingOrEmpty(l.Throttle),
		brake:     parseGamepadBindingOrEmpty(l.Brake),
		shiftUp:   parseGamepadBindingOrEmpty(l.ShiftUp),
		shiftDown: parseGamepadBindingOrEmpty(l.ShiftDown),
		camera:    parseGamepadBindingOrEmpty(l.Camera),
		recover:   parseGamepadBindingOrEmpty(l.Recover),
		menu:      parseGamepadBindingOrEmpty(l.Menu),
		action:    parseGamepadBindingOrEmpty(l.Action),
	}
}

// GamepadActionButton resolves the layout's "action" binding (the
// menu confirm button) to the gamepad index it applies to (-1 =
// any gamepad) and the ui button it maps to, so screens without a
// car system (Home, Licenses) can still honour the binding from
// input.json. An unbound or axis binding returns
// ui.GamepadButtonNone.
func GamepadActionButton(layout GamepadLayout) (int, ui.GamepadButton) {
	b := parseGamepadBindingOrEmpty(layout.Action)
	return b.index, b.uiButton()
}
