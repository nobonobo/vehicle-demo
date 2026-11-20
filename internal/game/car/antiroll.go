// Anti-roll bar (sway bar): a physics.AccelerationSolver that couples
// the two wheels of one axle. A real bar is a torsion spring between
// the left and right suspension arms: when one wheel compresses more
// than the other, the bar twists and pushes the more-compressed wheel
// down while pulling the less-compressed wheel up, in proportion to
// the left/right suspension deflection difference. The chassis feels
// it through the suspension, so the body rolls less and that axle
// carries more of the lateral load transfer.
//
// The bar has two halves, and both are needed. The wheel forces
// (AntiRollBarSolver) change the wheel loads directly, but on their
// own they unload the inside wheel and, through the suspension,
// reduce the roll stiffness instead of increasing it: with only
// the wheel forces, a stiff front bar rolled the car over in a
// 14 m/s turn. The bar is mounted to the chassis, so the wheel
// forces are balanced by an opposite couple on the chassis mounts
// (AntiRollBarChassisSolver): that couple is the actual anti-roll
// action, and it resists the body roll.
package car

import (
	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/lacking/game/physics"
)

// AntiRollBarSolver models one end of an anti-roll bar: the force on
// one wheel of an axle. One instance is registered per wheel (via
// BodyAccelerators), each knowing its own side; both instances share
// the same stiffness and read the same left/right deflection
// difference, so the two forces are always equal and opposite.
type AntiRollBarSolver struct {
	chassis    physics.BodyHandle
	leftWheel  physics.BodyHandle
	rightWheel physics.BodyHandle
	side       float64 // +1 for the left wheel, -1 for the right
	stiffness  float64 // N/m of left/right suspension deflection difference
}

var _ physics.AccelerationSolver = (*AntiRollBarSolver)(nil)

// NewAntiRollBarSolver creates a solver for one wheel of an axle.
// side is +1 for the left wheel and -1 for the right wheel;
// stiffness is the bar rate in N/m (0 disables the bar).
func NewAntiRollBarSolver(chassis, leftWheel, rightWheel physics.BodyHandle, side, stiffness float64) *AntiRollBarSolver {
	return &AntiRollBarSolver{
		chassis:    chassis,
		leftWheel:  leftWheel,
		rightWheel: rightWheel,
		side:       side,
		stiffness:  stiffness,
	}
}

// Stiffness returns the bar rate in N/m.
func (s *AntiRollBarSolver) Stiffness() float64 {
	return s.stiffness
}

// SetStiffness changes the bar rate live (no restart needed).
//
// It returns the solver itself, so that calls can be chained.
func (s *AntiRollBarSolver) SetStiffness(stiffness float64) *AntiRollBarSolver {
	s.stiffness = stiffness
	return s
}

// ApplyAcceleration accumulates the bar force on ctx.Target (the
// wheel this solver is registered on). The force acts along the
// chassis's up axis, so it stays car-relative in any orientation.
// Positive (rightDisp - leftDisp) means the right wheel is more
// compressed than the left: the right wheel is pushed down and the
// left wheel is pulled up.
func (s *AntiRollBarSolver) ApplyAcceleration(ctx physics.AccelerationContext) {
	if s.stiffness == 0 {
		return
	}
	leftDisp, rightDisp := barDeflection(s.chassis, s.leftWheel, s.rightWheel)
	up := dprec.QuatVec3Rotation(s.chassis.Rotation(), dprec.BasisYVec3())
	force := s.side * s.stiffness * (rightDisp - leftDisp)
	ctx.Target.ApplyForce(dprec.Vec3Prod(up, force))
}

// AntiRollBarChassisSolver applies the anti-roll bar's reaction to
// the chassis: the bar is mounted to the chassis, so the forces it
// exerts on the wheels are balanced by an opposite couple on the
// chassis mounts. That couple resists the body roll. One instance
// is registered per axle, on the chassis body.
type AntiRollBarChassisSolver struct {
	chassis    physics.BodyHandle
	leftWheel  physics.BodyHandle
	rightWheel physics.BodyHandle
	width      float64 // track width (m): the couple's lever arm
	stiffness  float64
}

var _ physics.AccelerationSolver = (*AntiRollBarChassisSolver)(nil)

// NewAntiRollBarChassisSolver creates a solver for the chassis side
// of one axle's bar. width is the axle's track width in metres;
// stiffness is the bar rate in N/m (0 disables the bar).
func NewAntiRollBarChassisSolver(chassis, leftWheel, rightWheel physics.BodyHandle, width, stiffness float64) *AntiRollBarChassisSolver {
	return &AntiRollBarChassisSolver{
		chassis:    chassis,
		leftWheel:  leftWheel,
		rightWheel: rightWheel,
		width:      width,
		stiffness:  stiffness,
	}
}

// Stiffness returns the bar rate in N/m.
func (s *AntiRollBarChassisSolver) Stiffness() float64 {
	return s.stiffness
}

// SetStiffness changes the bar rate live (no restart needed).
//
// It returns the solver itself, so that calls can be chained.
func (s *AntiRollBarChassisSolver) SetStiffness(stiffness float64) *AntiRollBarChassisSolver {
	s.stiffness = stiffness
	return s
}

// ApplyAcceleration accumulates the bar's reaction torque on
// ctx.Target (the chassis). The torque acts about the chassis's
// forward axis, opposite to the roll, with magnitude
// stiffness * (rightDisp - leftDisp) * width.
func (s *AntiRollBarChassisSolver) ApplyAcceleration(ctx physics.AccelerationContext) {
	if s.stiffness == 0 {
		return
	}
	leftDisp, rightDisp := barDeflection(s.chassis, s.leftWheel, s.rightWheel)
	force := s.stiffness * (rightDisp - leftDisp)
	forward := dprec.QuatVec3Rotation(s.chassis.Rotation(), dprec.BasisZVec3())
	ctx.Target.ApplyTorque(dprec.Vec3Prod(forward, -force*s.width))
}

// barDeflection returns the left and right suspension deflections
// of an axle: each wheel's position along the chassis's up axis,
// the same quantity the range solver limits.
func barDeflection(chassis, leftWheel, rightWheel physics.BodyHandle) (leftDisp, rightDisp float64) {
	chassisPos := chassis.Position()
	up := dprec.QuatVec3Rotation(chassis.Rotation(), dprec.BasisYVec3())
	leftDisp = dprec.Vec3Dot(up, dprec.Vec3Diff(leftWheel.Position(), chassisPos))
	rightDisp = dprec.Vec3Dot(up, dprec.Vec3Diff(rightWheel.Position(), chassisPos))
	return leftDisp, rightDisp
}
