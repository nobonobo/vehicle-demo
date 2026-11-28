package car

import (
	"math"
	"testing"
)

func testDrivetrain() *Drivetrain {
	params := DefaultVehicleParams()
	d := NewDrivetrain(params.Engine, params.Gearbox)
	// Production starts in neutral; most tests exercise
	// in-gear behaviour, so start them in first, engaged
	// (the state the old default produced).
	d.gear = 1
	return d
}

// spinForRPM converts an engine speed in the drivetrain's current
// gear back to the driven wheels' spin in rad/s.
func spinForRPM(d *Drivetrain, rpm float64) float64 {
	return rpm / d.TotalRatio() * 2.0 * math.Pi / 60.0
}

func TestTorqueCurve(t *testing.T) {
	d := testDrivetrain()
	t.Run("at a curve point", func(t *testing.T) {
		if got := d.TorqueAt(4500); math.Abs(got-205) > 1e-9 {
			t.Errorf("got %v, want 205", got)
		}
	})
	t.Run("interpolated between points", func(t *testing.T) {
		// Halfway between 2500 rpm / 185 Nm and 3500 rpm / 198 Nm.
		if got := d.TorqueAt(3000); math.Abs(got-191.5) > 1e-9 {
			t.Errorf("got %v, want 191.5", got)
		}
	})
	t.Run("clamped below the first point", func(t *testing.T) {
		if got := d.TorqueAt(0); math.Abs(got-125) > 1e-9 {
			t.Errorf("got %v, want 125", got)
		}
	})
	t.Run("clamped above the last point", func(t *testing.T) {
		if got := d.TorqueAt(9000); math.Abs(got-168) > 1e-9 {
			t.Errorf("got %v, want 168", got)
		}
	})
}

func TestShifting(t *testing.T) {
	d := testDrivetrain()
	if d.Gear() != 1 {
		t.Fatalf("starts in gear %d, want 1", d.Gear())
	}
	for want := 2; want <= 7; want++ {
		d.ShiftUp()
		if d.Gear() != want {
			t.Fatalf("after shift up: gear %d, want %d", d.Gear(), want)
		}
	}
	d.ShiftUp()
	if d.Gear() != 7 {
		t.Errorf("top gear: gear %d, want 7 (no 8th gear)", d.Gear())
	}
	for _, want := range []int{6, 5, 4, 3, 2, 1, 0, -1} {
		d.ShiftDown()
		if d.Gear() != want {
			t.Fatalf("after shift down: gear %d, want %d", d.Gear(), want)
		}
	}
	d.ShiftDown()
	if d.Gear() != -1 {
		t.Errorf("bottom gear: gear %d, want -1 (reverse)", d.Gear())
	}
	if d.GearLabel() != "R" {
		t.Errorf("label %q, want R", d.GearLabel())
	}
}

func TestDriveTorqueLaunch(t *testing.T) {
	d := testDrivetrain()
	// Standstill, full throttle, first gear: the clutch slips at
	// idle, so the torque is the curve's idle point (125 Nm)
	// times the total ratio (4.0 * 3.9), shared over 4 driven
	// wheels.
	got := d.DriveTorque(0.016, 1.0, 0, 4)
	want := 125.0 * (4.0 * 3.9) / 4.0
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("got %v, want %v", got, want)
	}
	if d.RPM() != 900 {
		t.Errorf("rpm %v, want idle 900", d.RPM())
	}
}

func TestDriveTorqueFollowsWheels(t *testing.T) {
	d := testDrivetrain()
	// Wheels spinning for 4000 rpm in first gear: the revs follow
	// and the torque is the curve peak, again over the total ratio.
	got := d.DriveTorque(0.016, 1.0, spinForRPM(d, 4000), 4)
	want := 201.5 * (4.0 * 3.9) / 4.0
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("got %v, want %v", got, want)
	}
	if math.Abs(d.RPM()-4000) > 1e-6 {
		t.Errorf("rpm %v, want 4000", d.RPM())
	}
}

