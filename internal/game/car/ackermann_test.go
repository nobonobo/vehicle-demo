package car

import (
	"math"
	"testing"

	"github.com/mokiat/gomath/dprec"
)

func TestAckermannSteer(t *testing.T) {
	const wheelbase = 2.33
	const halfTrack = 0.85

	// Straight ahead: every wheel straight.
	if got := ackermannSteer(0, wheelbase, halfTrack); got != 0 {
		t.Fatalf("zero delta: got %v, want 0", got)
	}
	// No wheelbase: the centre angle itself.
	delta := dprec.Angle(0.4)
	if got := ackermannSteer(delta, 0, halfTrack); got != delta {
		t.Fatalf("no wheelbase: got %v, want %v", got, delta)
	}
	// Full lock (45° at the centre): the inner wheel (on
	// the turn-centre side) steers to ≈57.6°, the outer
	// to ≈36.2°.
	inner := ackermannSteer(dprec.Degrees(45), wheelbase, halfTrack)
	outer := ackermannSteer(dprec.Degrees(45), wheelbase, -halfTrack)
	if math.Abs(float64(inner)-1.0053) > 0.001 {
		t.Fatalf("inner at full lock: got %v rad, want ≈1.0053", inner)
	}
	if math.Abs(float64(outer)-0.6321) > 0.001 {
		t.Fatalf("outer at full lock: got %v rad, want ≈0.6321", outer)
	}
	// Ordering at a moderate angle: inner > centre > outer.
	mid := dprec.Degrees(20)
	if in, out := ackermannSteer(mid, wheelbase, halfTrack), ackermannSteer(mid, wheelbase, -halfTrack); !(in > mid && mid > out) {
		t.Fatalf("ordering: inner %v, centre %v, outer %v", in, mid, out)
	}
	// Mirror symmetry: a negative delta swaps the wheels.
	if got, want := ackermannSteer(-mid, wheelbase, halfTrack), -ackermannSteer(mid, wheelbase, -halfTrack); got != want {
		t.Fatalf("mirror: got %v, want %v", got, want)
	}
}
