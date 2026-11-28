package car

import (
	"math"
	"testing"
)

func TestAlignTorque(t *testing.T) {
	// No force, no torque.
	if got := alignTorque(0, 900, 0.25, 6); got != 0 {
		t.Fatalf("zero force: got %v, want 0", got)
	}
	// Caster 6°, radius 0.25: mechanical trail ≈ 0.0263 m.
	// At half the friction limit the pneumatic trail halves:
	// total trail ≈ 0.0263 + 0.015 = 0.0413 m, so a -450 N
	// force (the solver's sign for a centring force) gives
	// ≈ +18.6 N·m.
	got := alignTorque(-450, 900, 0.25, 6)
	want := 450 * (0.25*math.Tan(6*math.Pi/180) + 0.015)
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("half load: got %v, want %v", got, want)
	}
	// At the friction limit the pneumatic trail is gone:
	// only the mechanical trail remains.
	got = alignTorque(-900, 900, 0.25, 6)
	want = 900 * 0.25 * math.Tan(6*math.Pi/180)
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("saturated: got %v, want %v", got, want)
	}
	// No caster: the pneumatic trail alone, and the torque
	// flips sign with the force.
	got = alignTorque(300, 900, 0.25, 0)
	want = -300 * 0.03 * (1 - 300.0/900.0)
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("no caster: got %v, want %v", got, want)
	}
}
