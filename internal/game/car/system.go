package car

import (
	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/lacking/app"
	"github.com/mokiat/lacking/ui"
)

// CarKeyboardConfig maps keyboard input to the car, following rally-mka.
type CarKeyboardConfig struct {
	AccelerateKey ui.KeyCode
	DecelerateKey ui.KeyCode
	TurnLeftKey   ui.KeyCode
	TurnRightKey  ui.KeyCode
	ShiftUpKey    ui.KeyCode
	ShiftDownKey  ui.KeyCode
	RecoverKey    ui.KeyCode

	AccelerationChangeSpeed float64
	DecelerationChangeSpeed float64
	SteeringChangeSpeed     float64
	SteeringRestoreSpeed    float64

	// RecoverEnabled turns on the automatic counter-steer
	// (recover): when the car slides sideways, the steering is
	// trimmed back towards the direction of travel.
	RecoverEnabled bool
	// SteeringSpeedLimitEnabled turns the speed-sensitive steering
	// cap back on: the steering input is limited to
	// 1.0 / (1.0 + 0.05*speed), so full lock shrinks as speed
	// rises. Off by default.
	SteeringSpeedLimitEnabled bool
}

// CarSystem drives a single car from keyboard input. It is the adapted
// equivalent of rally-mka's preset.CarSystem, without the ECS layer:
// this project has no ECS, so the system holds its car directly.
type CarSystem struct {
	car      *Car
	keyboard CarKeyboardConfig

	keysOfInterest map[ui.KeyCode]struct{}
	keyStates      map[ui.KeyCode]bool

	steeringInput  float64
	steeringAmount float64
	acceleration   float64
	deceleration   float64
	recover        bool
	lightsOn       bool

	// drivetrain is the engine and gearbox between the throttle
	// and the wheels (see Drivetrain). Shifting is edge-triggered:
	// prevShiftUp/prevShiftDown remember the combined keyboard and
	// gamepad shift inputs of the previous step, so one press
	// steps exactly one gear.
	drivetrain    *Drivetrain
	prevShiftUp   bool
	prevShiftDown bool

	// Gamepad input, driven alongside the keyboard: the play
	// screen hands connected gamepads over via SetGamepad,
	// and updateKeyboard blends them in (whichever device is
	// moved wins for that axis). The engine exposes four
	// gamepad slots (index 0..3); each slot holds the gamepad
	// its events reported, empty until one arrives. The layout
	// maps each driving action to a gamepad binding from
	// input.json (see GamepadLayout); a binding applies to the
	// gamepad with its index, or to any gamepad when its index
	// is "*".
	gamepads         [4]app.Gamepad
	gamepadEnabled   bool
	gamepadDeadzone  float64
	gamepadLayout    gamepadLayout
	gamepadRecover   bool
	gamepadShiftUp   bool
	gamepadShiftDown bool
}

func NewCarSystem(car *Car, keyboard CarKeyboardConfig) *CarSystem {
	return &CarSystem{
		car:            car,
		keyboard:       keyboard,
		keysOfInterest: make(map[ui.KeyCode]struct{}),
		keyStates:      make(map[ui.KeyCode]bool),
		drivetrain:     NewDrivetrain(car.EngineParams(), car.GearboxParams()),
	}
}

// SetLightsOn toggles the head, tail and beam lights.
func (s *CarSystem) SetLightsOn(on bool) {
	s.lightsOn = on
}

// ApplyParams retunes the car from reloaded vehicle params. It
// returns the names of creation-time values that changed and need a
// restart.
func (s *CarSystem) ApplyParams(params VehicleParams) []string {
	notes := s.car.ApplyParams(params)
	s.drivetrain.ApplyParams(params.Engine, params.Gearbox)
	return notes
}

// Gear returns the drivetrain's current gear: -1 reverse, 0
// neutral, 1..n forward.
func (s *CarSystem) Gear() int {
	return s.drivetrain.Gear()
}

// GearLabel returns the current gear as a driver would read it:
// "R", "N" or the forward gear number.
func (s *CarSystem) GearLabel() string {
	return s.drivetrain.GearLabel()
}

// EngineRPM returns the current engine speed in revolutions per
// minute.
func (s *CarSystem) EngineRPM() float64 {
	return s.drivetrain.RPM()
}

// MaxEngineRPM returns the engine's redline speed in revolutions
// per minute.
func (s *CarSystem) MaxEngineRPM() float64 {
	return s.drivetrain.MaxRPM()
}

