package car

import (
	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/lacking/ui"
)

const (
	CarGearNeutral CarGear = iota
	CarGearForward
	CarGearReverse
)

type CarGear int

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
	gear           CarGear
	recover        bool
	lightsOn       bool
}

func NewCarSystem(car *Car, keyboard CarKeyboardConfig) *CarSystem {
	return &CarSystem{
		car:            car,
		keyboard:       keyboard,
		keysOfInterest: make(map[ui.KeyCode]struct{}),
		keyStates:      make(map[ui.KeyCode]bool),
		gear:           CarGearForward,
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
	return s.car.ApplyParams(params)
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

	if s.keyStates[keyboard.ShiftDownKey] {
		s.gear = CarGearReverse
	}
	if s.keyStates[keyboard.ShiftUpKey] {
		s.gear = CarGearForward
	}
	s.recover = s.keyStates[keyboard.RecoverKey]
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

	for _, axis := range car.Axes() {
		// TODO: Use Ackermann steering. Needs an additional steering offset (intersection line) parameter.
		steeringAngle := -axis.MaxSteeringAngle() * dprec.Angle(s.steeringAmount)
		steeringQuat := dprec.RotationQuat(steeringAngle, dprec.BasisYVec3())
		direction := dprec.QuatVec3Rotation(steeringQuat, dprec.BasisXVec3())

		axis.LeftWheel().DirectionSolver().SetPrimaryBodyAxis(direction)
		axis.RightWheel().DirectionSolver().SetPrimaryBodyAxis(direction)

		// Acceleration
		var deltaVelocity float64
		if s.gear == CarGearForward {
			deltaVelocity = axis.MaxAcceleration() * s.acceleration * elapsedSeconds
		} else {
			deltaVelocity = -axis.MaxAcceleration() * s.acceleration * axis.ReverseRatio() * elapsedSeconds
		}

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
	}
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