func TestDriveTorqueNeutral(t *testing.T) {
	d := testDrivetrain()
	d.ShiftDown() // 1 -> N; also starts a shift, let it finish.
	d.DriveTorque(1.0, 0, 0, 4)
	if got := d.DriveTorque(0.1, 1.0, 0, 4); got != 0 {
		t.Errorf("neutral torque %v, want 0", got)
	}
	if d.RPM() <= 900 {
		t.Errorf("neutral full throttle: rpm %v, want above idle (free rev)", d.RPM())
	}
}

func TestDriveTorqueShiftCut(t *testing.T) {
	d := testDrivetrain()
	spin := spinForRPM(d, 3000)
	d.ShiftUp() // 1 -> 2, cuts the torque for ShiftTime (0.15 s).
	if got := d.DriveTorque(0.05, 1.0, spin, 4); got != 0 {
		t.Errorf("during shift: torque %v, want 0", got)
	}
	if got := d.DriveTorque(0.2, 1.0, spin, 4); got <= 0 {
		t.Errorf("after shift: torque %v, want positive", got)
	}
}

func TestDriveTorqueRevLimiter(t *testing.T) {
	d := testDrivetrain()
	// Wheels spinning past the redline in first gear: no drive
	// torque even at full throttle, only engine braking.
	if got := d.DriveTorque(0.016, 1.0, spinForRPM(d, 7000), 4); got > 0 {
		t.Errorf("past redline: torque %v, want <= 0", got)
	}
}

func TestDriveTorqueEngineBraking(t *testing.T) {
	d := testDrivetrain()
	// Closed throttle at 3000 rpm in first gear: braking torque
	// is EngineBraking scaled by the revs above idle.
	got := d.DriveTorque(0.016, 0.0, spinForRPM(d, 3000), 4)
	want := -50.0 * (3000.0 - 900.0) / (6500.0 - 900.0) * (4.0 * 3.9) / 4.0
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDriveTorqueReverse(t *testing.T) {
	d := testDrivetrain()
	d.ShiftDown()               // 1 -> N
	d.ShiftDown()               // N -> R
	d.DriveTorque(1.0, 0, 0, 4) // let the shift finish
	// Standstill, full throttle: negative torque through the
	// reverse total ratio (3.3 * 3.9).
	got := d.DriveTorque(0.016, 1.0, 0, 4)
	want := -125.0 * (3.3 * 3.9) / 4.0
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("got %v, want %v", got, want)
	}
}

// The default gearbox is a seven-speed (R, N, 1-7): the label
// follows to the top gear, drive torque in 7th uses the 7th
// ratio, and the params validation accepts the seven ratios.
func TestDrivetrainSevenGears(t *testing.T) {
	d := testDrivetrain()
	for range 6 {
		d.ShiftUp()
	}
	if d.Gear() != 7 || d.GearLabel() != "7" {
		t.Fatalf("gear %d (%q), want 7", d.Gear(), d.GearLabel())
	}
	// Burn off the shift timer, then measure: at a standstill
	// the revs clamp to idle, so the torque is the curve's idle
	// point through the 7th total ratio.
	d.DriveTorque(0.2, 0, 0, 4)
	got := d.DriveTorque(0.016, 1, 0, 4)
	want := 125.0 * (0.65 * 3.9) / 4.0
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("7th gear torque %v, want %v", got, want)
	}
	if err := DefaultVehicleParams().Validate(); err != nil {
		t.Errorf("default 7-speed params rejected: %v", err)
	}
}

// The top gear follows the number of ratios: a five-ratio
// gearbox tops out at 5th, and applying five-ratio params to a
// drivetrain sitting in 7th clamps the gear down to 5th.
func TestDrivetrainTopGearFollowsRatioCount(t *testing.T) {
	params := DefaultVehicleParams()
	params.Gearbox.GearRatios = []float64{3.2, 2.2, 1.6, 1.2, 0.95}
	d := NewDrivetrain(params.Engine, params.Gearbox)
	for range 10 {
		d.ShiftUp()
	}
	if d.Gear() != 5 || d.GearLabel() != "5" {
		t.Fatalf("gear %d (%q), want top gear 5 for five ratios", d.Gear(), d.GearLabel())
	}

	seven := testDrivetrain()
	for range 6 {
		seven.ShiftUp()
	}
	if seven.Gear() != 7 {
		t.Fatalf("gear %d, want 7 before the clamp", seven.Gear())
	}
	seven.ApplyParams(params.Engine, params.Gearbox)
	if seven.Gear() != 5 {
		t.Errorf("after applying five-ratio params: gear %d, want clamped to 5", seven.Gear())
	}
}

