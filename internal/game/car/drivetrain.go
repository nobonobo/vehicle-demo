package car

import (
	"math"
	"strconv"
)

// Drivetrain is the engine and gearbox between the throttle input
// and the driven wheels. It replaces the original direct drive, in
// which the throttle simply spun the wheels up at a fixed rate:
// now the throttle opens an engine whose torque follows the
// configured torque/RPM curve, and the torque reaches the wheels
// multiplied by the current gear ratio and the final drive ratio.
//
// Gears are numbered -1 (reverse), 0 (neutral) and 1..n (forward,
// n = len(GearboxParams.GearRatios)). Shifting is sequential, one
// gear per ShiftUp/ShiftDown call, and cuts the drive torque for
// GearboxParams.ShiftTime seconds, the way a clutch does.
//
// The engine speed is derived from the driven wheels' spin through
// the total ratio (a rigid drivetrain, no clutch or torque
// converter simulation). Below idle speed the clutch is assumed to
// slip: the revs stay at idle and the engine still delivers its
// idle-speed torque, so the car can pull away from a standstill.
// While the clutch pedal is held down the drivetrain is treated
// exactly as in neutral — the engine is decoupled, the total ratio
// reads zero and a gear selection readies the engagement the way
// leaving neutral does — except that the selected gear itself (and
// its display) does not change. While the engine is disconnected
// (neutral, or mid-shift with the
// clutch open) the revs are integrated freely instead: the net
// engine torque accelerates the engine's own rotational inertia
// (EngineParams.Inertia), so blips rise and revs fall at the rate
// the inertia dictates. When a shift lands, the clutch engages
// over a short phase that pulls the revs onto the new gear's
// wheel-dictated speed against the same inertia, instead of
// snapping them there instantly. The same inertia reflects through the
// total ratio into the wheels (J * ratio^2), so in low gears the
// drive torque works against noticeably more inertia than the
// wheels alone have; see EffectiveWheelInertia. All four wheels
// are driven, as they were by the direct drive.
type Drivetrain struct {
	engine  EngineParams
	gearbox GearboxParams

	gear       int
	rpm        float64
	shiftTimer float64
	engaging   bool
	engageTime float64

	// The clutch pedal (see SetClutch): while it is held
	// past the open threshold the engine is decoupled, as
	// in neutral.
	clutch     float64
	clutchOpen bool
}

// NewDrivetrain returns a drivetrain in first gear at idle speed.
func NewDrivetrain(engine EngineParams, gearbox GearboxParams) *Drivetrain {
	d := &Drivetrain{
		engine:  engine,
		gearbox: gearbox,
	}
	d.Reset()
	return d
}

// ApplyParams retunes the engine and gearbox from reloaded vehicle
// params. The current gear is clamped into the range the new gear
// set offers.
func (d *Drivetrain) ApplyParams(engine EngineParams, gearbox GearboxParams) {
	d.engine = engine
	d.gearbox = gearbox
	if d.gear > len(gearbox.GearRatios) {
		d.gear = len(gearbox.GearRatios)
	}
	if d.gear < -1 {
		d.gear = -1
	}
}

// Reset returns to first gear at idle speed, with no shift in
// progress.
func (d *Drivetrain) Reset() {
	// The drivetrain starts in neutral: the driver picks a
	// gear (or reverse) before the car can move.
	d.gear = 0
	d.rpm = d.engine.IdleRPM
	d.shiftTimer = 0
	d.engaging = false
	d.engageTime = 0
	d.clutch = 0
	d.clutchOpen = false
}

// Gear returns the current gear: -1 reverse, 0 neutral, 1..n
// forward.
func (d *Drivetrain) Gear() int {
	return d.gear
}

// GearLabel returns the gear as a driver would read it: "R", "N"
// or the forward gear number.
func (d *Drivetrain) GearLabel() string {
	switch {
	case d.gear < 0:
		return "R"
	case d.gear == 0:
		return "N"
	default:
		return strconv.Itoa(d.gear)
	}
}

// RPM returns the current engine speed in revolutions per minute.
func (d *Drivetrain) RPM() float64 {
	return d.rpm
}

