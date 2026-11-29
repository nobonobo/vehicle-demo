package car

import (
	"math"

	"github.com/mokiat/gomath/dprec"
)

// CarInputConfig holds the driving assists that shape how
// the input is applied to the car. The input itself comes
// from an InputSource (see SetInput): the game's inputkit
// layer, which owns the devices and the bindings.
type CarInputConfig struct {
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

// InputSource is the resolved driving input for one step,
// as the game's input layer (internal/game/input) provides
// it: the keyboard, the gamepad and the steering wheel are
// already blended there (whichever device is moved wins for
// that axis). A nil source reads as no input at all.
type InputSource interface {
	// Throttle returns the acceleration input, 0 to 1.
	Throttle() float64
	// Brake returns the deceleration input, 0 to 1.
	Brake() float64
	// Steer returns the steering input, -1 to 1.
	Steer() float64
	// ShiftUp / ShiftDown report the held shift inputs.
	ShiftUp() bool
	ShiftDown() bool
	// Recover reports the held recover input.
	Recover() bool
	// Handbrake returns the side brake input, 0 to 1.
	Handbrake() float64
	// Clutch returns the clutch pedal input, 0 to 1:
	// past the drivetrain's threshold the clutch is open
	// (the engine free-revs and no torque reaches the
	// wheels) until the pedal is released.
	Clutch() float64
	// GearHeld reports the gear (1..n) whose button is
	// currently held, if any (the stick's H-pattern gate:
	// the gearbox follows the lever for as long as a gear
	// button is held, and other gear operations are
	// locked out meanwhile).
	GearHeld() (gear int, held bool)
	// ReverseHeld reports whether the stick's reverse
	// button is currently held. Like a gear gate, it is a
	// level: while held, the gearbox is in reverse, with
	// priority over the sequential shifts.
	ReverseHeld() bool
	// NeutralPressed reports the step on which the last
	// held gear gate (or reverse) was released — the
	// lever returned to neutral, so the gearbox goes to
	// neutral once, on that step only.
	NeutralPressed() bool
}

// CarSystem drives a single car from the resolved input. It is the adapted
// equivalent of rally-mka's preset.CarSystem, without the ECS layer:
// this project has no ECS, so the system holds its car directly.
type CarSystem struct {
	car    *Car
	config CarInputConfig
	input  InputSource

	steeringInput  float64
	steeringAmount float64
	acceleration   float64
	deceleration   float64
	handbrake      float64
	// rearDriveCut disconnects the rear axle from the
	// drivetrain while the handbrake is pulled (see updateCar).
	// rearCutHold counts the seconds since the handbrake was
	// released while the cut is still in effect, as a fallback
	// for ending the cut if the rear wheels never spin back up.
	rearDriveCut bool
	rearCutHold  float64
	// slipLevel is how hard the tires scrubbed in the last
	// updateCar step, 0 to 1, for the slip sound.
	slipLevel float64
	// roadForce holds each wheel's relaxed road-load force
	// (see applyRoadLoad), indexed like groundStates.
	roadForce [8]float64
	// TEMP DEBUG (low-speed slip diagnosis): per-axle
	// slip levels and the chassis yaw rate from the last
	// updateCar step, for the play screen's input log.
	slipAxle [2]float64
	yawRate  float64
	// TEMP DEBUG: the front wheels' actual steer angles
	// (degrees, chassis frame) and lateral tire forces.
	steerDeg [2]float64
	tireForce [2]float64
	// TEMP DEBUG (reverse diagnosis): the clutch input
	// and the per-wheel drive torque of the last
	// updateCar step, for the play screen's spin log.
	debugClutch     float64
	debugDriveTorque float64
	recover   bool
	lightsOn  bool

	// drivetrain is the engine and gearbox between the throttle
	// and the wheels (see Drivetrain). Shifting is edge-triggered:
	// prevShiftUp/prevShiftDown remember the shift inputs of the
	// previous step, so one press steps exactly one gear.
	drivetrain    *Drivetrain
	prevShiftUp   bool
	prevShiftDown bool
}

func NewCarSystem(car *Car, config CarInputConfig) *CarSystem {
	return &CarSystem{
		car:        car,
		config:     config,
		drivetrain: NewDrivetrain(car.EngineParams(), car.GearboxParams()),
	}
}

// SetInput hands the system its input source, the game's
// inputkit provider. Without one the car takes no input.
func (s *CarSystem) SetInput(input InputSource) {
	s.input = input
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

// SlipSoundLevel returns how hard the tires are scrubbing, 0 to
// 1, for the slip sound: the loudest grounded wheel's level from
// the last updateCar step, on the same frictional-power measure
// the tire smoke uses (see slipPowerIntensity), so the sound and
// the smoke agree about what counts as a slide.
func (s *CarSystem) SlipSoundLevel() float64 {
	return s.slipLevel
}

// DebugSlip returns steering, yaw rate, per-axle slip
// levels and the front wheels' steer angles and tire
// forces from the last updateCar step (TEMP DEBUG, for
// the play screen's input log).
func (s *CarSystem) DebugSlip() (steering, yaw, slipFront, slipRear, steerL, steerR, forceL, forceR float64) {
	return s.steeringAmount, s.yawRate, s.slipAxle[0], s.slipAxle[1],
		s.steerDeg[0], s.steerDeg[1], s.tireForce[0], s.tireForce[1]
}

// DebugDrive returns the throttle, the clutch input and
// the per-wheel drive torque of the last step
// (TEMP DEBUG, for the play screen's spin log).
func (s *CarSystem) DebugDrive() (throttle, clutch, driveTorque float64) {
	return s.acceleration, s.debugClutch, s.debugDriveTorque
}

// SteeringTorque returns the front tires' self-aligning
// torque in N·m at the road wheels (see
// Car.SteeringAlignTorque), for the steering wheel's
// force feedback.
func (s *CarSystem) SteeringTorque() float64 {
	return s.car.SteeringAlignTorque()
}

// SteeringDiveFactor returns the suspension-load
// multiplier the last SteeringTorque call applied
// (1.0 = rest load). For the play screen's input log,
// so the dive effect can be tuned against real driving.
func (s *CarSystem) SteeringDiveFactor() float64 {
	return s.car.diveFactor
}

// MaxEngineRPM returns the engine's redline speed in revolutions
// per minute.
func (s *CarSystem) MaxEngineRPM() float64 {
	return s.drivetrain.MaxRPM()
}

// Throttle returns the current acceleration input, 0 to 1,
// from the input source (keyboard and gamepad combined).
func (s *CarSystem) Throttle() float64 {
	return s.acceleration
}

// Brake returns the current deceleration input, 0 to 1.
func (s *CarSystem) Brake() float64 {
	return s.deceleration
}

// ApplyInputParams retunes the steering assists from
// reloaded input params. The response speeds and the
// gamepad setup are applied to the input layer itself (see
// the play screen's reload), not here.
func (s *CarSystem) ApplyInputParams(params InputParams) {
	s.config.RecoverEnabled = params.Keyboard.RecoverEnabled
	s.config.SteeringSpeedLimitEnabled = params.Keyboard.SteeringSpeedLimitEnabled
}

// Reset clears the driving state for a restart: inputs and
// gear return to their play-start values.
func (s *CarSystem) Reset() {
	s.steeringInput = 0
	s.steeringAmount = 0
	s.acceleration = 0
	s.deceleration = 0
	s.handbrake = 0
	s.rearDriveCut = false
	s.rearCutHold = 0
	s.slipLevel = 0
	s.roadForce = [8]float64{}
	s.drivetrain.Reset()
	s.prevShiftUp = false
	s.prevShiftDown = false
	s.recover = false
	s.lightsOn = false
}

func (s *CarSystem) OnFixedUpdate(elapsedSeconds float64) {
	s.updateInput(elapsedSeconds)
	s.updateCar(elapsedSeconds)
}

// updateInput reads this step's resolved input from the
// input source and derives the driving state: the pedals
// and the steering the car will use, the automatic
// counter-steer trim, and the edge-triggered gear shift.
// The keyboard ramps the old system integrated here now
// live in the input layer's bindings, so the values arrive
// ready to use.
func (s *CarSystem) updateInput(elapsedSeconds float64) {
	var shiftUp, shiftDown bool
	if s.input != nil {
		s.acceleration = dprec.Clamp(s.input.Throttle(), 0.0, 1.0)
		s.deceleration = dprec.Clamp(s.input.Brake(), 0.0, 1.0)
		s.steeringInput = s.input.Steer()
		shiftUp = s.input.ShiftUp()
		shiftDown = s.input.ShiftDown()
		s.recover = s.input.Recover()
	} else {
		s.acceleration = 0
		s.deceleration = 0
		s.steeringInput = 0
		s.recover = false
	}

	// The speed-sensitive steering cap (1.0 / (1.0 + 0.05*speed))
	// is off by default: it was removed 2026-11-20 at the user's
	// request, and input.json steeringSpeedLimitEnabled turns it
	// back on. With the cap off, steeringInput clamps to +/-1.0
	// at any speed.
	maxSteeringInput := 1.0
	if s.config.SteeringSpeedLimitEnabled {
		maxSteeringInput = 1.0 / (1.0 + 0.05*s.car.Velocity())
	}
	s.steeringInput = dprec.Clamp(s.steeringInput, -maxSteeringInput, maxSteeringInput)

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
	if s.config.RecoverEnabled && (carActualDirection.Length() > 10.0) && (recoverSin.Length() > 0.000001) {
		recoverAngle = -dprec.Angle(dprec.Sign(recoverSin.Y)) * dprec.Asin(recoverSin.Length())
		recoverAngle = dprec.Clamp(recoverAngle, -maxSteeringAngle, maxSteeringAngle)
	}

	recoverAngle = recoverAngle / 1.5
	// SteeringAmount is kept in the -1..1 range; the actual steering
	// angle is derived from it in updateCar.
	s.steeringAmount = float64(dprec.Clamp(steeringAngle+recoverAngle, -maxSteeringAngle, maxSteeringAngle) / maxSteeringAngle)

	// The stick's pedals and gear buttons: the handbrake
	// level is kept for updateCar. The gear buttons are
	// the H-pattern gates: while one is held, the gearbox
	// follows it (ShiftTo every step — a no-op once the
	// gear matches, so the gear cannot drift away from
	// the lever), and the reverse button is a gate of the
	// same kind. A held gate locks out every other gear
	// operation, the sequential shifts included: direct
	// selection always outranks ShiftUp / ShiftDown.
	//
	gearLocked := false
	if s.input != nil {
		s.debugClutch = dprec.Clamp(s.input.Clutch(), 0.0, 1.0) // TEMP DEBUG
		s.drivetrain.SetClutch(s.debugClutch)
		s.handbrake = dprec.Clamp(s.input.Handbrake(), 0.0, 1.0)
		if gear, held := s.input.GearHeld(); held {
			gearLocked = true
			s.drivetrain.ShiftTo(gear)
		} else if s.input.ReverseHeld() {
			// The reverse button is a gate like the gears:
			// while held, the gearbox follows it into
			// reverse, ahead of the sequential shifts.
			gearLocked = true
			s.drivetrain.ShiftTo(-1)
		} else if s.input.NeutralPressed() {
			// The lever just returned to neutral (the
			// last gate was released): select neutral
			// once, on this step only.
			s.drivetrain.ShiftTo(0)
		}
	} else {
		s.drivetrain.SetClutch(0)
		s.handbrake = 0
	}

	// Gear shifting is edge-triggered: one press of ShiftUp or
	// ShiftDown steps the gearbox one gear (… 2, 1, N, R),
	// replacing the previous level-triggered Drive/Reverse
	// selection. While the stick's gate holds a gear
	// (gearLocked), the edges are tracked but not acted on.
	if shiftUp && !s.prevShiftUp && !gearLocked {
		s.drivetrain.ShiftUp()
	}
	if shiftDown && !s.prevShiftDown && !gearLocked {
		s.drivetrain.ShiftDown()
	}
	s.prevShiftUp = shiftUp
	s.prevShiftDown = shiftDown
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

	// Handbrake disconnect: while the handbrake is pulled, the
	// rear axle is cut from the drivetrain, the way a rally car's
	// handbrake releases the centre differential. The engine then
	// drives the front wheels only, so it no longer fights the
	// handbrake for the rears, and the locked rears no longer drag
	// the driven-spin average (and the engine revs derived from
	// it) down. The cut outlasts the handbrake itself: after the
	// release, the rears rejoin only once the road load has spun
	// them back up near the front wheels' spin (or the car is
	// nearly stopped, or a second has passed, e.g. a rear wheel
	// left hanging in the air), so the stopped rears never halve
	// the average mid-recovery.
	axes := car.Axes()
	if s.handbrake > 0 && len(axes) > 1 {
		s.rearDriveCut = true
		s.rearCutHold = 0
	} else if s.rearDriveCut {
		s.rearCutHold += elapsedSeconds
		front := axes[0]
		rear := axes[len(axes)-1]
		frontSpin := (front.LeftWheel().Velocity() + front.RightWheel().Velocity()) / 2
		rearSpin := (rear.LeftWheel().Velocity() + rear.RightWheel().Velocity()) / 2
		if s.rearCutHold > 1.0 || math.Abs(frontSpin) < 1.0 ||
			math.Abs(rearSpin) >= 0.8*math.Abs(frontSpin) {
			s.rearDriveCut = false
		}
	}

	// Engine drive: the drivetrain turns the throttle and the
	// driven wheels' average spin into a torque per driven wheel
	// (all four wheels are driven, as they were by the direct
	// drive it replaces, minus a rear axle cut by the handbrake).
	// The torque becomes a spin change through the wheel inertia,
	// the same application the direct drive used, with the engine
	// and gearbox in between.
	var spinSum float64
	drivenWheels := 0
	for axisIndex, axis := range axes {
		if s.rearDriveCut && axisIndex == len(axes)-1 {
			continue
		}
		spinSum += axis.LeftWheel().Velocity() + axis.RightWheel().Velocity()
		drivenWheels += 2
	}
	driveTorque := s.drivetrain.DriveTorque(elapsedSeconds, s.acceleration, spinSum/float64(drivenWheels), drivenWheels)
	s.debugDriveTorque = driveTorque // TEMP DEBUG
	// The torque works against the wheels' inertia plus the
	// engine's rotational inertia reflected through the gear
	// ratio, so it spins the wheels up slower in low gears.
	// While the clutch is still slipping (the engagement phase
	// after a shift) the engine is decoupled, so only the
	// wheels' own inertia applies.
	driveInertia := s.drivetrain.EffectiveWheelInertia(car.WheelInertia(), drivenWheels)
	if s.drivetrain.Engaging() || s.drivetrain.ClutchOpen() {
		driveInertia = car.WheelInertia()
	}
	driveDeltaVelocity := driveTorque / driveInertia * elapsedSeconds

	// The wheelbase the Ackermann geometry needs: the
	// distance between the two axles (the steered axle's
	// wheels are aimed around a centre on the other axle's
	// line). Zero when the car has not got exactly two
	// axles, which keeps the plain equal-angle steering.
	wheelbase := 0.0
	if carAxes := car.Axes(); len(carAxes) == 2 {
		wheelbase = math.Abs(carAxes[0].PositionZ() - carAxes[1].PositionZ())
	}

	for axisIndex, axis := range car.Axes() {
		steeringAngle := -axis.MaxSteeringAngle() * dprec.Angle(s.steeringAmount)
		// Ackermann steering: the inner wheel steers more
		// than the outer, so both roll around the same turn
		// centre instead of scrubbing sideways in tight
		// turns (see ackermannSteer). The left wheel sits
		// at +track/2, the right at −track/2.
		leftAngle := ackermannSteer(steeringAngle, wheelbase, axis.TrackWidth()/2)
		rightAngle := ackermannSteer(steeringAngle, wheelbase, -axis.TrackWidth()/2)
		leftQuat := dprec.RotationQuat(leftAngle, dprec.BasisYVec3())
		rightQuat := dprec.RotationQuat(rightAngle, dprec.BasisYVec3())

		axis.LeftWheel().DirectionSolver().SetPrimaryBodyAxis(dprec.QuatVec3Rotation(leftQuat, dprec.BasisXVec3()))
		axis.RightWheel().DirectionSolver().SetPrimaryBodyAxis(dprec.QuatVec3Rotation(rightQuat, dprec.BasisXVec3()))

		// Acceleration: the drivetrain's per-wheel spin change,
		// computed once above (the same for every driven wheel).
		// An axle cut by the handbrake receives none.
		deltaVelocity := driveDeltaVelocity
		if s.rearDriveCut && axisIndex == len(axes)-1 {
			deltaVelocity = 0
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

		// Road-load reaction: the road pushes back on the
		// tires, pulling each grounded wheel's spin toward
		// rolling speed in proportion to its load, and pushes
		// the car with the same force. The reaction works
		// against the same inertia the drive torque does (see
		// applyRoadLoad): a wheel the drivetrain is locked to
		// answers with the drive inertia, a cut axle with the
		// wheel's own inertia only.
		reactionInertia := driveInertia
		if s.rearDriveCut && axisIndex == len(axes)-1 {
			reactionInertia = car.WheelInertia()
		}
		s.applyRoadLoad(axis.LeftWheel(), groundStates[axisIndex*2], reactionInertia, elapsedSeconds, &s.roadForce[axisIndex*2])
		s.applyRoadLoad(axis.RightWheel(), groundStates[axisIndex*2+1], reactionInertia, elapsedSeconds, &s.roadForce[axisIndex*2+1])
	}

	// Handbrake (side brake): the rear axle only, and no ABS
	// intervention — a handbrake is meant to be able to lock
	// the rear wheels, which is what swings the rear around.
	// The application mirrors the service brake's (the spin
	// is pulled towards zero, never past it).
	if s.handbrake > 0 && len(car.Axes()) > 0 {
		axis := car.Axes()[len(car.Axes())-1]
		for _, wheel := range []*Wheel{axis.LeftWheel(), axis.RightWheel()} {
			body := wheel.Body()
			axle := body.Rotation().OrientationX()
			spin := dprec.Vec3Dot(body.AngularVelocity(), axle)
			amount := axis.MaxBraking() * s.handbrake * elapsedSeconds
			if spin < amount {
				amount = spin
			}
			body.SetAngularVelocity(dprec.Vec3Sum(
				body.AngularVelocity(),
				dprec.Vec3Prod(axle, -amount),
			))
		}
	}

	// Slip level for the slip sound: the same frictional-power
	// measure as the tire smoke (slipPowerIntensity), over the
	// grounded wheels; the loudest wheel sets the level.
	s.slipLevel = 0
	s.slipAxle = [2]float64{} // TEMP DEBUG
	{
		forward := dprec.QuatVec3Rotation(chassisBody.Rotation(), dprec.NewVec3(0.0, 0.0, 1.0))
		right := dprec.QuatVec3Rotation(chassisBody.Rotation(), dprec.NewVec3(1.0, 0.0, 0.0))
		up := dprec.QuatVec3Rotation(chassisBody.Rotation(), dprec.NewVec3(0.0, 1.0, 0.0))
		s.yawRate = dprec.Vec3Dot(chassisBody.AngularVelocity(), up) // TEMP DEBUG
		// TEMP DEBUG: front wheels' actual steer angles
		// and lateral forces.
		if axes := car.Axes(); len(axes) > 0 {
			front := axes[0]
			for side, wheel := range []*Wheel{front.LeftWheel(), front.RightWheel()} {
				axleW := wheel.Body().Rotation().OrientationX()
				fw := dprec.Vec3Cross(axleW, up)
				s.steerDeg[side] = math.Atan2(dprec.Vec3Dot(fw, right), dprec.Vec3Dot(fw, forward)) * 180 / math.Pi
				s.tireForce[side] = front.tireSolvers[side].Force()
			}
		}
		for axisIndex, axis := range car.Axes() {
			for side, wheel := range []*Wheel{axis.LeftWheel(), axis.RightWheel()} {
				if !groundStates[axisIndex*2+side].Contact {
					continue
				}
				level := slipPowerIntensity(wheelSlipPower(wheel, axis.tireSolvers[side], car))
				if level > s.slipLevel {
					s.slipLevel = level
				}
				if axisIndex < len(s.slipAxle) { // TEMP DEBUG
					if level > s.slipAxle[axisIndex] {
						s.slipAxle[axisIndex] = level
					}
				}
			}
		}
	}
}

// roadLoadRelaxSeconds is the lag over which the road-load
// force builds towards its target (see applyRoadLoad).
const roadLoadRelaxSeconds = 0.08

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
//
// The reaction torque works against the given inertia: the
// same effective inertia the drive torque is applied through
// for a wheel the drivetrain is locked to (the wheel plus the
// engine's inertia reflected through the gear ratio), or the
// wheel's own inertia for a decoupled wheel (clutch open or
// slipping, neutral, a cut axle). Dividing the reaction by
// the wheel's inertia alone while the drive divides by the
// effective inertia would cap the force that can reach the
// road far below the friction limit in low gears: the wheel
// would find its equilibrium slip where the small reaction
// balances the drive, and most of the engine's torque would
// go into holding that slip instead of pushing the car.
//
// The applied force relaxes towards its target over
// roadLoadRelaxSeconds instead of snapping to it (a real
// tire's force also builds over a rolling distance). The
// snap fed a ~2.5 Hz shimmy at full steering lock, where
// the steered wheels' rolling directions point largely
// sideways and their reaction pushes the chassis laterally
// through the suspension: the lag takes the gain out of
// that loop at the shimmy frequency while leaving the
// steady force — and so the launch feel and the driven
// wheels' steady slip error — unchanged.
func (s *CarSystem) applyRoadLoad(wheel *Wheel, ground WheelGroundState, inertia float64, elapsedSeconds float64, forceState *float64) {
	wheels := s.car.params.Wheels
	stiffness := wheels.RoadLoadStiffness
	if stiffness <= 0 || !ground.Contact || ground.LoadFactor <= 0 {
		*forceState = 0
		return
	}
	body := wheel.Body()
	axle := body.Rotation().OrientationX()
	// Rolling direction: the axle crossed with world up, the
	// same convention as the lateral tire model.
	forward := dprec.Vec3Cross(axle, dprec.BasisYVec3())
	if dprec.Vec3Dot(forward, forward) < 1e-6 {
		*forceState = 0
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
	blend := elapsedSeconds / roadLoadRelaxSeconds
	if blend > 1 {
		blend = 1
	}
	*forceState += (force - *forceState) * blend
	force = *forceState
	deltaSpin := -force * wheels.Radius / inertia * elapsedSeconds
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
