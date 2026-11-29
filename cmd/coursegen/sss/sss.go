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
// twice as tall, 4-12 m) and the shoulders are 0.8 m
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
// first (residual under a centimetre). The seam sits
// on the start straight, where the elevation and
// curvature smoothing windows see only flat, straight
// road on both sides.
package sss

import "example.com/nobo/vehicle-demo/cmd/coursegen/gen"

// Spec returns the SSS course definition.
func Spec() gen.Spec {
	return gen.Spec{
		Layout: []gen.Element{
			// Outbound: a straight speed leg (the seam
			// is at its start; the spawn sits 12 m in).
			gen.Straight(30, 0.0),  // lead-in
			gen.Straight(8, 15.0),  // jump crest, up
			gen.Straight(8, -15.0), // jump crest, down
			gen.Straight(290, 0.0),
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
		},
		// Flat venue: Uphill is unused.
		HalfWidth:     4.0, // 8 m nominal, breathing 6-10 m
		ShoulderExtra: 2.6,
		Surface:       gen.Dirt,
		Flat:          true,
		// A closed circuit: the generator guarantees
		// the start and goal agree in grade and width.
		Loop: true,
		// Raised earth banks along both road edges,
		// running out smoothly into the ground.
		ShoulderBank: 0.8,
		// The width breathes slowly between 6 and
		// 10 m, three full waves per lap, back to
		// 8 m at the seam. On straights the wave is
		// twice as tall (4-12 m); corners keep the
		// gentle wave.
		WidthWaveAmp:         1.0,
		WidthWaveCycles:      3,
		WidthWaveStraightAmp: 1.0,
		// The finish line at the seam doubles as the
		// start line, with the gate over it.
		Gate:            true,
		SpawnSample:     12,
		StartLineSample: -1,
		TreeSeed:        20261129,
		TreeCount:       250,
	}
}
