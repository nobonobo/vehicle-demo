// Package touge is the mountain-pass course pattern: a
// point-to-point pass with two characters. The first
// half is a wide, fast climb (10 m road, long traverses,
// big-radius sweepers and hairpins) up a slope face; at
// the summit the road narrows over one hairpin, and the
// second half is a narrow, technical descent (5 m road,
// tight hairpins and S-chains) down the same face.
//
// The layout keeps the ladder discipline: every
// traverse runs due east or due west (heading 0 or 180
// degrees), so the ladder stacks cleanly toward -Z.
// Sweepers come in S pairs that cancel out. Hairpins
// alternate sign: from an east heading a -180 turn
// bulges toward -Z, and from a west heading a +180
// turn does — so every hairpin bulges uphill and each
// traverse lands 2R further up the face.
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

			// --- First half: wide, fast climb (half 5.0). ---
			gen.Arc(80, 22, 4.0),   // gentle opening S, out
			gen.Arc(80, -22, 4.0),  // gentle opening S, back
			gen.Straight(190, 7.0), // climb straight
			gen.Arc(70, 25, 7.0),   // fast sweeper, out
			gen.Arc(70, -25, 7.0),  // fast sweeper, back
			gen.Straight(170, 7.5), // traverse 1
			gen.Arc(26, -180, 5.0), // hairpin 1 (wide)
			gen.Straight(210, 7.5), // traverse 2
			gen.Arc(90, -18, 7.5),  // gentle S, out
			gen.Arc(90, 18, 7.5),   // gentle S, back
			gen.Straight(160, 7.5),
			gen.Arc(24, 180, 5.0),  // hairpin 2 (wide)
			gen.Straight(200, 7.0), // traverse 3
			gen.Arc(60, 30, 6.5),   // sweeper, out
			gen.Arc(60, -30, 6.5),  // sweeper, back
			gen.Straight(140, 6.5),
			gen.Straight(60, 2.0),  // summit run, grade easing
			gen.Arc(16, -180, 2.0), // summit hairpin: the road narrows across it

			// --- Second half: narrow, technical descent (half 2.5). ---
			// The first descent traverse runs straight west:
			// an S pair here would shift the line sideways,
			// and the traverse after D1 passes back east
			// under the summit hairpin's arc, so D1 is kept
			// wide (R18) to buy plan clearance from the
			// hairpin bench 25 m above it.
			gen.Straight(170, -7.0), // first descent traverse
			gen.Arc(18, 180, -5.0),  // hairpin D1 (wide, for clearance)
			gen.Straight(55, -8.0),
			gen.Arc(22, 30, -8.0),  // tight S, out
			gen.Arc(22, -30, -8.0), // tight S, back
			gen.Straight(45, -8.5),
			gen.Arc(24, -38, -8.5), // S, out (toward the next traverse)
			gen.Arc(24, 38, -8.5),  // S, back
			gen.Straight(50, -8.0),
			gen.Arc(11, -180, -5.0), // hairpin D2 (tightest)
			gen.Straight(60, -8.5),
			gen.Arc(20, -28, -8.5), // S, out
			gen.Arc(20, 28, -8.5),  // S, back
			gen.Straight(55, -9.0),
			gen.Arc(13, 180, -5.0), // hairpin D3
			gen.Straight(50, -7.5),
			gen.Arc(26, 34, -7.5),  // S, out
			gen.Arc(26, -34, -7.5), // S, back
			gen.Straight(65, -7.0),
			gen.Arc(12, -180, -5.0), // hairpin D4
			gen.Straight(80, -5.5),  // final descent straight, easing
			gen.Arc(30, 40, -2.0),   // final corner, opening up
			gen.Straight(60, 0.0),   // finish straight (goal line at its end)
			gen.Straight(70, 0.0),   // run-off: deceleration area past the goal
		},
		Uphill:        gen.Vec3{X: 0, Z: -1},
		HalfWidth:     5.0, // 10 m road on the climb
		ShoulderExtra: 1.3,
		// The road narrows to 5 m across the summit:
		// the shift ramps over the summit run and the
		// summit hairpin (arc 1560..1760 m).
		HalfWidth2:      2.5,
		WidthShiftStart: 1560,
		WidthShiftFull:  1760,
		// A 2 m skirt under the shoulder's outer edge
		// closes the gap a car could nose into where
		// the road floats above the valley side.
		SkirtDepth: 2.0,
		// The finish area widens back out for the goal
		// and the run-off: to 8 m, ramping in over the
		// last 120..70 m of the course.
		WidenHalf:  4.0,
		WidenStart: 120,
		WidenFull:  70,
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