// Throttle returns the current acceleration input, 0 to 1,
// from the keyboard and the gamepad combined.
func (s *CarSystem) Throttle() float64 {
	return s.acceleration
}

// SetGamepad hands a connected gamepad to the car system, so
// it can be polled alongside the keyboard. index is the gamepad
// number 0..3 the event reported; the gamepad is kept in that
// slot. Pass nil to clear the slot (for example when the
// gamepad is disconnected). Slots start empty and fill as
// events arrive, so all four indices are tracked.
func (s *CarSystem) SetGamepad(gamepad app.Gamepad, index int) {
	if index < 0 || index >= len(s.gamepads) {
		return
	}
	s.gamepads[index] = gamepad
}

// activeGamepad returns the first connected and supported
// gamepad in slot order 0..3, with its index, or nil and -1
// when no gamepad is usable.
func (s *CarSystem) activeGamepad() (app.Gamepad, int) {
	for index, gamepad := range s.gamepads {
		if gamepad == nil {
			continue
		}
		if !gamepad.Connected() || !gamepad.Supported() {
			continue
		}
		return gamepad, index
	}
	return nil, -1
}

// GamepadInputState reports the active gamepad's index (-1 when
// none is usable) and the values the input log shows: the raw
// trigger readings, the resolved throttle/brake binding values,
// and the blended acceleration/deceleration the car is using.
func (s *CarSystem) GamepadInputState() (index int, leftTrigger, rightTrigger, throttle, brake, acceleration, deceleration float64) {
	gamepad, index := s.activeGamepad()
	if gamepad == nil {
		return -1, 0, 0, 0, 0, s.acceleration, s.deceleration
	}
	return index,
		gamepad.LeftTrigger(), gamepad.RightTrigger(),
		s.gamepadLayout.throttle.value(gamepad, index, s.gamepadDeadzone),
		s.gamepadLayout.brake.value(gamepad, index, s.gamepadDeadzone),
		s.acceleration, s.deceleration
}

// ApplyInputParams retunes the keyboard response speeds and the
// steering assists from reloaded input params.
func (s *CarSystem) ApplyInputParams(params InputParams) {
	s.keyboard.AccelerationChangeSpeed = params.Keyboard.AccelerationChangeSpeed
	s.keyboard.DecelerationChangeSpeed = params.Keyboard.DecelerationChangeSpeed
	s.keyboard.SteeringChangeSpeed = params.Keyboard.SteeringChangeSpeed
	s.keyboard.SteeringRestoreSpeed = params.Keyboard.SteeringRestoreSpeed
	s.keyboard.RecoverEnabled = params.Keyboard.RecoverEnabled
	s.keyboard.SteeringSpeedLimitEnabled = params.Keyboard.SteeringSpeedLimitEnabled
	s.gamepadEnabled = params.Gamepad.Enabled
	s.gamepadDeadzone = params.Gamepad.Deadzone
	s.gamepadLayout = params.Gamepad.Layout.resolve()
}

// GamepadCameraBinding returns the gamepad index (-1 = any) and
// the ui button bound to the camera cycle action, so the play
// screen can match ButtonDown events against the layout.
func (s *CarSystem) GamepadCameraBinding() (int, ui.GamepadButton) {
	b := s.gamepadLayout.camera
	return b.index, b.uiButton()
}

// GamepadMenuBinding returns the gamepad index (-1 = any) and the
// ui button bound to the escape menu action.
func (s *CarSystem) GamepadMenuBinding() (int, ui.GamepadButton) {
	b := s.gamepadLayout.menu
	return b.index, b.uiButton()
}

// GamepadActionBinding returns the gamepad index (-1 = any) and
// the ui button bound to the menu action (confirm) input.
func (s *CarSystem) GamepadActionBinding() (int, ui.GamepadButton) {
	b := s.gamepadLayout.action
	return b.index, b.uiButton()
}

// Reset clears the driving state for a restart: inputs, gear and
// held keys return to their play-start values.
func (s *CarSystem) Reset() {
	s.steeringInput = 0
	s.steeringAmount = 0
	s.acceleration = 0
	s.deceleration = 0
	s.drivetrain.Reset()
	s.prevShiftUp = false
	s.prevShiftDown = false
	s.recover = false
	s.lightsOn = false
	for key := range s.keyStates {
		s.keyStates[key] = false
	}
}