// MaxRPM returns the engine's redline speed in revolutions per
// minute, from the current engine params.
func (d *Drivetrain) MaxRPM() float64 {
	return d.engine.MaxRPM
}

// Engaging reports whether the clutch is in its post-shift
// engagement phase (slipping, not yet locked). While it slips,
// the transmitted torque works against the wheels' own inertia
// only: the engine's inertia is decoupled.
func (d *Drivetrain) Engaging() bool {
	return d.engaging
}

// ShiftUp steps one gear up (R -> N -> 1 -> 2 ...), stopping at
// the top gear. A shift that changes the gear cuts the drive
// torque for the configured shift time, except out of neutral:
// leaving neutral there is no gear pair to synchronize, so the
// clutch engagement starts at once and a launch is not held up
// by the cut.
func (d *Drivetrain) ShiftUp() {
	if d.gear < len(d.gearbox.GearRatios) {
		fromNeutral := d.gear == 0 || d.clutchOpen
		d.gear++
		d.shiftTimer = d.gearbox.ShiftTime
		if fromNeutral {
			d.shiftTimer = 0
			d.engaging = true
			d.engageTime = 0
		}
	}
}

// ShiftDown steps one gear down, stopping at reverse. Leaving
// neutral (into reverse) starts the engagement at once, as in
// ShiftUp.
func (d *Drivetrain) ShiftDown() {
	if d.gear > -1 {
		fromNeutral := d.gear == 0 || d.clutchOpen
		d.gear--
		d.shiftTimer = d.gearbox.ShiftTime
		if fromNeutral {
			d.shiftTimer = 0
			d.engaging = true
			d.engageTime = 0
		}
	}
}

// ShiftTo selects a gear directly (an H-pattern gate, or the
// reverse toggle): -1 reverse, 0 neutral, 1..n forward,
// clamped to the gears the gearbox offers. Selecting the
// current gear does nothing. A change behaves like a
// sequential shift to that gear: the drive torque is cut for
// the shift time and the clutch then engages, except out of
// neutral, where the engagement starts at once (see ShiftUp).
func (d *Drivetrain) ShiftTo(gear int) {
	if gear < -1 {
		gear = -1
	}
	if gear > len(d.gearbox.GearRatios) {
		gear = len(d.gearbox.GearRatios)
	}
	if gear == d.gear {
		return
	}
	fromNeutral := d.gear == 0 || d.clutchOpen
	d.gear = gear
	d.engaging = false
	d.shiftTimer = d.gearbox.ShiftTime
	if fromNeutral && gear != 0 {
		d.shiftTimer = 0
		d.engaging = true
		d.engageTime = 0
	}
}

// clutchFullOpen is the pedal travel at which the clutch
// counts as fully open (decoupled). Between released and
// there, the clutch slips with a capacity that shrinks as
// the pedal goes down — the bite the driver can hold —
// reaching zero at clutchFullOpen, where the drivetrain is
// treated exactly as in neutral.
const clutchFullOpen = 0.85

// SetClutch sets the clutch pedal position, 0 (released) to
// 1 (fully pressed). Past clutchFullOpen the drivetrain is
// treated exactly as in neutral (the engine is decoupled:
// DriveTorque free-revs and returns no torque, and
// TotalRatio reads zero), except that the selected gear —
// and its display — stays as it is. Partway down, the
// clutch slips with a pedal-metered capacity (see
// DriveTorque's half-clutch branch), so the driver can
// hold the bite point. Releasing the pedal fully in gear
// starts the engagement phase, like letting the clutch out
// after a shift, so the revs settle through the clutch
// instead of snapping onto the wheels.
func (d *Drivetrain) SetClutch(amount float64) {
	if amount < 0 {
		amount = 0
	}
	if amount > 1 {
		amount = 1
	}
	wasOpen := d.clutchOpen
	d.clutch = amount
	d.clutchOpen = amount >= clutchFullOpen
	if wasOpen && !d.clutchOpen && d.gear != 0 && d.shiftTimer <= 0 {
		d.engaging = true
		d.engageTime = 0
	}
}

