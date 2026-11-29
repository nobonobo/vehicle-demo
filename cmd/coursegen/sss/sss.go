// Package sss is the gravel super-special-stage
// pattern: a short closed circuit on flat ground — a
// dog-bone loop of two straights joined by hairpins,
// with deliberately asymmetric legs. The outbound
// (start) straight is a dead-straight speed leg with
// only a jump crest, while the return leg slaloms
// hard through two big S-curves. The start/finish
// line sits under a gate at the seam.
//
// The road breathes between 6 and 10 m wide (three
// slow sine waves per lap; on straights the wave is
// twice as tall, 4-12 m), and corners widen to 1.5x
// (9-15 m). The shoulders are 1.2 m
// earth banks that run out smoothly into the ground.
// The two ends are both hairpins
// with the same 44 m leg gap: a true R22 hairpin at
// the east end and, at the west end, a tight R9
// paperclip (R9 corner, 26 m chute, R9 corner) — the
// severe one. On the return leg every S pair is
// followed by its mirror pair, so the lateral offsets
// cancel and the leg keeps its clearance from the
// outbound straight. The closing straight's length
// and the paperclip's chute are solved from the
// centreline walk so the last sample lands on the
// first (residual under a centimetre). The seam —
// the start/finish line, with the gate over it —
// sits at the middle of the outbound straight, where
// the elevation and curvature smoothing windows see
// only flat, straight road on both sides. Each half
// of the outbound straight carries a jump crest, one
// just after the start and one on the run to the
// finish. The crest's
// ramps (±32.8% over 8 m each) are sized so the
// smoothed crest stands exactly 1.0 m above the
// flat road: the ±10-sample elevation smoothing
// shaves the raw 2.6 m peak down to 1.0 m.
package sss

import "example.com/nobo/vehicle-demo/cmd/coursegen/gen"

// Spec returns the SSS course definition.
func Spec() gen.Spec {
	return gen.Spec{
		Layout: []gen.Element{
			// The seam (start/finish) sits at the
			// middle of the outbound straight: the
			// layout opens with the straight's second
			// half and wraps around to its first half
			// at the end. Both halves carry the same
			// jump, 30 m in: the segments mirror each
			// other (30 + jump + 122 = 168 m).
			gen.Straight(30, 0.0),  // from the seam
			gen.Straight(8, 32.8),  // jump crest, up
			gen.Straight(8, -32.8), // jump crest, down
			gen.Straight(122, 0.0), // outbound, to the hairpin
			// East end: a true hairpin.
			gen.Arc(22, 180, 0.0),
			// Return leg: a hard slalom. Each S pair
			// is followed by its mirror pair, so the
			// lateral offsets cancel.
			gen.Straight(35, 0.0),
			gen.Arc(30, 48, 0.0),  // big S pair, out
			gen.Arc(30, -48, 0.0), // big S pair, back
			gen.Straight(12, 0.0),
			gen.Arc(30, -48, 0.0), // mirror pair, out
			gen.Arc(30, 48, 0.0),  // mirror pair, back
			gen.Straight(25, 0.0),
			gen.Arc(24, 55, 0.0),  // tighter S pair, out
			gen.Arc(24, -55, 0.0), // tighter S pair, back
			gen.Straight(12, 0.0),
			gen.Arc(24, -55, 0.0),    // mirror pair, out
			gen.Arc(24, 55, 0.0),     // mirror pair, back
			gen.Straight(84.16, 0.0), // closing straight (length solved for closure)
			// West end: a tight paperclip hairpin —
			// two R9 right-angle corners joined by a
			// short chute (length solved for closure).
			gen.Arc(9, 90, 0.0),
			gen.Straight(26.01, 0.0),
			gen.Arc(9, 90, 0.0),
			// Outbound, first half: the lead-in and
			// the jump, on the run to the finish.
			gen.Straight(30, 0.0),  // lead-in
			gen.Straight(8, 32.8),  // jump crest, up
			gen.Straight(8, -32.8), // jump crest, down
			gen.Straight(122, 0.0), // to the seam at mid-straight
		},
		// Flat venue: Uphill is unused.
		HalfWidth:     4.0, // 8 m nominal, breathing 6-10 m
		ShoulderExtra: 2.6,
		Surface:       gen.Dirt,
		Flat:          true,
		// A closed circuit: the generator guarantees
		// the start and goal agree in grade and width.
		Loop: true,
		// Raised earth banks along both road edges:
		// 1.2 m tall, steep on the road side, running
		// out smoothly into the ground outside.
		ShoulderBank: 1.2,
		// A 2 m skirt under the bank's outer edge
		// closes the gap a car could nose into where
		// the ribbon floats (above all at the jumps),
		// and a finer terrain grid makes the ground
		// follow the road into earth mounds there.
		SkirtDepth:  2.0,
		TerrainCell: 2.0,
		// The width breathes slowly between 6 and
		// 10 m, three full waves per lap, back to
		// 8 m at the seam. On straights the wave is
		// twice as tall (4-12 m); corners keep the
		// gentle wave.
		WidthWaveAmp:         1.0,
		WidthWaveCycles:      3,
		WidthWaveStraightAmp: 1.0,
		// Corners run 1.5x the width they would
		// otherwise have (9-15 m), fading in and
		// out with the curvature.
		WidthCornerScale: 0.5,
		// The finish line at the seam doubles as the
		// start line, with the gate over it.
		Gate:            true,
		SpawnSample:     12,
		StartLineSample: -1,
		TreeSeed:        20261129,
		TreeCount:       250,
	}
}