func (s *CarSystem) OnKeyboardEvent(event ui.KeyboardEvent) bool {
	if _, ok := s.keysOfInterest[event.Code]; !ok {
		return false
	}
	switch event.Action {
	case ui.KeyboardActionDown:
		s.keyStates[event.Code] = true
	case ui.KeyboardActionUp:
		s.keyStates[event.Code] = false
	}
	return true
}

func (s *CarSystem) OnFixedUpdate(elapsedSeconds float64) {
	s.updateKeyboard(elapsedSeconds)
	s.updateCar(elapsedSeconds)
}

// applyGamepadInput blends gamepad input into the driving state,
// so the keyboard and the gamepad coexist: whichever device is
// moved wins for that axis. The bindings come from input.json
// (see GamepadLayout): left/right steer, throttle/brake are the
// pedals, shift-up/down are remembered for the edge-triggered
// gear shift in updateKeyboard, recover holds the same role as
// the keyboard Recover key. A disconnected, unsupported or
// disabled gamepad contributes nothing, so the keyboard keeps
// working alone.
func (s *CarSystem) applyGamepadInput() {
	s.gamepadShiftUp = false
	s.gamepadShiftDown = false
	if !s.gamepadEnabled {
		return
	}
	gamepad, index := s.activeGamepad()
	if gamepad == nil {
		return
	}
	layout := s.gamepadLayout
	// Steering: the left/right bindings resolve to 0..1 amounts
	// (how far the bound axis half is deflected); the difference
	// is the steering. Beyond the deadzone the pad sets the
	// steering directly, overriding the keyboard ramp; centred,
	// the keyboard ramp carries on from wherever it is.
	left := layout.left.value(gamepad, index, s.gamepadDeadzone)
	right := layout.right.value(gamepad, index, s.gamepadDeadzone)
	if steer := right - left; steer != 0 {
		s.steeringInput = steer
	}
	// Pedals: take the larger of the keyboard ramp and the bound
	// trigger/button, so either device can drive.
	if accel := layout.throttle.value(gamepad, index, s.gamepadDeadzone); accel > s.acceleration {
		s.acceleration = accel
	}
	if brake := layout.brake.value(gamepad, index, s.gamepadDeadzone); brake > s.deceleration {
		s.deceleration = brake
	}
	// Gear: remembered here; updateKeyboard combines these with
	// the keyboard ShiftUp/ShiftDown keys and shifts on the
	// rising edge, so one press steps exactly one gear.
	s.gamepadShiftDown = layout.shiftDown.pressed(gamepad, index)
	s.gamepadShiftUp = layout.shiftUp.pressed(gamepad, index)
	// Recover: remembered for the keyboard line below, which
	// ORs the keyboard key and the gamepad button.
	s.gamepadRecover = layout.recover.pressed(gamepad, index)
}

