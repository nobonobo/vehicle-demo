// Package input is the game's input layer, built on the
// inputkit library. It replaces the engine's own keyboard
// and gamepad support: one inputkit Engine owns the value
// definition and the bindings; on Windows the keyboard is
// fed by Raw Input window messages through inputkit's
// rawinput port (installed on the game window by
// serviceRawInput), on the web by DOM events. A
// once-a-second reconcile pass attaches the gamepad,
// while the DIY steering wheel and the Leonardo pedal /
// shifter stick attach on device-change events, and all
// of them detach as they go away (their values then read
// zero, per inputkit's hot-plug rule).
//
// The screens drive the provider from their scenes' fixed
// updates: Update advances the engine once per step, the
// driving levels (Throttle, Brake, Steer, ...) are read by
// the car system, and the button edges (MenuPressed,
// ActionPressed, CameraPressed, NavUpPressed,
// NavDownPressed) are read by the screens in the same step.
//
// The bindings live in params/mapping.json (see
// mapping.go): the layout the game ships with — arrow keys
// drive (D / X shift, R recovers), the gamepad's left
// stick steers, its triggers are the pedals, LB / RB
// shift, Y recovers, the right stick press cycles the
// camera and B is the handbrake; the Leonardo stick's
// pedals drive too (its throttle / brake join the same
// values) and its buttons select gears directly. The file
// is written out with those defaults on first run and
// read at startup. input.json still tunes the feel: the
// keyboard response speeds become the bindings' ramp
// times and the gamepad section keeps its enabled flag,
// the stick deadzone and the slip-rumble strength.
//
// The menu controls are a separate application-operation
// definition (see ui.go) with its own bindings in
// params/uimapping.json: the screens poll operations —
// menu, confirm, up, down — and never read devices or UI
// keyboard events for menus.
package input