// ClutchOpen reports whether the clutch pedal is currently
// decoupling the engine.
func (d *Drivetrain) ClutchOpen() bool {
	return d.clutchOpen
}

// TotalRatio is the overall reduction between the engine and the
// wheels in the current gear: the gear ratio times the final
// drive ratio. It is 0 in neutral — and while the clutch pedal is
// held down, when the drivetrain is treated as in neutral.
func (d *Drivetrain) TotalRatio() float64 {
	if d.clutchOpen {
		return 0
	}
	switch {
	case d.gear > 0:
		return d.gearbox.GearRatios[d.gear-1] * d.gearbox.FinalDriveRatio
	case d.gear < 0:
		return d.gearbox.ReverseRatio * d.gearbox.FinalDriveRatio
	default:
		return 0
	}
}

// TorqueAt returns the engine's full-throttle torque in Nm at the
// given speed, linearly interpolated over the configured torque
// curve and clamped to the end points outside it.
func (d *Drivetrain) TorqueAt(rpm float64) float64 {
	curve := d.engine.TorqueCurve
	if len(curve) == 0 {
		return 0
	}
	if rpm <= curve[0][0] {
		return curve[0][1]
	}
	for i := 1; i < len(curve); i++ {
		if rpm <= curve[i][0] {
			prev, next := curve[i-1], curve[i]
			if next[0] <= prev[0] {
				return next[1]
			}
			fraction := (rpm - prev[0]) / (next[0] - prev[0])
			return prev[1] + fraction*(next[1]-prev[1])
		}
	}
	return curve[len(curve)-1][1]
}

// DriveTorque advances the drivetrain by one step and returns the
// drive torque in Nm to apply to each driven wheel (signed:
// negative drives the wheels backwards). drivenSpin is the driven
// wheels' average spin in rad/s (signed, positive forwards) and
// drivenWheels is how many wheels share the engine torque.
//
// The engine speed is updated as a side effect; read it back with
// RPM. During a shift, and in neutral, the returned torque is 0
// and the revs are integrated against the engine's rotational
// inertia instead of following the wheels. When a shift lands in
// a gear, the clutch then engages over a short phase (see
// engageStep) that pulls the revs onto the new gear's speed at
// the rate the inertia allows, transmitting its clutch torque
// to the wheels while it slips. With the throttle closed the
// engine brakes: a negative
// torque that grows with the revs above idle. Past MaxRPM the
// limiter cuts the drive and only the braking remains.
func (d *Drivetrain) DriveTorque(elapsedSeconds, throttle, drivenSpin float64, drivenWheels int) float64 {
	if d.shiftTimer > 0 {
		d.shiftTimer = math.Max(0, d.shiftTimer-elapsedSeconds)
		if d.shiftTimer > 0 {
			// Shift in progress: the clutch is open, so the
			// engine free-revs on its own inertia and no torque
			// reaches the wheels.
			d.freeRev(elapsedSeconds, throttle)
			return 0
		}
		// The shift just completed: the clutch now engages
		// onto the new gear.
		if d.gear != 0 {
			d.engaging = true
			d.engageTime = 0
		}
	}

	if d.clutchOpen {
		// The pedal is down: the engine is decoupled and
		// free-revs on its own inertia, whatever gear is
		// selected. An engagement in progress waits here:
		// it resumes when the pedal comes back up.
		d.freeRev(elapsedSeconds, throttle)
		return 0
	}

	if d.gear == 0 {
		// Neutral: disconnected, free-revving on inertia.
		d.freeRev(elapsedSeconds, throttle)
		return 0
	}

	if d.clutch > 0 {
		// Half-clutch: the pedal meters how much torque
		// the clutch can transmit, so holding it partway
		// holds the slip — the engine is pulled toward
		// the wheels through a capacity that shrinks as
		// the pedal goes down, and what gets through
		// drives the car.
		capacity := d.peakTorque() * 1.5 * (1 - d.clutch/clutchFullOpen)
		clutch := d.slipStep(elapsedSeconds, throttle, drivenSpin, capacity)
		if drivenWheels <= 0 {
			return 0
		}
		direction := 1.0
		if d.gear < 0 {
			direction = -1.0
		}
		return -direction * clutch * d.TotalRatio() / float64(drivenWheels)
	}

	if d.engaging {
		locked, clutch := d.engageStep(elapsedSeconds, throttle, drivenSpin)
		if !locked {
			// The slipping clutch transmits its torque to the
			// wheels (the reaction to the torque it applies to
			// the engine), so a launch from a revved standstill
			// pushes the car while the revs settle, instead of
			// throwing the revs away.
			if drivenWheels <= 0 {
				return 0
			}
			direction := 1.0
			if d.gear < 0 {
				direction = -1.0
			}
			return -direction * clutch * d.TotalRatio() / float64(drivenWheels)
		}
		d.engaging = false
	}

	ratio := d.TotalRatio()
	direction := 1.0
	if d.gear < 0 {
		direction = -1.0
	}

	// Rigid drivetrain: the revs follow the wheels through the
	// total ratio, except that the clutch slips below idle, so
	// the revs never drop under it while in gear.
	derived := math.Abs(drivenSpin) * ratio * 60.0 / (2.0 * math.Pi)
	d.rpm = math.Max(d.engine.IdleRPM, derived)

	if drivenWheels <= 0 {
		return 0
	}

	var engineTorque float64
	switch {
	case d.rpm >= d.engine.MaxRPM:
		// Rev limiter: no drive past the redline, full engine
		// braking instead.
		engineTorque = -d.engine.EngineBraking
	case throttle > 0:
		engineTorque = d.TorqueAt(d.rpm) * throttle
	default:
		// Closed throttle: engine braking, scaling with the
		// revs above idle.
		engineTorque = -d.engine.EngineBraking * d.brakingFraction()
	}
	return direction * engineTorque * ratio / float64(drivenWheels)
}