// The engine's rotational inertia reflects through the total
// ratio into the wheels: in first gear each driven wheel works
// against its own inertia plus J * ratio^2 shared over the
// wheels; in neutral the engine is disconnected and adds nothing.
func TestEffectiveWheelInertia(t *testing.T) {
	d := testDrivetrain()
	got := d.EffectiveWheelInertia(0.9, 4)
	want := 0.9 + 0.15*(4.0*3.9)*(4.0*3.9)/4.0
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("first gear: got %v, want %v", got, want)
	}
	d.ShiftDown() // N
	if got := d.EffectiveWheelInertia(0.9, 4); got != 0.9 {
		t.Errorf("neutral: got %v, want 0.9 (wheel only)", got)
	}
	for range 7 {
		d.ShiftUp()
	}
	got = d.EffectiveWheelInertia(0.9, 4)
	want = 0.9 + 0.15*(0.65*3.9)*(0.65*3.9)/4.0
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("seventh gear: got %v, want %v", got, want)
	}
}

// In neutral the revs integrate against the engine's rotational
// inertia: a four times heavier engine revs up about four times
// slower from idle at full throttle.
func TestFreeRevInertia(t *testing.T) {
	revRise := func(inertia float64) float64 {
		params := DefaultVehicleParams()
		params.Engine.Inertia = inertia
		d := NewDrivetrain(params.Engine, params.Gearbox)
		// (starts in neutral)
		for range 10 {
			d.DriveTorque(0.01, 1.0, 0, 4)
		}
		return d.RPM()
	}
	light := revRise(0.06)
	heavy := revRise(0.24)
	if light <= 900 || heavy <= 900 {
		t.Fatalf("revs did not rise: light %v, heavy %v", light, heavy)
	}
	if heavy-900 > (light-900)*0.5 {
		t.Errorf("heavy engine rose too fast: light %v, heavy %v", light, heavy)
	}
}

// With the throttle closed, a disconnected engine's revs fall
// back towards idle at the inertia's rate — including mid-shift,
// where the revs no longer snap to the new gear's wheel speed.
func TestFreeRevDecay(t *testing.T) {
	params := DefaultVehicleParams()
	d := NewDrivetrain(params.Engine, params.Gearbox)
	// (starts in neutral)
	d.rpm = 4000
	for range 10 {
		d.DriveTorque(0.016, 0, 0, 4)
	}
	if d.RPM() >= 4000 || d.RPM() <= 900 {
		t.Errorf("neutral decay: rpm %v, want between idle and 4000", d.RPM())
	}

	engaged := testDrivetrain()
	engaged.DriveTorque(0.016, 0, spinForRPM(engaged, 3000), 4)
	engaged.ShiftUp() // 1 -> 2, clutch open for 0.15 s
	if got := engaged.DriveTorque(0.1, 0, 0, 4); got != 0 {
		t.Errorf("during shift: torque %v, want 0", got)
	}
	if engaged.RPM() >= 3000 || engaged.RPM() <= 2500 {
		t.Errorf("shift rev fall: rpm %v, want a gentle fall from 3000 (not the rigid snap to ~2344)", engaged.RPM())
	}
}

