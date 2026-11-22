package view

import (
	"github.com/mokiat/lacking/ui"
)

// menuNavigator tracks the selection of a simple vertical menu so
// it can be driven without a mouse: the keyboard arrow keys and
// the gamepad D-pad or sticks move the selection (wrapping around
// at both ends), the keyboard Enter key and the gamepad "action"
// binding (input.json, layout.action) confirm the selected item,
// exactly like clicking it.
//
// Each menu screen owns one navigator, feeds it the events it
// receives, re-renders with the new selection (the Button widget
// renders the selected item highlighted) and calls its activate
// function when an action is reported.
type menuNavigator struct {
	count    int
	selected int

	// Stick edge detection: a held stick reports one move when it
	// first crosses the threshold and must return near the centre
	// before it can move again.
	stickUp   bool
	stickDown bool
}

func newMenuNavigator(count int) menuNavigator {
	return menuNavigator{count: count}
}

// Selected returns the index of the currently selected item.
func (n *menuNavigator) Selected() int {
	return n.selected
}

// Reset returns the selection to the first item.
func (n *menuNavigator) Reset() {
	n.selected = 0
	n.stickUp = false
	n.stickDown = false
}

// move shifts the selection by delta, wrapping around.
func (n *menuNavigator) move(delta int) {
	n.selected = ((n.selected+delta)%n.count + n.count) % n.count
}

// HandleKey interprets a keyboard event for the menu. It reports
// the selection move to apply (0 = none), whether the selected
// item was confirmed (action), and whether the event was consumed
// by the menu.
func (n *menuNavigator) HandleKey(event ui.KeyboardEvent) (delta int, action bool, handled bool) {
	if event.Action != ui.KeyboardActionDown && event.Action != ui.KeyboardActionRepeat {
		return 0, false, false
	}
	switch event.Code {
	case ui.KeyCodeArrowUp:
		return -1, false, true
	case ui.KeyCodeArrowDown:
		return 1, false, true
	case ui.KeyCodeEnter:
		return 0, true, true
	}
	return 0, false, false
}

// HandleButton interprets a gamepad button event for the menu:
// the D-pad moves the selection. The confirm button is not
// handled here, because which button it is comes from the
// input.json "action" binding that each screen resolves itself.
func (n *menuNavigator) HandleButton(event ui.GamepadEvent) (delta int, handled bool) {
	if event.Action != ui.GamepadActionButtonDown && event.Action != ui.GamepadActionButtonRepeat {
		return 0, false
	}
	switch event.Button {
	case ui.GamepadButtonDpadUp:
		return -1, true
	case ui.GamepadButtonDpadDown:
		return 1, true
	}
	return 0, false
}

// HandleStick interprets a gamepad stick event for the menu:
// pushing either stick up or down moves the selection once per
// deflection (edge-triggered, see the struct comment).
func (n *menuNavigator) HandleStick(event ui.GamepadEvent) (delta int, handled bool) {
	if event.Action != ui.GamepadActionStickMove {
		return 0, false
	}
	if event.Stick != ui.GamepadStickLeft && event.Stick != ui.GamepadStickRight {
		return 0, false
	}
	const threshold = 0.6
	down := event.Y > threshold
	up := event.Y < -threshold
	if down && !n.stickDown {
		n.stickDown = true
		return 1, true
	}
	if up && !n.stickUp {
		n.stickUp = true
		return -1, true
	}
	if !down {
		n.stickDown = false
	}
	if !up {
		n.stickUp = false
	}
	return 0, false
}

// ApplyMove applies a reported move and reports whether the
// selection actually changed (it always does for count > 1).
func (n *menuNavigator) ApplyMove(delta int) bool {
	if delta == 0 || n.count <= 0 {
		return false
	}
	n.move(delta)
	return true
}
