package car

import (
	"math"
	"testing"
)

func TestSynthesizeEngineLoop(t *testing.T) {
	frames := synthesizeEngineLoop(900, 44100)
	// Two revolutions at 900 rpm (15 rev/s) last 2/15 s.
	rate := 44100
	want := int(2.0/15.0*float64(rate) + 0.5)
	if len(frames) != want {
		t.Fatalf("length %d, want %d", len(frames), want)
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
	// The wrap point must not click: the last frame is
	// crossfaded towards the first.
	if jump := math.Abs(float64(frames[len(frames)-1].Left - frames[0].Left)); jump > 0.1 {
		t.Errorf("loop wrap jump %v, want < 0.1", jump)
	}
}

func TestSynthesizeEngineLoopDeterministic(t *testing.T) {
	a := synthesizeEngineLoop(900, 44100)
	b := synthesizeEngineLoop(900, 44100)
	if len(a) != len(b) {
		t.Fatalf("lengths differ: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("frame %d differs between runs", i)
		}
	}
}
