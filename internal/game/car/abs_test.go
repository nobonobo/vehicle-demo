package car

import (
	"math"
	"testing"
)

func TestWheelSlipRatio(t *testing.T) {
	t.Run("free rolling is zero", func(t *testing.T) {
		// 10 m/s on a 0.25 m wheel needs 40 rad/s of spin.
		if got := wheelSlipRatio(40, 10, 0.25); math.Abs(got) > 1e-9 {
			t.Errorf("got %v, want 0", got)
		}
	})
	t.Run("locked wheel is one", func(t *testing.T) {
		if got := wheelSlipRatio(0, 10, 0.25); math.Abs(got-1) > 1e-9 {
			t.Errorf("got %v, want 1", got)
		}
	})
	t.Run("ten percent slip", func(t *testing.T) {
		if got := wheelSlipRatio(36, 10, 0.25); math.Abs(got-0.1) > 1e-9 {
			t.Errorf("got %v, want 0.1", got)
		}
	})
	t.Run("too slow to mean anything", func(t *testing.T) {
		if got := wheelSlipRatio(0, 0.3, 0.25); got != -1 {
			t.Errorf("got %v, want -1", got)
		}
	})
	t.Run("reversing stays out of the way", func(t *testing.T) {
		if got := wheelSlipRatio(0, -5, 0.25); got != -1 {
			t.Errorf("got %v, want -1", got)
		}
	})
}
