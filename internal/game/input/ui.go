package input

import (
	"log/slog"
	"strings"

	"github.com/nobonobo/inputkit"
	"github.com/nobonobo/inputkit/keyboard"
)

// The application operations: the menu controls are their
// own inputkit definition, separate from the driving
// values. Screens never read devices — or the UI
// framework's keyboard events — for menus: they poll the
// operations (menu, confirm, up, down) and this layer
// resolves them from params/uimapping.json, the same way
// the driving bindings resolve from mapping.json. The
// keyboard, the gamepad, the wheel and the stick are all
// attached to this engine alongside the driving one, so
// any of them can drive the menus by being bound here.
const uiMappingFileName = "uimapping.json"

const uiMappingComment = "Application-operation bindings (the menu controls): which device field (source) drives which operation. " +
	"Sources are \"<device>:<kind>/<index>\" — keyboard:key/<HID usage>, and axis/button/value on the devices. " +
	"Read once at startup; restart the game to apply edits."

// Value names in the application-operation definition.
// Left, right and cancel are defined (and provisionally
// bound) even though no screen consumes them yet, so a
// screen that grows horizontal selection or a back action
// can use them without touching this layer.
const (
	uiValueMenu    = "menu"    // Bool: open / close the menu (Escape, Start)
	uiValueConfirm = "confirm" // Bool: confirm the selection (Enter, B)
	uiValueCancel  = "cancel"  // Bool: back / cancel (Backspace, A)
	uiValueUp      = "up"      // Bool: move the selection up
	uiValueDown    = "down"    // Bool: move the selection down
	uiValueLeft    = "left"    // Bool: move the selection left
	uiValueRight   = "right"   // Bool: move the selection right
	uiValueCursorY = "cursorY" // Float: stick Y for menu navigation
)

// uiControls owns the application-operation engine, its
// wiring and the edges of its latest update.
type uiControls struct {
	engine *inputkit.Engine

	// kb is the UI engine's keyboard tracker, kept so the
	// provider can feed it through the raw-input port on
	// Windows (see Provider.serviceRawInput).
	kb *keyboard.Tracker

	// provider supplies the attach names for the default
	// wiring (and its rebuilds after a rename).
	provider *Provider

	wiring         []inputkit.Binding
	wiringFromFile bool

	prevMenu, prevConfirm, prevCancel     bool
	prevUp, prevDown, prevLeft, prevRight bool
	menuPressed, confirmPressed           bool
	cancelPressed                         bool
	upPressed, downPressed                bool
	leftPressed, rightPressed             bool

	// Stick navigation: a held stick reports one move
	// when it first crosses the threshold and must return
	// near the centre before it can move again (the rule
	// the old event-based menu navigation used).
	stickUp, stickDown bool
}

// newUIControls creates the application-operation engine
// and attaches the keyboard. The other devices are
// attached by the provider's reconcile passes, to both
// engines at once.
func newUIControls(p *Provider) *uiControls {
	u := &uiControls{provider: p}
	u.engine = inputkit.New(inputkit.Definition{Values: []inputkit.ValueDef{
		{Name: uiValueMenu, Type: inputkit.Bool},
		{Name: uiValueConfirm, Type: inputkit.Bool},
		{Name: uiValueCancel, Type: inputkit.Bool},
		{Name: uiValueUp, Type: inputkit.Bool},
		{Name: uiValueDown, Type: inputkit.Bool},
		{Name: uiValueLeft, Type: inputkit.Bool},
		{Name: uiValueRight, Type: inputkit.Bool},
		{Name: uiValueCursorY, Type: inputkit.Float},
	}})
	u.kb = attachEngineKeyboard(u.engine)
	u.wiring, u.wiringFromFile = loadWiringFile(uiMappingFileName, uiMappingComment, u.defaultWiring())
	u.applyMapping()
	return u
}