// After a shift, the clutch engagement pulls the revs onto the
// new gear's speed against the engine's rotational inertia: no
// instant snap, no drive torque while it settles, and a heavier
// engine settles slower than a lighter one.
func TestShiftEngagementInertia(t *testing.T) {
	run := func(inertia float64) (gapAfter8 float64, stepsToLock int, firstTorque float64) {
		params := DefaultVehicleParams()
		params.Engine.Inertia = inertia
		d := NewDrivetrain(params.Engine, params.Gearbox)
		d.gear = 1 // start engaged in 1st, as the old default did
		spin := spinForRPM(d, 4500)
		d.DriveTorque(0.016, 0, spin, 4) // engaged at 4500 in 1st
		d.ShiftUp()                      // 1 -> 2
		target := math.Abs(spin) * d.TotalRatio() * 60.0 / (2.0 * math.Pi)
		for range 10 { // ride out the 0.15 s shift cut
			d.DriveTorque(0.016, 0, spin, 4)
		}
		stepsToLock = -1
		for i := 1; i <= 200; i++ {
			got := d.DriveTorque(0.016, 0, spin, 4)
			if i == 1 {
				firstTorque = got
			}
			if i == 8 {
				gapAfter8 = d.RPM() - target
			}
			if stepsToLock < 0 && math.Abs(d.RPM()-target) < 1 {
				stepsToLock = i
			}
		}
		return gapAfter8, stepsToLock, firstTorque
	}

	lightGap, lightSteps, lightTorque := run(0.15)
	heavyGap, heavySteps, heavyTorque := run(0.6)
	if lightTorque <= 0 || heavyTorque <= 0 {
		t.Errorf("during engagement: torque %v / %v, want the clutch's transmitted torque (positive)", lightTorque, heavyTorque)
	}
	if lightSteps < 0 || heavySteps < 0 {
		t.Fatalf("engagement never locked: light %d steps, heavy %d steps", lightSteps, heavySteps)
	}
	if math.Abs(lightGap) > 30 {
		t.Errorf("light engine after 8 steps: gap %v rpm, want settled onto the target", lightGap)
	}
	if heavyGap < 500 {
		t.Errorf("heavy engine after 8 steps: gap %v rpm, want still far from the target", heavyGap)
	}
	if lightSteps >= heavySteps {
		t.Errorf("settling steps: light %d, heavy %d, want the heavier engine slower", lightSteps, heavySteps)
	}
}

// TestLaunchFromNeutralRevs covers the standing launch the
// engagement transmission exists for: rev the engine in neutral,
// drop into first, and the slipping clutch must push the wheels
// at once (no shift cut out of neutral) with a large torque,
// while the revs fall as their energy goes into the wheels.
func TestLaunchFromNeutralRevs(t *testing.T) {
	d := testDrivetrain()
	d.ShiftDown()  // 1 -> N
	for range 10 { // ride out the shift cut in neutral
		d.DriveTorque(0.016, 0, 0, 4)
	}
	for range 30 { // rev in neutral for about half a second
		d.DriveTorque(0.016, 1.0, 0, 4)
	}
	revved := d.RPM()
	if revved < 3000 {
		t.Fatalf("revved to %v rpm, want over 3000", revved)
	}
	d.ShiftUp() // N -> 1: no shift cut out of neutral
	got := d.DriveTorque(0.016, 1.0, 0, 4)
	if got < 500 {
		t.Errorf("launch torque %v Nm per wheel, want the clutch's transmitted torque (roughly 1200)", got)
	}
	if !d.Engaging() {
		t.Error("clutch should still be engaging right after the launch step")
	}
	for range 5 { // the revs fall while the clutch slips
		d.DriveTorque(0.016, 1.0, 0, 4)
	}
	if d.RPM() >= revved {
		t.Errorf("revs %v after slipping, want below the revved %v", d.RPM(), revved)
	}
}

func TestShiftTo(t *testing.T) {
	d := testDrivetrain() // starts in first gear
	d.ShiftTo(4)
	if d.Gear() != 4 {
		t.Errorf("got gear %d, want 4", d.Gear())
	}
	d.ShiftTo(4) // selecting the current gear is a no-op
	if d.Gear() != 4 {
		t.Errorf("got gear %d, want 4", d.Gear())
	}
	d.ShiftTo(99) // clamps to the top gear
	if want := len(d.gearbox.GearRatios); d.Gear() != want {
		t.Errorf("got gear %d, want %d (top)", d.Gear(), want)
	}
	d.ShiftTo(-1)
	if d.Gear() != -1 {
		t.Errorf("got gear %d, want -1 (reverse)", d.Gear())
	}
	d.ShiftTo(0)
	if d.Gear() != 0 {
		t.Errorf("got gear %d, want 0 (neutral)", d.Gear())
	}
	// Leaving neutral starts the engagement at once.
	d.ShiftTo(2)
	if d.Gear() != 2 || !d.Engaging() {
		t.Errorf("got gear %d engaging %v, want 2 and engaging", d.Gear(), d.Engaging())
	}
}