func (s *CarSystem) updateKeyboard(elapsedSeconds float64) {
	keyboard := s.keyboard

	s.keysOfInterest[keyboard.AccelerateKey] = struct{}{}
	s.keysOfInterest[keyboard.DecelerateKey] = struct{}{}
	s.keysOfInterest[keyboard.TurnLeftKey] = struct{}{}
	s.keysOfInterest[keyboard.TurnRightKey] = struct{}{}
	s.keysOfInterest[keyboard.ShiftUpKey] = struct{}{}
	s.keysOfInterest[keyboard.ShiftDownKey] = struct{}{}
	s.keysOfInterest[keyboard.RecoverKey] = struct{}{}

	if s.keyStates[keyboard.AccelerateKey] {
		s.acceleration += elapsedSeconds * keyboard.AccelerationChangeSpeed
	} else {
		s.acceleration -= elapsedSeconds * keyboard.AccelerationChangeSpeed
	}
	s.acceleration = dprec.Clamp(s.acceleration, 0.0, 1.0)

	if s.keyStates[keyboard.DecelerateKey] {
		s.deceleration += elapsedSeconds * keyboard.DecelerationChangeSpeed
	} else {
		s.deceleration -= elapsedSeconds * keyboard.DecelerationChangeSpeed
	}
	s.deceleration = dprec.Clamp(s.deceleration, 0.0, 1.0)

	// The speed-sensitive steering cap (1.0 / (1.0 + 0.05*speed))
	// is off by default: it was removed 2026-11-20 at the user's
	// request, and input.json steeringSpeedLimitEnabled turns it
	// back on. With the cap off, steeringInput clamps to +/-1.0
	// at any speed.
	maxSteeringInput := 1.0
	if keyboard.SteeringSpeedLimitEnabled {
		maxSteeringInput = 1.0 / (1.0 + 0.05*s.car.Velocity())
	}
	switch {
	case s.keyStates[keyboard.TurnLeftKey] == s.keyStates[keyboard.TurnRightKey]:
		if s.steeringInput > 0.0 {
			s.steeringInput -= elapsedSeconds * keyboard.SteeringRestoreSpeed
			if s.steeringInput < 0.0 {
				s.steeringInput = 0.0
			}
		}
		if s.steeringInput < 0.0 {
			s.steeringInput += elapsedSeconds * keyboard.SteeringRestoreSpeed
			if s.steeringInput > 0.0 {
				s.steeringInput = 0.0
			}
		}
	case s.keyStates[keyboard.TurnLeftKey]:
		s.steeringInput -= elapsedSeconds * keyboard.SteeringChangeSpeed
		if s.steeringInput < -maxSteeringInput {
			s.steeringInput = -maxSteeringInput
		}
	case s.keyStates[keyboard.TurnRightKey]:
		s.steeringInput += elapsedSeconds * keyboard.SteeringChangeSpeed
		if s.steeringInput > maxSteeringInput {
			s.steeringInput = maxSteeringInput
		}
	}

	// Gamepad input blends in here, after the keyboard ramp and
	// before the steering amount is derived, so the gamepad's
	// analog values flow through the same recover/gear logic.
	s.applyGamepadInput()

	maxSteeringAngle := s.car.Axes()[0].MaxSteeringAngle()
	steeringAngle := maxSteeringAngle * dprec.Angle(s.steeringInput)

	carDirection := s.car.Chassis().Body().Rotation().OrientationZ()
	carDirection.Y = 0.0

	carActualDirection := s.car.Chassis().Body().Velocity()
	carActualDirection.Y = 0.0

	recoverSin := dprec.Vec3Cross(
		dprec.UnitVec3(carDirection),
		dprec.UnitVec3(carActualDirection),
	)
	var recoverAngle dprec.Angle
	if keyboard.RecoverEnabled && (carActualDirection.Length() > 10.0) && (recoverSin.Length() > 0.000001) {
		recoverAngle = -dprec.Angle(dprec.Sign(recoverSin.Y)) * dprec.Asin(recoverSin.Length())
		recoverAngle = dprec.Clamp(recoverAngle, -maxSteeringAngle, maxSteeringAngle)
	}

	recoverAngle = recoverAngle / 1.5
	// SteeringAmount is kept in the -1..1 range; the actual steering
	// angle is derived from it in updateCar.
	s.steeringAmount = float64(dprec.Clamp(steeringAngle+recoverAngle, -maxSteeringAngle, maxSteeringAngle) / maxSteeringAngle)

	// Gear shifting is edge-triggered: one press of ShiftUp or
	// ShiftDown (keyboard or gamepad) steps the gearbox one gear
	// (… 2, 1, N, R), replacing the previous level-triggered
	// Drive/Reverse selection.
	shiftUp := s.keyStates[keyboard.ShiftUpKey] || s.gamepadShiftUp
	shiftDown := s.keyStates[keyboard.ShiftDownKey] || s.gamepadShiftDown
	if shiftUp && !s.prevShiftUp {
		s.drivetrain.ShiftUp()
	}
	if shiftDown && !s.prevShiftDown {
		s.drivetrain.ShiftDown()
	}
	s.prevShiftUp = shiftUp
	s.prevShiftDown = shiftDown
	s.recover = s.keyStates[keyboard.RecoverKey] || s.gamepadRecover
}