// brakingFraction is where the current revs sit between idle and
// the redline, clamped to [0, 1]: the engine's internal losses
// (and its braking torque with the throttle closed) scale with
// it.
func (d *Drivetrain) brakingFraction() float64 {
	span := d.engine.MaxRPM - d.engine.IdleRPM
	if span <= 0 {
		return 0
	}
	return math.Min(1, math.Max(0, (d.rpm-d.engine.IdleRPM)/span))
}

// freeRev advances the disconnected engine by one step: the net
// torque (the torque curve scaled by the throttle, minus the
// internal losses) accelerates the engine's rotational inertia.
// The revs are clamped to [idle, a small overshoot past the
// redline]; at the redline the limiter leaves only the losses,
// so a held throttle bounces off it.
func (d *Drivetrain) freeRev(elapsedSeconds, throttle float64) {
	var net float64
	if d.rpm >= d.engine.MaxRPM {
		net = -d.engine.EngineBraking
	} else {
		net = d.TorqueAt(d.rpm)*throttle - d.engine.EngineBraking*d.brakingFraction()
	}
	inertia := math.Max(d.engine.Inertia, 0.01)
	d.rpm += net / inertia * elapsedSeconds * 60.0 / (2.0 * math.Pi)
	d.rpm = math.Min(math.Max(d.rpm, d.engine.IdleRPM), d.engine.MaxRPM*1.05)
}

// engageLockBand is the engine-to-wheel speed gap in rad/s
// (about 286 rpm) within which the engaging clutch counts as
// locked: inside it the clutch torque is proportional to the
// gap and no longer saturated, so the remaining difference is
// snapped away.
const engageLockBand = 30.0

// peakTorque returns the highest torque on the configured curve.
func (d *Drivetrain) peakTorque() float64 {
	peak := 0.0
	for _, point := range d.engine.TorqueCurve {
		if point[1] > peak {
			peak = point[1]
		}
	}
	return peak
}

