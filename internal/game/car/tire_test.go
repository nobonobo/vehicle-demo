package car

import "testing"

func TestLowSpeedFade(t *testing.T) {
	cases := []struct {
		speed, want float64
	}{
		{0, 0},
		{0.3, 0},
		{0.75, 0.5}, // smoothstep midpoint
		{1.2, 1},
		{5, 1},
	}
	for _, c := range cases {
		if got := lowSpeedFade(c.speed); got != c.want {
			t.Errorf("lowSpeedFade(%v) = %v, want %v", c.speed, got, c.want)
		}
	}
	// Monotonic over the fade band.
	prev := 0.0
	for s := 0.3; s <= 1.2; s += 0.05 {
		if got := lowSpeedFade(s); got < prev {
			t.Fatalf("lowSpeedFade not monotonic at %v: %v < %v", s, got, prev)
		} else {
			prev = got
		}
	}
}