func (s *CarSystem) updateCar(elapsedSeconds float64) {
	car := s.car
	chassisBody := car.Chassis().Body()

	for _, light := range car.Chassis().HeadLights() {
		light.SetVisible(s.lightsOn)
	}
	for _, light := range car.Chassis().BeamLights() {
		light.SetVisible(s.lightsOn)
	}
	for _, light := range car.Chassis().TailLights() {
		light.SetVisible(s.lightsOn)
	}
	for _, light := range car.Chassis().StopLights() {
		light.SetVisible(s.deceleration > 0.1)
	}

	if s.recover {
		rotationVector := dprec.Vec3Cross(
			chassisBody.Rotation().OrientationY(),
			dprec.BasisYVec3(),
		)
		chassisBody.SetAngularVelocity(dprec.Vec3Prod(
			rotationVector, 100*elapsedSeconds,
		))
		velocity := chassisBody.Velocity()
		velocity.Y = 2.0
		chassisBody.SetVelocity(velocity)
	}

	groundStates := car.WheelGroundStates()

	// Engine drive: the drivetrain turns the throttle and the
	// driven wheels' average spin into a torque per driven wheel
	// (all four wheels are driven, as they were by the direct
	// drive it replaces). The torque becomes a spin change
	// through the wheel inertia, the same application the direct
	// drive used, with the engine and gearbox in between.
	var spinSum float64
	for _, axis := range car.Axes() {
		spinSum += axis.LeftWheel().Velocity() + axis.RightWheel().Velocity()
	}
	driveTorque := s.drivetrain.DriveTorque(elapsedSeconds, s.acceleration, spinSum/4.0, 4)
	// The torque works against the wheels' inertia plus the
	// engine's rotational inertia reflected through the gear
	// ratio, so it spins the wheels up slower in low gears.
	// While the clutch is still slipping (the engagement phase
	// after a shift) the engine is decoupled, so only the
	// wheels' own inertia applies.
	driveInertia := s.drivetrain.EffectiveWheelInertia(car.WheelInertia(), 4)
	if s.drivetrain.Engaging() {
		driveInertia = car.WheelInertia()
	}
	driveDeltaVelocity := driveTorque / driveInertia * elapsedSeconds

	for axisIndex, axis := range car.Axes() {
		// TODO: Use Ackermann steering. Needs an additional steering offset (intersection line) parameter.
		steeringAngle := -axis.MaxSteeringAngle() * dprec.Angle(s.steeringAmount)
		steeringQuat := dprec.RotationQuat(steeringAngle, dprec.BasisYVec3())
		direction := dprec.QuatVec3Rotation(steeringQuat, dprec.BasisXVec3())

		axis.LeftWheel().DirectionSolver().SetPrimaryBodyAxis(direction)
		axis.RightWheel().DirectionSolver().SetPrimaryBodyAxis(direction)

		// Acceleration: the drivetrain's per-wheel spin change,
		// computed once above (the same for every driven wheel).
		deltaVelocity := driveDeltaVelocity

		leftWheelBody := axis.LeftWheel().Body()
		rightWheelBody := axis.RightWheel().Body()

		leftWheelBody.SetAngularVelocity(dprec.Vec3Sum(leftWheelBody.AngularVelocity(),
			dprec.Vec3Prod(leftWheelBody.Rotation().OrientationX(), deltaVelocity),
		))
		rightWheelBody.SetAngularVelocity(dprec.Vec3Sum(rightWheelBody.AngularVelocity(),
			dprec.Vec3Prod(rightWheelBody.Rotation().OrientationX(), deltaVelocity),
		))

		// Braking
		if s.deceleration > 0.0 {
			// ABS: when a wheel's slip ratio passes the threshold
			// for the configured strength, release its brake for
			// this step so ground friction spins the wheel back
			// up towards rolling speed; the next steps reapply
			// the brake, so the braking pulses the way a real
			// ABS does. absStrength 0 disables ABS entirely (the
			// original behaviour); 1.0 intervenes at 10% slip.
			absStrength := car.ABSStrength()
			slipThreshold := 1.0 - 0.9*absStrength
			forward := dprec.QuatVec3Rotation(
				chassisBody.Rotation(), dprec.NewVec3(0.0, 0.0, 1.0),
			)
			wheelRadius := car.WheelRadius()

			leftWheelVelocity := dprec.Vec3Dot(
				leftWheelBody.AngularVelocity(),
				leftWheelBody.Rotation().OrientationX(),
			)
			leftWheelAmount := axis.MaxBraking() * s.deceleration * elapsedSeconds
			if absStrength > 0.0 && wheelSlipRatio(leftWheelVelocity, dprec.Vec3Dot(leftWheelBody.Velocity(), forward), wheelRadius) > slipThreshold {
				leftWheelAmount = 0
			}
			if leftWheelVelocity < leftWheelAmount {
				leftWheelAmount = leftWheelVelocity
			}
			leftWheelBody.SetAngularVelocity(dprec.Vec3Sum(
				leftWheelBody.AngularVelocity(),
				dprec.Vec3Prod(leftWheelBody.Rotation().OrientationX(), -leftWheelAmount),
			))

			rightWheelVelocity := dprec.Vec3Dot(
				rightWheelBody.AngularVelocity(),
				rightWheelBody.Rotation().OrientationX(),
			)
			rightWheelAmount := axis.MaxBraking() * s.deceleration * elapsedSeconds
			if absStrength > 0.0 && wheelSlipRatio(rightWheelVelocity, dprec.Vec3Dot(rightWheelBody.Velocity(), forward), wheelRadius) > slipThreshold {
				rightWheelAmount = 0
			}
			if rightWheelVelocity < rightWheelAmount {
				rightWheelAmount = rightWheelVelocity
			}
			rightWheelBody.SetAngularVelocity(dprec.Vec3Sum(
				rightWheelBody.AngularVelocity(),
				dprec.Vec3Prod(rightWheelBody.Rotation().OrientationX(), -rightWheelAmount),
			))
		}

		// Road-load reaction: the road pushes back on the
		// tires, pulling each grounded wheel's spin toward
		// rolling speed in proportion to its load, and pushes
		// the car with the same force.
		s.applyRoadLoad(axis.LeftWheel(), groundStates[axisIndex*2], elapsedSeconds)
		s.applyRoadLoad(axis.RightWheel(), groundStates[axisIndex*2+1], elapsedSeconds)
	}
}