import (
	"log/slog"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nobonobo/inputkit"
	"github.com/nobonobo/inputkit/devices"
	"github.com/nobonobo/inputkit/gamepad"
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

// Value names in the engine definition.
const (
	valueSteering = "steering" // Float: every device's steering, unified
	valueThrottle = "throttle" // Float: keyboard ramp or RT, larger wins
	valueBrake    = "brake"    // Float: keyboard ramp or LT, larger wins

	valueShiftUp   = "shiftUp"
	valueShiftDown = "shiftDown"
	valueRecover   = "recover"
	valueCamera    = "camera"

	// The Leonardo stick's own values: its pedals and its
	// gear buttons (gearValue names the seven gear values).
	valueHandbrake   = "handbrake"
	valueClutch      = "clutch"
	valueGearReverse = "gearReverse"
)

// gearValue names the value of gear n's button (1..7).
func gearValue(n int) string {
	return "gear" + string(rune('0'+n))
}

// Speeds are the keyboard response speeds from input.json,
// in units per second. They become the ramp times of the
// keyboard bindings: a speed of 2 means the value swings
// fully in half a second.
type Speeds struct {
	Acceleration    float64
	Deceleration    float64
	Steering        float64
	SteeringRestore float64
}

// Provider owns the inputkit engine and the attached
// devices. It is created once at bootstrap and shared by
// every screen through the global state.
type Provider struct {
	engine *inputkit.Engine

	// The driving engine's keyboard tracker, kept so the
	// input log can attribute keyboard-sourced values.
	kb *keyboard.Tracker

	// The driving engine's mouse tracker. No value is
	// bound to the mouse; the tracker exists so the
	// provider can tell whether the mouse is in use
	// (see otherSourcesSignificant).
	ms *mouse.Tracker

	speeds         Speeds
	gamepadEnabled bool
	deadzone       float64
	slipRumble     float64
	ffbStrength    float64
	ffbMaxTorque   float64

	// The wiring (value -> source pairs) in effect: the
	// content of params/mapping.json when it was loaded,
	// or the built-in defaults. applyMapping clones it and
	// adds the dynamic shapings before handing it to the
	// engine.
	wiring         []inputkit.Binding
	wiringFromFile bool

	// Attach names the bindings use. All are the
	// type-derived names AttachDevice returns; each is
	// verified (and the mapping rebuilt) on first attach,
	// in case an adapter type is ever renamed.
	padName   string
	wheelName string
	stickName string

	pad *gamepad.Pad

	// Slip-rumble state: the smoothed motor levels and
	// the levels last sent to the pad, so steady levels
	// are not resent every step.
	rumbleStrong, rumbleWeak         float64
	rumbleSentStrong, rumbleSentWeak float32

	// Wheel force-feedback state: the level last sent to
	// the steering wheel, so steady levels are not resent
	// every step.
	ffbSent float32
	// TEMP DEBUG (FFB diagnosis): the last torque the
	// car produced, the wheel's own Active reading and
	// the last SetRumble error, for the play screen's
	// input log.
	ffbTorque float64
	ffbActive bool
	ffbErr    string

	wheel wheelTracker
	stick stickTracker

	lastReconcile time.Time

	// deviceChanged is set by the raw-input port when a
	// HID device arrives or leaves (Windows); the wheel
	// and stick reconcile passes run on it (and once at
	// startup) instead of on the timer. devicesSynced
	// marks the startup pass done.
	deviceChanged atomic.Bool
	devicesSynced bool

	// defocused is set by the window hook when the game
	// window loses activation (Windows WM_ACTIVATEAPP);
	// platforms without the hook never set it, so the
	// window reads as focused there. The slip rumble is
	// gated on it: a defocused game must go quiet.
	defocused atomic.Bool

	// raw holds the platform raw-input state (Windows:
	// the port installed on the game window; elsewhere,
	// nothing).
	raw rawInputState

	// The application operations (the menu controls):
	// their own engine and definition, updated alongside
	// the driving engine.
	ui *uiControls

	// Button edges of the latest Update: a Pressed flag is
	// true only in the step where the button went down.
	prevCamera    bool
	cameraPressed bool

	// Gear state of the latest Update: gearHeld is the
	// gear (1..7) whose button is currently held (0 =
	// none), reverseHeld the reverse button's level, and
	// neutralPressed the edge of every gate releasing at
	// once (the lever returning to neutral).
	gearHeld       int
	reverseHeld    bool
	prevGateHeld   bool
	neutralPressed bool
}

// New creates the provider and attaches the keyboard. The
// gamepad and the wheel are attached by the reconcile pass
// in Update, so plugging them in after startup works.
func New() *Provider {
	p := &Provider{
		speeds: Speeds{
			Acceleration:    2.0,
			Deceleration:    4.0,
			Steering:        3.0,
			SteeringRestore: 6.0,
		},
		gamepadEnabled: true,
		deadzone:       0.08,
		padName:        "input.padDevice",
		wheelName:      "diysteering.DIYControllerDevice",
		stickName:      "input.stickDevice",
	}
	defs := []inputkit.ValueDef{
		{Name: valueSteering, Type: inputkit.Float},
		{Name: valueThrottle, Type: inputkit.Float},
		{Name: valueBrake, Type: inputkit.Float},
		{Name: valueHandbrake, Type: inputkit.Float},
		{Name: valueClutch, Type: inputkit.Float},
		{Name: valueShiftUp, Type: inputkit.Bool},
		{Name: valueShiftDown, Type: inputkit.Bool},
		{Name: valueRecover, Type: inputkit.Bool},
		{Name: valueCamera, Type: inputkit.Bool},
		{Name: valueGearReverse, Type: inputkit.Bool},
	}
	for n := 1; n <= 7; n++ {
		defs = append(defs, inputkit.ValueDef{Name: gearValue(n), Type: inputkit.Bool})
	}
	p.engine = inputkit.New(inputkit.Definition{Values: defs})
	p.kb = attachEngineKeyboard(p.engine)
	p.ms = attachEngineMouse(p.engine)
	p.ui = newUIControls(p)
	p.registerWheel()
	p.registerStick()
	p.wiring = p.loadWiring()
	p.applyMapping()
	return p
}

// ApplyParams retunes the bindings from reloaded input
// params: the keyboard speeds become ramp times, the
// gamepad deadzone is applied to the stick binding, and a
// disabled gamepad is detached (and stays detached).
func (p *Provider) ApplyParams(speeds Speeds, gamepadEnabled bool, deadzone, slipRumble, ffbStrength, ffbMaxTorque float64) {
	p.speeds = speeds
	p.deadzone = deadzone
	p.slipRumble = slipRumble
	p.ffbStrength = ffbStrength
	p.ffbMaxTorque = ffbMaxTorque
	if p.gamepadEnabled && !gamepadEnabled {
		p.detachPad()
	}
	p.gamepadEnabled = gamepadEnabled
	p.applyMapping()
}

// Update advances the input by one fixed step: the
// gamepad reconcile pass runs about once a second (the
// XInput pad has no connect event), the wheel and stick
// passes run on device-change events, then the engine
// resolves the values and the button edges are latched
// for this step. The keyboard needs no gating here: on
// Windows it arrives as Raw Input window messages, which
// Windows only delivers while the game window is in the
// foreground; on the web, DOM events are page-scoped by
// construction.
func (p *Provider) Update() {
	if time.Since(p.lastReconcile) >= time.Second {
		p.lastReconcile = time.Now()
		p.reconcilePad()
	}
	if !p.devicesSynced || p.deviceChanged.Swap(false) {
		p.devicesSynced = true
		p.reconcileWheel()
		p.reconcileStick()
	}
	p.serviceRawInput()
	p.engine.Update()
	p.ui.update()

	v := p.engine.Values()
	p.cameraPressed, p.prevCamera = edge(v.Bool(valueCamera), p.prevCamera)

	// Gear buttons are levels, not edges: an H-pattern
	// gate holds its button for as long as the lever sits
	// in it, and the selected gear follows the lever. A
	// real gate holds one button at a time; if two ever
	// read held together, the first (lowest gear) wins.
	p.gearHeld = 0
	for n := 1; n <= 7; n++ {
		if v.Bool(gearValue(n)) {
			p.gearHeld = n
			break
		}
	}
	p.reverseHeld = v.Bool(valueGearReverse)

	// The neutral edge: a gate (a gear or reverse) was
	// held last step and none is held now — the lever
	// returned to neutral. It fires once, on the
	// transition only, so sequential shifting stays
	// available while the lever sits in neutral.
	gateHeld := p.gearHeld != 0 || p.reverseHeld
	p.neutralPressed = p.prevGateHeld && !gateHeld
	p.prevGateHeld = gateHeld
}

// edge reports a rising edge and the level to remember.
func edge(level, prev bool) (rose, next bool) {
	return level && !prev, level
}

// Throttle returns the acceleration input, 0 to 1: the
// keyboard ramp and the gamepad's right trigger, whichever
// is larger.
func (p *Provider) Throttle() float64 {
	return float64(p.engine.Values().Float(valueThrottle))
}

// Brake returns the deceleration input, 0 to 1: the
// keyboard ramp and the gamepad's left trigger, whichever
// is larger.
func (p *Provider) Brake() float64 {
	return float64(p.engine.Values().Float(valueBrake))
}

// Steer returns the steering input, -1 (full left) to 1
// (full right). Every steering device feeds the one
// steering value — the keyboard's left key through a -1
// binding scale — and the engine's largest-wins
// aggregation is the whole composition: no device has
// priority, the strongest deflection speaks.
func (p *Provider) Steer() float64 {
	return float64(p.engine.Values().Float(valueSteering))
}

// ShiftUp reports whether a shift-up input is held
// (keyboard D or gamepad RB).
func (p *Provider) ShiftUp() bool {
	return p.engine.Values().Bool(valueShiftUp)
}

// ShiftDown reports whether a shift-down input is held
// (keyboard X or gamepad LB).
func (p *Provider) ShiftDown() bool {
	return p.engine.Values().Bool(valueShiftDown)
}

// Recover reports whether a recover input is held
// (keyboard R or gamepad Y).
func (p *Provider) Recover() bool {
	return p.engine.Values().Bool(valueRecover)
}

// Handbrake returns the stick's side brake input, 0 to 1.
func (p *Provider) Handbrake() float64 {
	return float64(p.engine.Values().Float(valueHandbrake))
}

// Clutch returns the stick's clutch pedal input, 0 to 1.
func (p *Provider) Clutch() float64 {
	return float64(p.engine.Values().Float(valueClutch))
}

// GearHeld reports the gear (1..7) whose button is
// currently held, or false when no gear button is held
// (the lever is in neutral or in transit between gates).
func (p *Provider) GearHeld() (int, bool) {
	return p.gearHeld, p.gearHeld != 0
}

// ReverseHeld reports whether the reverse button is
// currently held: like the gear gates, it is a level —
// the gearbox follows it into reverse while it is held.
func (p *Provider) ReverseHeld() bool { return p.reverseHeld }

// NeutralPressed reports the step on which the last held
// gear gate (or the reverse button) was released: the
// lever returned to neutral, so the gearbox is sent to
// neutral once. It is an edge, not a level — while the
// lever stays in neutral nothing is forced.
func (p *Provider) NeutralPressed() bool { return p.neutralPressed }

// MenuPressed reports the menu operation's rising edge in
// the latest Update (Escape or Start) — an application
// operation, resolved by the UI definition (see ui.go).
func (p *Provider) MenuPressed() bool { return p.ui.MenuPressed() }

// ActionPressed reports the confirm operation's rising
// edge in the latest Update (Enter or B).
func (p *Provider) ActionPressed() bool { return p.ui.ConfirmPressed() }

// CameraPressed reports the gamepad camera button's rising
// edge in the latest Update (right stick press).
func (p *Provider) CameraPressed() bool { return p.cameraPressed }

// NavUpPressed reports a menu-up operation in the latest
// Update (Up key, D-pad up, or the stick pushed up).
func (p *Provider) NavUpPressed() bool { return p.ui.UpPressed() }

// NavDownPressed reports a menu-down operation in the
// latest Update (Down key, D-pad down, or the stick
// pushed down).
func (p *Provider) NavDownPressed() bool { return p.ui.DownPressed() }

// CancelPressed reports the cancel operation's rising
// edge in the latest Update (Backspace or A). Defined for
// screens that grow a back action; nothing consumes it
// yet.
func (p *Provider) CancelPressed() bool { return p.ui.CancelPressed() }

// LeftPressed reports a move-left operation in the latest
// Update (Left key or D-pad left). Defined for screens
// that grow horizontal selection; nothing consumes it
// yet.
func (p *Provider) LeftPressed() bool { return p.ui.LeftPressed() }

// RightPressed reports a move-right operation in the
// latest Update (Right key or D-pad right). Defined for
// screens that grow horizontal selection; nothing
// consumes it yet.
func (p *Provider) RightPressed() bool { return p.ui.RightPressed() }

// attachDevice attaches a device to both engines (the
// driving values and the application operations share the
// same devices). The returned name is the driving
// engine's; the UI engine derives the same name from the
// same device type.
func (p *Provider) attachDevice(dev devices.Device) (string, error) {
	name, err := p.engine.AttachDevice(dev)
	if err != nil {
		return "", err
	}
	if _, err := p.ui.engine.AttachDevice(dev); err != nil {
		slog.Warn("input: UI attach failed", "name", name, "error", err)
	}
	return name, nil
}

// detachDevice removes a device from both engines; its
// values read zero from the next Update on.
func (p *Provider) detachDevice(name string) {
	p.engine.DetachDevice(name)
	p.ui.engine.DetachDevice(name)
}

// PadAttached reports whether a gamepad is currently
// attached and connected.
func (p *Provider) PadAttached() bool {
	return p.pad != nil && p.pad.Connected()
}

// FFBDebug returns the last force-feedback state for
// the input log (TEMP DEBUG): the wheel's own Active
// reading, the torque the car produced (N·m), the
// level last sent to the wheel (0 while gated off) and
// the last send error, if any.
func (p *Provider) FFBDebug() (active bool, torque, sent float64, err string) {
	return p.ffbActive, p.ffbTorque, float64(p.ffbSent), p.ffbErr
}

// RecoverDebug returns the resolved recover value with
// its two sources split out — the keyboard's R key and the
// gamepad's Y button — for the input log's investigation
// into recover firing on its own.
func (p *Provider) RecoverDebug() (recover, kbR, padY bool) {
	recover = p.Recover()
	if p.kb != nil {
		kbR = p.kb.Down(keyboard.KeyR)
	}
	if p.pad != nil {
		if b := p.pad.Buttons(); len(b) > 3 {
			padY = b[3]
		}
	}
	return recover, kbR, padY
}

// slipRumbleWeakMix is the weak (high-frequency) motor's
// share of the slip rumble; the strong (low-frequency)
// motor takes the full level.
const slipRumbleWeakMix = 0.7

// windowFocused reports whether the game window is the
// foreground application, as far as the platform hook
// knows (see the defocused field).
func (p *Provider) windowFocused() bool { return !p.defocused.Load() }



// SlipRumble drives the gamepad's rumble from the
// tire-slip level (0..1, the same signal that feeds the
// slip sound and the tire smoke). The effect runs only
// while the pad is the active device (Pad.Active) and
// the game window is focused: a pad nobody is operating
// stays silent, so driving with the wheel never buzzes
// an idle pad. The strength comes from input.json
// (gamepad.slipRumble, 0 = off). Call it once per fixed
// step; the motor levels are smoothed like the slip
// sound's gain, and levels that barely moved are not
// resent.
//
// Whenever the effect is not allowed — no pad, pad
// disabled, strength 0, pad no longer active, window
// defocused — the motors are zeroed at once rather
// than faded: those are "stop now" states, not the end
// of a slide.
func (p *Provider) SlipRumble(elapsedSeconds, level float64) {
	if p.pad == nil || !p.gamepadEnabled || p.slipRumble <= 0 ||
		!p.windowFocused() || !p.pad.Active() {
		p.StopSlipRumble()
		return
	}
	target := min(max(level, 0), 1) * p.slipRumble
	alpha := 1 - math.Exp(-elapsedSeconds/0.03)
	p.rumbleStrong += (target - p.rumbleStrong) * alpha
	p.rumbleWeak += (target*slipRumbleWeakMix - p.rumbleWeak) * alpha
	if target == 0 && p.rumbleStrong < 0.01 && p.rumbleWeak < 0.01 {
		p.rumbleStrong, p.rumbleWeak = 0, 0
	}
	p.sendRumble()
}

// StopSlipRumble zeroes the rumble at once. The screens
// call it where the per-step SlipRumble calls stop —
// the pause menu opening, the play scene going away —
// so the motors never stay on.
func (p *Provider) StopSlipRumble() {
	p.rumbleStrong, p.rumbleWeak = 0, 0
	p.sendRumble()
}

// otherSourcesSignificant reports whether another input
// source is in use, as the veto the steering wheel's
// Active is registered with (see reconcileWheel): while
// any of the keyboard, the mouse or the gamepad reads
// Active — operated within the last few seconds, with a
// control still held counting as operating — the wheel
// does not count as the device in use, so its force
// feedback stays off. Once none of them has been
// operated for a while, the veto lifts.
func (p *Provider) otherSourcesSignificant() bool {
	if p.kb != nil && p.kb.Active() {
		return true
	}
	if p.ms != nil && p.ms.Active() {
		return true
	}
	if p.pad != nil && p.pad.Active() {
		return true
	}
	return false
}

// ffbDeadband is how far the wheel's force level may lag
// the target before an update is sent; a zero target is
// always sent, so the force never lingers.
const ffbDeadband = 0.01

// ffbSign maps the model's aligning torque onto the
// wheel's force direction: the device's positive force
// pushes the steering in the model's negative direction,
// so the sign is flipped here, at the device boundary
// (confirmed reversed on the real wheel, 2026-11-29).
const ffbSign = -1

// WheelForce drives the DIY steering wheel's force
// feedback from the car's steering aligning torque, in
// N·m at the road wheels (see Car.SteeringAlignTorque).
// The torque is normalized by input.json's
// wheel.ffbMaxTorque and scaled by wheel.ffbStrength,
// then applied as a constant force on the wheel (the
// device sums its force axes into the one steering
// motor). Call it once per fixed step while playing.
//
// The wheel is driven only while the wheel itself is
// the active device. Its Active is its own report
// stream, vetoed while another source carries
// significant values (see otherSourcesSignificant and
// the wheel's SetSuppressActive registration): a wheel
// nobody is operating gets no force, and neither does
// one whose user is busy on the keyboard, the mouse or
// the gamepad. The force stops at once when the wheel
// goes inactive or is detached, the strength is 0 or
// the window is defocused; StopWheelForce covers the
// stops the caller owns (the pause menu, the scene
// exit, defocus — see the window hook).
func (p *Provider) WheelForce(torque float64) {
	p.ffbTorque = torque // TEMP DEBUG
	if !p.wheelAttached() || !p.windowFocused() || p.ffbStrength <= 0 || p.ffbMaxTorque <= 0 {
		p.StopWheelForce()
		return
	}
	dev := p.engine.Device(p.wheelName)
	p.ffbActive = dev != nil && dev.Active() // TEMP DEBUG
	if dev == nil || !p.ffbActive {
		p.StopWheelForce()
		return
	}
	v := float32(min(max(torque/p.ffbMaxTorque, -1), 1) * p.ffbStrength * ffbSign)
	if v == p.ffbSent {
		return
	}
	if v != 0 && math.Abs(float64(v-p.ffbSent)) < ffbDeadband {
		return
	}
	if err := dev.SetRumble(v, 0); err != nil {
		p.ffbErr = err.Error() // TEMP DEBUG
		return
	}
	p.ffbErr = ""
	p.ffbSent = v
}

// StopWheelForce zeroes the steering wheel's force
// feedback at once. Safe to call when no force is
// running (it sends nothing then).
func (p *Provider) StopWheelForce() {
	if p.ffbSent == 0 {
		return
	}
	p.ffbSent = 0
	if dev := p.engine.Device(p.wheelName); dev != nil {
		_ = dev.SetRumble(0, 0)
	}
}

func (p *Provider) sendRumble() {
	strong, weak := float32(p.rumbleStrong), float32(p.rumbleWeak)
	if math.Abs(float64(strong-p.rumbleSentStrong)) < 0.02 &&
		math.Abs(float64(weak-p.rumbleSentWeak)) < 0.02 {
		return
	}
	p.rumbleSentStrong, p.rumbleSentWeak = strong, weak
	if p.pad != nil {
		_ = p.pad.SetRumble(strong, weak)
	}
}

// PadTriggers returns the gamepad's raw trigger readings
// (left, right), 0 to 1, for the input log. The log is
// the one place that still looks at a single device, so
// it reads the pad directly instead of going through the
// (device-neutral) values.
func (p *Provider) PadTriggers() (lt, rt float64) {
	if p.pad == nil {
		return 0, 0
	}
	values := p.pad.ButtonValues()
	if len(values) > 7 {
		return float64(values[6]), float64(values[7])
	}
	return 0, 0
}

// rampSeconds converts a response speed (units per second)
// into the seconds a binding ramp takes to swing fully.
func rampSeconds(speed float64) float32 {
	if speed <= 0 {
		return 0
	}
	return float32(1.0 / speed)
}

// applyMapping hands the current wiring to the engine,
// with the dynamic shapings applied over it: the keyboard
// bindings ramp at the input.json response speeds (the
// pedals and the steering value), and the pad's steering
// value takes the input.json gamepad deadzone. When the
// engine rejects a wiring that came from mapping.json,
// the built-in defaults take over (the file is left alone
// so it can be fixed).
func (p *Provider) applyMapping() {
	steerAttack := rampSeconds(p.speeds.Steering)
	steerRelease := rampSeconds(p.speeds.SteeringRestore)
	accelRamp := rampSeconds(p.speeds.Acceleration)
	decelRamp := rampSeconds(p.speeds.Deceleration)
	build := func(wiring []inputkit.Binding) inputkit.Mapping {
		m := inputkit.Mapping{Bindings: make([]inputkit.Binding, len(wiring))}
		copy(m.Bindings, wiring)
		for i := range m.Bindings {
			b := &m.Bindings[i]
			if strings.HasPrefix(b.Source, "keyboard:") {
				switch b.Value {
				case valueSteering:
					b.Attack, b.Release = steerAttack, steerRelease
				case valueThrottle:
					b.Attack, b.Release = accelRamp, accelRamp
				case valueBrake:
					b.Attack, b.Release = decelRamp, decelRamp
				}
			}
			if b.Source == p.padName+":axis/0" {
				// The gamepad's steering binding takes
				// the input.json gamepad deadzone.
				b.Deadzone = float32(p.deadzone)
			}
		}
		return m
	}
	if err := p.engine.SetMapping(build(p.wiring)); err != nil {
		slog.Warn("input: mapping rejected", "error", err)
		if p.wiringFromFile {
			slog.Warn("input: falling back to the default mapping")
			p.wiring = p.defaultWiring()
			p.wiringFromFile = false
			if err := p.engine.SetMapping(build(p.wiring)); err != nil {
				slog.Warn("input: default mapping rejected", "error", err)
			}
		}
	}
}

// reconcilePad attaches the first listed gamepad when none
// is attached, and detaches a pad that went away.
func (p *Provider) reconcilePad() {
	if p.pad != nil && !p.pad.Connected() {
		p.detachPad()
	}
	if p.pad != nil || !p.gamepadEnabled {
		return
	}
	infos, err := gamepad.List()
	if err != nil || len(infos) == 0 {
		return
	}
	pad, err := gamepad.Open(infos[0].Index)
	if err != nil {
		return
	}
	name, err := p.attachDevice(&padDevice{pad: pad})
	if err != nil {
		pad.Close()
		return
	}
	p.pad = pad
	slog.Info("input: gamepad attached", "name", name, "index", infos[0].Index)
	if name != p.padName {
		// The adapter type was renamed: rewrite the
		// wirings' sources and rebuild the mappings
		// against the real name.
		p.renameSource(p.padName, name)
		p.ui.renameSource(p.padName, name)
		p.padName = name
		p.applyMapping()
		p.ui.applyMapping()
	}
}

// detachPad removes the gamepad from the engines and
// closes it; its values read zero from the next Update on.
func (p *Provider) detachPad() {
	if p.pad == nil {
		return
	}
	p.StopSlipRumble()
	p.detachDevice(p.padName)
	p.pad.Close()
	p.pad = nil
	slog.Info("input: gamepad detached")
}
