package view

// menuNavigator tracks the selection of a simple vertical menu so
// it can be driven without a mouse: a move shifts the selection
// (wrapping around at both ends) and a confirm activates the
// selected item, exactly like clicking it. Moves and confirms
// arrive as the application operations the screens poll from the
// inputkit provider (see internal/game/input/ui.go), whatever
// device they are bound to.
//
// Each menu screen owns one navigator, applies the moves the
// polling reports through ApplyMove, re-renders with the new
// selection (the Button widget renders the selected item
// highlighted) and calls its activate function on a confirm.
type menuNavigator struct {
	count    int
	selected int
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
}

// move shifts the selection by delta, wrapping around.
func (n *menuNavigator) move(delta int) {
	n.selected = ((n.selected+delta)%n.count + n.count) % n.count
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