// applyRoadLoad applies the road's longitudinal tire force
// to one wheel and, as its pair, to the car. The force is
// proportional to the slip speed (tire surface speed minus
// the wheel's forward speed) and to the wheel's load, capped
// by the friction limit mu * N. The reaction torque (force
// times the wheel radius, about the axle) slows a wheel
// spinning faster than rolling and spins a locked wheel on a
// moving car back up; the same force applied to the chassis
// is what actually pushes the car forward (and holds it back
// when the slip is negative, as under engine braking or a
// locked wheel). Applying only the torque half would delete
// the wheel's spin energy without moving the car, which
// feels like a large rolling resistance under power. An
// airborne or fully unloaded wheel feels nothing: in the air
// only the brake and the natural decay act on the spin, as
// they should.
func (s *CarSystem) applyRoadLoad(wheel *Wheel, ground WheelGroundState, elapsedSeconds float64) {
	wheels := s.car.params.Wheels
	stiffness := wheels.RoadLoadStiffness
	if stiffness <= 0 || !ground.Contact || ground.LoadFactor <= 0 {
		return
	}
	body := wheel.Body()
	axle := body.Rotation().OrientationX()
	// Rolling direction: the axle crossed with world up, the
	// same convention as the lateral tire model.
	forward := dprec.Vec3Cross(axle, dprec.BasisYVec3())
	if dprec.Vec3Dot(forward, forward) < 1e-6 {
		return
	}
	forward = dprec.UnitVec3(forward)
	spin := dprec.Vec3Dot(body.AngularVelocity(), axle)
	forwardSpeed := dprec.Vec3Dot(body.Velocity(), forward)
	slipSpeed := spin*wheels.Radius - forwardSpeed
	force := stiffness * ground.LoadFactor * slipSpeed
	maxForce := wheels.Friction * s.car.StaticWheelLoad() * ground.LoadFactor
	if force > maxForce {
		force = maxForce
	} else if force < -maxForce {
		force = -maxForce
	}
	deltaSpin := -force * wheels.Radius / wheels.Inertia * elapsedSeconds
	body.SetAngularVelocity(dprec.Vec3Sum(
		body.AngularVelocity(),
		dprec.Vec3Prod(axle, deltaSpin),
	))

	// The paired force on the car, over the whole car's mass.
	// The yaw from a left/right force difference is neglected:
	// the force is applied as a pure velocity change of the
	// chassis along the wheel's rolling direction.
	chassisBody := s.car.Chassis().Body()
	chassisBody.SetVelocity(dprec.Vec3Sum(
		chassisBody.Velocity(),
		dprec.Vec3Prod(forward, force*elapsedSeconds/s.car.TotalMass()),
	))
}

// wheelSlipRatio compares a wheel's actual spin about its axle with
// the spin pure rolling at its current forward speed would need:
// 0 is free rolling, 1 is fully locked. It returns -1 when the car
// is too slow (under 0.5 m/s forward) for the ratio to mean
// anything, so ABS stays out of the way at a standstill and in
// reverse.
func wheelSlipRatio(spin, forwardSpeed, radius float64) float64 {
	if forwardSpeed < 0.5 {
		return -1
	}
	rollingSpin := forwardSpeed / radius
	return (rollingSpin - spin) / rollingSpin
}
