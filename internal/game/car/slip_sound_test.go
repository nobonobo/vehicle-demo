package car

import (
	"math"
	"testing"
)

func TestSynthesizeSlipLoop(t *testing.T) {
	frames := synthesizeSlipLoop(44100)
	if len(frames) != 44100 {
		t.Fatalf("length %d, want 44100", len(frames))
	}
	peak := 0.0
	sum := 0.0
	for _, f := range frames {
		v := math.Abs(float64(f.Left))
		if v > peak {
			peak = v
		}
		sum += float64(f.Left) * float64(f.Left)
		if f.Left != f.Right {
			t.Fatalf("channels differ: %v vs %v", f.Left, f.Right)
		}
	}
	if peak > 1.0 || peak < 0.3 {
		t.Errorf("peak %v, want within (0.3, 1.0]", peak)
	}
	if rms := math.Sqrt(sum / float64(len(frames))); rms < 0.05 {
		t.Errorf("rms %v, want an audible loop (> 0.05)", rms)
	}
	// The wrap point must not click: the noise is filtered into
	// its periodic steady state, so the step from the last frame
	// back to the first is no rougher than the steps the noise
	// itself makes between adjacent frames.
	diffSum := 0.0
	for i := 1; i < len(frames); i++ {
		d := float64(frames[i].Left - frames[i-1].Left)
		diffSum += d * d
	}
	diffRMS := math.Sqrt(diffSum / float64(len(frames)-1))
	wrap := math.Abs(float64(frames[len(frames)-1].Left - frames[0].Left))
	if wrap > 4*diffRMS {
		t.Errorf("loop wrap jump %v, want within 4x the adjacent-step RMS %v", wrap, diffRMS)
	}
}

func TestSynthesizeSlipLoopDeterministic(t *testing.T) {
	a := synthesizeSlipLoop(44100)
	b := synthesizeSlipLoop(44100)
	if len(a) != len(b) {
		t.Fatalf("lengths differ: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("frame %d differs between runs", i)
		}
	}
}