// engageStep advances the clutch engagement after a shift by one
// step and reports whether the clutch is fully locked, together
// with the clutch torque it applied to the engine (so the caller
// can transmit the reaction to the wheels). The clutch pulls
// the engine speed towards the speed the wheels dictate through
// the new gear, transmitting at most a capacity torque (half
// again the curve's peak); the engine answers with its
// rotational inertia, so a heavier engine takes longer to
// settle onto the new gear, and a throttle blip on a downshift
// (rev matching) speeds the settling up because the engine's own
// net torque still applies. Engagement is forced after a
// second, in case the target speed keeps running away.
func (d *Drivetrain) engageStep(elapsedSeconds, throttle, drivenSpin float64) (bool, float64) {
	ratio := d.TotalRatio()
	target := math.Max(d.engine.IdleRPM, math.Abs(drivenSpin)*ratio*60.0/(2.0*math.Pi))
	d.engageTime += elapsedSeconds

	omega := d.rpm * 2.0 * math.Pi / 60.0
	targetOmega := target * 2.0 * math.Pi / 60.0
	delta := targetOmega - omega
	if math.Abs(delta) <= engageLockBand || d.engageTime > 1.0 {
		d.rpm = target
		return true, 0
	}

	capacity := d.peakTorque() * 1.5
	clutch := math.Min(math.Max(delta*capacity/engageLockBand, -capacity), capacity)
	var net float64
	if d.rpm >= d.engine.MaxRPM {
		net = -d.engine.EngineBraking
	} else {
		net = d.TorqueAt(d.rpm)*throttle - d.engine.EngineBraking*d.brakingFraction()
	}
	inertia := math.Max(d.engine.Inertia, 0.01)
	step := (net + clutch) / inertia * elapsedSeconds
	// Never overshoot the target when moving towards it: the
	// clutch cannot push the engine past the speed it is
	// engaging with.
	if (delta > 0 && step > delta) || (delta < 0 && step < delta) {
		step = delta
	}
	omega += step
	d.rpm = omega * 60.0 / (2.0 * math.Pi)
	d.rpm = math.Min(math.Max(d.rpm, d.engine.IdleRPM), d.engine.MaxRPM*1.05)
	return math.Abs(targetOmega-omega) <= engageLockBand, clutch
}

// slipStep advances one step of pedal-metered slipping: the
// same engagement physics as engageStep, but the capacity
// comes from the pedal position and there is no forced
// lock — holding the pedal holds the slip. It returns the
// torque the clutch applies to the engine; the reaction to
// it is what drives the wheels.
func (d *Drivetrain) slipStep(elapsedSeconds, throttle, drivenSpin, capacity float64) float64 {
	ratio := d.TotalRatio()
	target := math.Max(d.engine.IdleRPM, math.Abs(drivenSpin)*ratio*60.0/(2.0*math.Pi))

	omega := d.rpm * 2.0 * math.Pi / 60.0
	targetOmega := target * 2.0 * math.Pi / 60.0
	delta := targetOmega - omega
	clutch := math.Min(math.Max(delta*capacity/engageLockBand, -capacity), capacity)
	var net float64
	if d.rpm >= d.engine.MaxRPM {
		net = -d.engine.EngineBraking
	} else {
		net = d.TorqueAt(d.rpm)*throttle - d.engine.EngineBraking*d.brakingFraction()
	}
	inertia := math.Max(d.engine.Inertia, 0.01)
	step := (net + clutch) / inertia * elapsedSeconds
	// Never overshoot the target when moving towards it.
	if (delta > 0 && step > delta) || (delta < 0 && step < delta) {
		step = delta
	}
	omega += step
	d.rpm = omega * 60.0 / (2.0 * math.Pi)
	d.rpm = math.Min(math.Max(d.rpm, d.engine.IdleRPM), d.engine.MaxRPM*1.05)
	return clutch
}

// EffectiveWheelInertia returns the inertia in kg·m² that the
// drive torque works against at each driven wheel: the wheel's
// own inertia plus the engine's rotational inertia reflected
// through the total gear ratio (J * ratio^2), shared over the
// driven wheels. In neutral the engine is disconnected and only
// the wheel inertia remains.
func (d *Drivetrain) EffectiveWheelInertia(wheelInertia float64, drivenWheels int) float64 {
	if drivenWheels <= 0 {
		return wheelInertia
	}
	ratio := d.TotalRatio()
	return wheelInertia + d.engine.Inertia*ratio*ratio/float64(drivenWheels)
}