func TestClutchPedal(t *testing.T) {
	d := testDrivetrain()
	spin := spinForRPM(d, 3000)
	if torque := d.DriveTorque(0.016, 1.0, spin, 4); torque == 0 {
		t.Fatalf("expected drive torque in gear, got 0")
	}
	d.SetClutch(1)
	if !d.ClutchOpen() {
		t.Fatalf("clutch should be open with the pedal down")
	}
	if torque := d.DriveTorque(0.016, 1.0, spin, 4); torque != 0 {
		t.Errorf("clutch open: got torque %v, want 0", torque)
	}
	d.SetClutch(0)
	if d.ClutchOpen() {
		t.Errorf("clutch should be closed with the pedal up")
	}
	if !d.Engaging() {
		t.Errorf("releasing the clutch in gear should start the engagement")
	}
}

// TestHalfClutch pins the pedal-metered slip: partway down
// the clutch is neither fully open nor rigid — torque
// reaches the wheels through a capacity the pedal sets,
// the revs are pulled toward the wheels only gradually,
// and holding the pedal with the throttle open holds the
// slip instead of locking up.
func TestHalfClutch(t *testing.T) {
	d := testDrivetrain()
	d.SetClutch(0.45)
	if d.ClutchOpen() {
		t.Fatalf("half pedal should not count as fully open")
	}
	if d.TotalRatio() == 0 {
		t.Fatalf("half pedal should still couple through the gear ratio")
	}

	// Rev the engine with the clutch fully down, wheels held.
	d.SetClutch(1)
	for i := 0; i < 60; i++ {
		d.DriveTorque(1.0/60, 1.0, 0, 4)
	}
	if d.RPM() < 4000 {
		t.Fatalf("free rev should have climbed, got %v", d.RPM())
	}

	// Hold the bite at a standstill: torque reaches the
	// wheels, and one step does not snap the revs onto the
	// (stationary) wheels.
	d.SetClutch(0.45)
	before := d.RPM()
	torque := d.DriveTorque(1.0/60, 1.0, 0, 4)
	if torque == 0 {
		t.Errorf("half-clutch should transmit torque to the wheels")
	}
	if d.RPM() < before-500 {
		t.Errorf("one slip step dropped the revs %v -> %v (snap, not slip)", before, d.RPM())
	}

	// Two seconds of held bite with the throttle open: the
	// slip persists — the revs stay well above the wheel
	// speed instead of being dragged to a lock.
	for i := 0; i < 120; i++ {
		d.DriveTorque(1.0/60, 1.0, 0, 4)
	}
	if d.RPM() < 2500 {
		t.Errorf("held half-clutch should keep slipping, revs fell to %v", d.RPM())
	}

	// Fully releasing completes the engagement: the revs
	// settle onto the wheels (idle at a standstill).
	d.SetClutch(0)
	for i := 0; i < 120; i++ {
		d.DriveTorque(1.0/60, 0, 0, 4)
	}
	if d.RPM() > 1000 {
		t.Errorf("released clutch should settle at idle, got %v", d.RPM())
	}
}

// TestClutchTreatedAsNeutral pins the rule that a held
// clutch pedal makes the drivetrain behave exactly as in
// neutral, without changing the selected gear (or its
// label).
func TestClutchTreatedAsNeutral(t *testing.T) {
	d := testDrivetrain()
	d.ShiftTo(3)
	if d.TotalRatio() == 0 {
		t.Fatalf("gear 3 should have a total ratio")
	}
	d.SetClutch(1)
	if got := d.TotalRatio(); got != 0 {
		t.Errorf("clutch open: TotalRatio = %v, want 0 (as in neutral)", got)
	}
	if d.Gear() != 3 || d.GearLabel() != "3" {
		t.Errorf("clutch open: gear = %v (%v), want 3 (3)", d.Gear(), d.GearLabel())
	}
	// Selecting a gear with the pedal down readies the
	// engagement at once, the way leaving neutral does.
	d.ShiftTo(4)
	if !d.Engaging() {
		t.Errorf("selecting a gear with the clutch down should ready the engagement")
	}
	d.SetClutch(0)
	if got := d.TotalRatio(); got == 0 {
		t.Errorf("clutch released: TotalRatio = 0, want gear 4's ratio")
	}
}