// defaultWiring returns the built-in bindings for the
// application operations, using the provider's current
// attach names.
func (u *uiControls) defaultWiring() []inputkit.Binding {
	kb := "keyboard"
	pad := u.provider.padName
	stick := u.provider.stickName
	return []inputkit.Binding{
		{Value: uiValueMenu, Source: kb + ":key/41"},       // Escape
		{Value: uiValueMenu, Source: pad + ":button/9"},    // Start
		{Value: uiValueConfirm, Source: kb + ":key/40"},    // Enter
		{Value: uiValueConfirm, Source: pad + ":button/1"}, // B
		{Value: uiValueCancel, Source: kb + ":key/42"},     // Backspace
		{Value: uiValueCancel, Source: pad + ":button/0"},  // A
		{Value: uiValueUp, Source: kb + ":key/82"},         // Up
		{Value: uiValueUp, Source: pad + ":button/12"},     // D-pad up
		{Value: uiValueDown, Source: kb + ":key/81"},       // Down
		{Value: uiValueDown, Source: pad + ":button/13"},   // D-pad down
		{Value: uiValueLeft, Source: kb + ":key/80"},       // Left
		{Value: uiValueLeft, Source: pad + ":button/14"},   // D-pad left
		{Value: uiValueRight, Source: kb + ":key/79"},      // Right
		{Value: uiValueRight, Source: pad + ":button/15"},  // D-pad right
		{Value: uiValueCursorY, Source: pad + ":axis/1"},   // left stick Y

		// The Leonardo stick's hat moves the selection
		// too: the adapter appends the hat's directions
		// to its buttons as 8 (up), 9 (down), 10 (left)
		// and 11 (right).
		{Value: uiValueUp, Source: stick + ":button/8"},     // hat up
		{Value: uiValueDown, Source: stick + ":button/9"},   // hat down
		{Value: uiValueLeft, Source: stick + ":button/10"},  // hat left
		{Value: uiValueRight, Source: stick + ":button/11"}, // hat right
	}
}

// applyMapping hands the wiring to the UI engine. When a
// wiring that came from uimapping.json is rejected, the
// built-in defaults take over (the file is left alone so
// it can be fixed).
func (u *uiControls) applyMapping() {
	if err := u.engine.SetMapping(inputkit.Mapping{Bindings: u.wiring}); err != nil {
		slog.Warn("input: UI mapping rejected", "error", err)
		if u.wiringFromFile {
			slog.Warn("input: falling back to the default UI mapping")
			u.wiring = u.defaultWiring()
			u.wiringFromFile = false
			if err := u.engine.SetMapping(inputkit.Mapping{Bindings: u.wiring}); err != nil {
				slog.Warn("input: default UI mapping rejected", "error", err)
			}
		}
	}
}

// renameSource rewrites the UI wiring's sources from an
// old attach name to the actual one (an adapter rename),
// mirroring the provider's rename for the driving wiring.
func (u *uiControls) renameSource(oldName, newName string) {
	for i := range u.wiring {
		if strings.HasPrefix(u.wiring[i].Source, oldName+":") {
			u.wiring[i].Source = newName + u.wiring[i].Source[len(oldName):]
		}
	}
}

// update advances the UI engine by one step and latches
// the operation edges for this step.
func (u *uiControls) update() {
	u.engine.Update()
	v := u.engine.Values()
	u.menuPressed, u.prevMenu = edge(v.Bool(uiValueMenu), u.prevMenu)
	u.confirmPressed, u.prevConfirm = edge(v.Bool(uiValueConfirm), u.prevConfirm)
	u.cancelPressed, u.prevCancel = edge(v.Bool(uiValueCancel), u.prevCancel)
	u.upPressed, u.prevUp = edge(v.Bool(uiValueUp), u.prevUp)
	u.downPressed, u.prevDown = edge(v.Bool(uiValueDown), u.prevDown)
	u.leftPressed, u.prevLeft = edge(v.Bool(uiValueLeft), u.prevLeft)
	u.rightPressed, u.prevRight = edge(v.Bool(uiValueRight), u.prevRight)

	// The left stick navigates too: one move per
	// deflection past the threshold, re-armed near
	// centre.
	y := v.Float(uiValueCursorY)
	stickDown := y > 0.6
	stickUp := y < -0.6
	if stickDown && !u.stickDown {
		u.downPressed = true
	}
	if stickUp && !u.stickUp {
		u.upPressed = true
	}
	u.stickDown = stickDown
	u.stickUp = stickUp
}

// MenuPressed reports the menu operation's rising edge in
// the latest update (Escape or Start).
func (u *uiControls) MenuPressed() bool { return u.menuPressed }

// ConfirmPressed reports the confirm operation's rising
// edge in the latest update (Enter or B).
func (u *uiControls) ConfirmPressed() bool { return u.confirmPressed }

// UpPressed reports a move-up operation in the latest
// update (Up key, D-pad up, or the stick pushed up).
func (u *uiControls) UpPressed() bool { return u.upPressed }

// DownPressed reports a move-down operation in the latest
// update (Down key, D-pad down, or the stick pushed down).
func (u *uiControls) DownPressed() bool { return u.downPressed }

// CancelPressed reports the cancel operation's rising edge
// in the latest update (Backspace or A). No screen
// consumes it yet.
func (u *uiControls) CancelPressed() bool { return u.cancelPressed }

// LeftPressed reports a move-left operation in the latest
// update (Left key or D-pad left). No screen consumes it
// yet.
func (u *uiControls) LeftPressed() bool { return u.leftPressed }

// RightPressed reports a move-right operation in the
// latest update (Right key or D-pad right). No screen
// consumes it yet.
func (u *uiControls) RightPressed() bool { return u.rightPressed }
