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

	autoMaxSteeringAmount := 1.0 / (1.0 + 0.05*s.car.Velocity())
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
		if s.steeringInput < -autoMaxSteeringAmount {
			s.steeringInput = -autoMaxSteeringAmount
		}
	case s.keyStates[keyboard.TurnRightKey]:
		s.steeringInput += elapsedSeconds * keyboard.SteeringChangeSpeed
		if s.steeringInput > autoMaxSteeringAmount {
			s.steeringInput = autoMaxSteeringAmount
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
	if (carActualDirection.Length() > 10.0) && (recoverSin.Length() > 0.000001) {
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
			// TODO: Implement ABS

			leftWheelVelocity := dprec.Vec3Dot(
				leftWheelBody.AngularVelocity(),
				leftWheelBody.Rotation().OrientationX(),
			)
			leftWheelAmount := axis.MaxBraking() * s.deceleration * elapsedSeconds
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
