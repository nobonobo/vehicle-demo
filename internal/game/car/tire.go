// Slip-angle tire model: a physics.AccelerationSolver that gives each
// wheel the lateral grip of a real tire. A real tire generates lateral
// force from its slip angle (the angle between where the wheel points
// and where it is actually moving), roughly proportional to the angle
// up to the friction limit. The sphere wheels in lacking have no such
// model: their only lateral force is Coulomb friction, which merely
// damps the sideways slide. So once the car starts sliding, nothing
// pulls it back to grip, and the yaw keeps feeding the slide. This
// solver adds that restoring force, so a slide is caught and the car
// returns to grip instead of drifting on.
package car

import (
	"math"

	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/lacking/game/physics"
)

// TireSolver models one wheel's lateral tire force. One instance is
// registered per wheel, on the chassis body (via BodyAccelerators):
// the force is applied at the wheel's offset from the chassis center
// of mass with ApplyOffsetForce, so a front/rear force difference
// produces the correct yaw moment (the car turns) and the force is
// not wasted accelerating the light 20 kg wheel body against its
// suspension constraints.
//
// The wheel's axle direction is its local X axis (the spin axis),
// which the steering MatchAxes solver keeps aligned with the steered
// direction; it does not tumble with the spin, unlike the local Y/Z
// axes. The rolling direction is the axle crossed with world up.
type TireSolver struct {
	wheel     physics.BodyHandle
	chassis   physics.BodyHandle
	stiffness float64 // cornering stiffness, N per radian of slip angle
	maxForce  float64 // friction limit of the lateral force, N
}

var _ physics.AccelerationSolver = (*TireSolver)(nil)

// NewTireSolver creates a solver for one wheel. stiffness is the
// cornering stiffness in N/rad (0 disables the model); maxForce is
// the friction limit the lateral force is clamped to (mu * normal
// force), in N.
func NewTireSolver(wheel, chassis physics.BodyHandle, stiffness, maxForce float64) *TireSolver {
	return &TireSolver{
		wheel:     wheel,
		chassis:   chassis,
		stiffness: stiffness,
		maxForce:  maxForce,
	}
}

// Stiffness returns the cornering stiffness in N/rad.
func (s *TireSolver) Stiffness() float64 {
	return s.stiffness
}

// SetStiffness changes the cornering stiffness live (no restart needed).
//
// It returns the solver itself, so that calls can be chained.
func (s *TireSolver) SetStiffness(stiffness float64) *TireSolver {
	s.stiffness = stiffness
	return s
}

// ApplyAcceleration accumulates the tire's lateral force on ctx.Target
// (the chassis). The slip angle is atan2 of the wheel's lateral speed
// over its forward speed, both measured in the ground plane; the force
// opposes the lateral slip, proportional to the angle, clamped to the
// friction limit. Below 0.5 m/s the slip angle is meaningless, so no
// force is applied (avoids jitter at standstill).
func (s *TireSolver) ApplyAcceleration(ctx physics.AccelerationContext) {
	if s.stiffness == 0 {
		return
	}
	up := dprec.BasisYVec3()
	// Axle direction: the wheel's local X axis (spin axis), kept
	// aligned with the steered direction by the MatchAxes solver.
	axle := s.wheel.Rotation().OrientationX()
	// Project the axle to the ground plane; it should already be
	// near-horizontal, but the projection keeps the force lateral
	// even when the car rolls.
	axle = dprec.NewVec3(axle.X, 0.0, axle.Z)
	if dprec.Vec3Dot(axle, axle) < 1e-6 {
		return
	}
	axle = dprec.UnitVec3(axle)
	// Rolling direction: axle crossed with up (right-hand rule).
	forward := dprec.Vec3Cross(axle, up)
	// Wheel velocity in the ground plane.
	vel := s.wheel.Velocity()
	vel = dprec.NewVec3(vel.X, 0.0, vel.Z)
	if dprec.Vec3Dot(vel, vel) < 0.25 { // below 0.5 m/s
		return
	}
	vForward := dprec.Vec3Dot(vel, forward)
	vLateral := dprec.Vec3Dot(vel, axle)
	slipAngle := math.Atan2(vLateral, math.Abs(vForward))
	// Clamp the angle: beyond ~30 degrees the tire is saturated
	// anyway, and the clamp keeps the force bounded at low speed.
	if slipAngle > 0.5 {
		slipAngle = 0.5
	} else if slipAngle < -0.5 {
		slipAngle = -0.5
	}
	force := -s.stiffness * slipAngle
	if force > s.maxForce {
		force = s.maxForce
	} else if force < -s.maxForce {
		force = -s.maxForce
	}
	// Apply at the wheel's offset from the chassis center of mass,
	// so the force also yaws the car.
	offset := dprec.Vec3Diff(s.wheel.Position(), s.chassis.Position())
	ctx.Target.ApplyOffsetForce(offset, dprec.Vec3Prod(axle, force))
}
