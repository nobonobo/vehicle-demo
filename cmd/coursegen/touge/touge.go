// Package touge is the mountain-pass course pattern: a
// point-to-point climb made of a ladder of traverses
// joined by hairpins up a slope face (the face rises
// toward -Z), then a short summit section.
//
// The layout keeps a strict discipline: every traverse
// runs due east or due west (heading 0 or 180 degrees),
// so the ladder stacks cleanly toward -Z. Sweepers come
// in S pairs that cancel out. Hairpins alternate sign:
// from an east heading a -180 turn bulges toward -Z,
// and from a west heading a +180 turn does — so every
// hairpin bulges uphill and each traverse lands 2R
// further up the face. Only the summit section (after
// the last hairpin) bends away from the ladder.
package touge

import "example.com/nobo/vehicle-demo/cmd/coursegen/gen"

// Spec returns the touge course definition.
func Spec() gen.Spec {
	return gen.Spec{
		Layout: []gen.Element{
			// The start pad is flat on purpose: the car spawns
			// in neutral with no brake, and the road-load tire
			// model cannot hold a car statically on a grade (it
			// only resists through slip velocity), so any slope
			// here would have the parked car creep away.
			gen.Straight(25, 0.0), // lead-in (spawn sits here)
			gen.Straight(85, 0.0), // start straight
			gen.Arc(60, 22, 4.0),  // gentle S, out
			gen.Arc(60, -22, 4.0), // gentle S, back (heading east)
			gen.Straight(85, 6.5),
			gen.Arc(35, 30, 6.5),  // traverse 1 S 1, out (south, away from traverse 2)
			gen.Arc(35, -30, 6.5), // traverse 1 S 1, back
			gen.Straight(80, 6.5),
			gen.Arc(35, -30, 6.5),  // traverse 1 S 2, out
			gen.Arc(35, 30, 6.5),   // traverse 1 S 2, back
			gen.Straight(85, 6.5),  // traverse 1 (two S pairs)
			gen.Arc(13, -180, 5.0), // hairpin 1
			gen.Straight(115, 7.0),
			gen.Arc(35, -28, 7.0),  // traverse 2 S, out
			gen.Arc(35, 28, 7.0),   // traverse 2 S, back
			gen.Straight(115, 7.0), // traverse 2
			gen.Arc(30, 35, 6.0),   // S-curve out
			gen.Arc(30, -35, 6.0),  // S-curve back
			gen.Arc(11, 180, 5.0),  // hairpin 2
			gen.Straight(110, 7.0),
			gen.Arc(45, 24, 7.0),  // traverse 3 S 1, out
			gen.Arc(45, -24, 7.0), // traverse 3 S 1, back
			gen.Straight(110, 7.0),
			gen.Arc(45, -24, 7.0),  // traverse 3 S 2, out
			gen.Arc(45, 24, 7.0),   // traverse 3 S 2, back
			gen.Straight(110, 7.0), // traverse 3 (the long one, two S pairs)
			gen.Arc(14, -180, 5.0), // hairpin 3
			gen.Straight(95, 7.5),
			gen.Arc(40, -26, 7.5), // traverse 4 S, out
			gen.Arc(40, 26, 7.5),  // traverse 4 S, back
			gen.Straight(95, 7.5), // traverse 4
			gen.Arc(45, 50, 6.0),  // wide S, out
			gen.Arc(45, -50, 6.0), // wide S, back
			gen.Arc(12, 180, 5.0), // hairpin 4
			gen.Straight(85, 6.5),
			gen.Arc(38, -30, 6.5), // traverse 5 S 1, out
			gen.Arc(38, 30, 6.5),  // traverse 5 S 1, back
			gen.Straight(75, 6.5),
			gen.Arc(38, 30, 6.5),   // traverse 5 S 2, out
			gen.Arc(38, -30, 6.5),  // traverse 5 S 2, back
			gen.Straight(85, 6.5),  // traverse 5 (two S pairs)
			gen.Arc(60, -42, 5.5),  // S-curve out
			gen.Arc(60, 42, 5.5),   // S-curve back
			gen.Arc(13, -180, 5.0), // hairpin 5
			gen.Straight(95, 6.0),
			gen.Arc(35, 28, 6.0),   // traverse 6 S, out
			gen.Arc(35, -28, 6.0),  // traverse 6 S, back
			gen.Straight(95, 6.0),  // traverse 6
			gen.Arc(38, 65, 5.0),   // summit sweeper, bending away
			gen.Straight(120, 2.0), // ridge run, easing into the finish plateau
			gen.Arc(26, 80, 1.0),   // final corner, nearly flat
			gen.Straight(60, 0.0),  // finish straight (goal line at its end)
			gen.Straight(70, 0.0),  // run-off: deceleration area past the goal
		},
		Uphill:        gen.Vec3{X: 0, Z: -1},
		HalfWidth:     3.0, // 6 m road
		ShoulderExtra: 1.3,
		// The finish area widens into a plateau: the
		// final corner, the finish straight and the
		// run-off run wide (11 m), ramping in over the
		// last 170..130 m of the course.
		WidenHalf:  5.5,
		WidenStart: 170,
		WidenFull:  130,
		// 70 m of fenced run-off past the goal line,
		// closed by the end barrier.
		RunOff:            70,
		FenceStartSamples: 25,
		StartBarrier:      true,
		EndBarrier:        true,
		SpawnSample:       12,
		StartLineSample:   6,
		TreeSeed:          20261129,
		TreeCount:         420,
		PaintLines:        true,
	}
}
