// Command coursegen generates a procedural mountain-pass
// (touge) course for the vehicle demo and writes it as a
// GLB in the same format as the Blender-authored
// course.glb it can replace: the "collidable" extras
// marker on the ground and guardrail meshes makes the
// normal asset pack turn them into physics terrain
// exactly like the hand-made course.
//
// The course is a point-to-point climb: a ladder of
// traverses joined by hairpins up a slope face (the face
// rises toward -Z), then a short summit section. The
// layout is an element program (straights and arcs with
// per-element grades) below; the generator walks it at
// ~1 m steps, banks the road into the corners, and builds:
//
//   - a 6 m asphalt road with edge lines and a dashed
//     centre line, dirt shoulders, and a grass terrain
//     heightfield benched into the slope around the road
//   - guardrails (a metal band on posts) only where the
//     ground falls away steeply beside the road
//   - low-poly trees scattered over the slopes
//
// Textures: the asphalt is lifted from the reference
// course GLB; the grass (ambientCG Grass001) and dirt
// (ambientCG Ground037) textures under assets/ are CC0
// free assets, embedded into the generator.
package main

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"math/rand"
	"os"
)

//go:embed assets/grass.png
var grassPNG []byte

//go:embed assets/dirt.png
var dirtPNG []byte

// ----------------------------------------------------------------
// Course layout: the element program.
//
// Headings are measured in the ground plane: the heading
// vector is (cos phi, sin phi) in (x, z). The layout
// keeps a strict discipline: every traverse runs due
// east or due west (heading 0 or 180 degrees), so the
// ladder stacks cleanly toward -Z. Sweepers come in S
// pairs that cancel out. Hairpins alternate sign: from
// an east heading a -180 turn bulges toward -Z, and from
// a west heading a +180 turn does — so every hairpin
// bulges uphill and each traverse lands 2R further up
// the face. Only the summit section (after the last
// hairpin) bends away from the ladder.

type element struct {
	arc      bool
	radius   float64 // arcs only
	angleDeg float64 // arcs only, signed
	length   float64 // straights only
	grade    float64 // percent, both kinds
}

func straight(length, grade float64) element {
	return element{length: length, grade: grade}
}

func arc(radius, angleDeg, grade float64) element {
	return element{arc: true, radius: radius, angleDeg: angleDeg, grade: grade}
}

var layout = []element{
	// The start pad is flat on purpose: the car spawns
	// in neutral with no brake, and the road-load tire
	// model cannot hold a car statically on a grade (it
	// only resists through slip velocity), so any slope
	// here would have the parked car creep away.
	straight(25, 0.0),  // lead-in (spawn sits here)
	straight(85, 0.0),  // start straight
	arc(60, 22, 4.0),  // gentle S, out
	arc(60, -22, 4.0), // gentle S, back (heading east)
	straight(85, 6.5),
	arc(35, 30, 6.5),  // traverse 1 S 1, out (south, away from traverse 2)
	arc(35, -30, 6.5), // traverse 1 S 1, back
	straight(80, 6.5),
	arc(35, -30, 6.5),  // traverse 1 S 2, out
	arc(35, 30, 6.5),   // traverse 1 S 2, back
	straight(85, 6.5),  // traverse 1 (two S pairs)
	arc(13, -180, 5.0), // hairpin 1
	straight(115, 7.0),
	arc(35, -28, 7.0),  // traverse 2 S, out
	arc(35, 28, 7.0),   // traverse 2 S, back
	straight(115, 7.0), // traverse 2
	arc(30, 35, 6.0),   // S-curve out
	arc(30, -35, 6.0),  // S-curve back
	arc(11, 180, 5.0),  // hairpin 2
	straight(110, 7.0),
	arc(45, 24, 7.0),   // traverse 3 S 1, out
	arc(45, -24, 7.0),  // traverse 3 S 1, back
	straight(110, 7.0),
	arc(45, -24, 7.0),  // traverse 3 S 2, out
	arc(45, 24, 7.0),   // traverse 3 S 2, back
	straight(110, 7.0), // traverse 3 (the long one, two S pairs)
	arc(14, -180, 5.0), // hairpin 3
	straight(95, 7.5),
	arc(40, -26, 7.5),  // traverse 4 S, out
	arc(40, 26, 7.5),   // traverse 4 S, back
	straight(95, 7.5),  // traverse 4
	arc(45, 50, 6.0),   // wide S, out
	arc(45, -50, 6.0),  // wide S, back
	arc(12, 180, 5.0),  // hairpin 4
	straight(85, 6.5),
	arc(38, -30, 6.5), // traverse 5 S 1, out
	arc(38, 30, 6.5),  // traverse 5 S 1, back
	straight(75, 6.5),
	arc(38, 30, 6.5),   // traverse 5 S 2, out
	arc(38, -30, 6.5),  // traverse 5 S 2, back
	straight(85, 6.5),  // traverse 5 (two S pairs)
	arc(60, -42, 5.5),  // S-curve out
	arc(60, 42, 5.5),   // S-curve back
	arc(13, -180, 5.0), // hairpin 5
	straight(95, 6.0),
	arc(35, 28, 6.0),   // traverse 6 S, out
	arc(35, -28, 6.0),  // traverse 6 S, back
	straight(95, 6.0),  // traverse 6
	arc(38, 65, 5.0),   // summit sweeper, bending away
	straight(120, 2.0), // ridge run, easing into the finish plateau
	arc(26, 80, 1.0),   // final corner, nearly flat
	straight(60, 0.0),  // finish straight (goal line at its end)
	straight(70, 0.0),  // run-off: deceleration area past the goal
}

// ----------------------------------------------------------------
// Centerline sampling.

const step = 1.0 // m

type vec3 struct{ x, y, z float64 }

func (v vec3) add(w vec3) vec3      { return vec3{v.x + w.x, v.y + w.y, v.z + w.z} }
func (v vec3) sub(w vec3) vec3      { return vec3{v.x - w.x, v.y - w.y, v.z - w.z} }
func (v vec3) scale(s float64) vec3 { return vec3{v.x * s, v.y * s, v.z * s} }
func dot(a, b vec3) float64         { return a.x*b.x + a.y*b.y + a.z*b.z }
func cross(a, b vec3) vec3 {
	return vec3{a.y*b.z - a.z*b.y, a.z*b.x - a.x*b.z, a.x*b.y - a.y*b.x}
}
func (v vec3) length() float64 { return math.Sqrt(dot(v, v)) }
func (v vec3) unit() vec3 {
	l := v.length()
	if l == 0 {
		return v
	}
	return v.scale(1 / l)
}

const (
	roadHalf    = 3.0  // drivable half width (6 m road)
	finishHalf  = 5.5  // half width of the widened finish area (11 m)
	shoulderOut = 4.3  // dirt shoulder outer edge offset at standard width
	shoulderDip = 0.16 // shoulder outer edge drop
	railOff     = 4.02 // guardrail centreline offset at standard width
)

type sample struct {
	pos    vec3
	tan    vec3 // unit, 3D (includes grade)
	right  vec3 // unit, banked right vector
	up     vec3 // unit, road up after banking
	kappa  float64
	arcLen float64
	edgeL  float64 // world Y at the left shoulder edge
	edgeR  float64 // world Y at the right shoulder edge
	// half is this sample's road half width (the
	// finish area runs wider than the standard road),
	// shoulder the dirt shoulder's outer offset, and
	// bench the terrain bench half-width that follows
	// from it.
	half     float64
	shoulder float64
	bench    float64
}

func buildCenterline() []sample {
	// Walk the element program in the ground plane,
	// tracking position, heading and elevation.
	var pts []vec3
	var kappas []float64
	var arcLens []float64
	x, z := 0.0, 0.0
	y := 0.0
	phi := 0.0 // heading +X
	arcPos := 0.0
	pts = append(pts, vec3{x, y, z})
	kappas = append(kappas, 0)
	arcLens = append(arcLens, 0)
	for _, el := range layout {
		length := el.length
		kappa := 0.0
		if el.arc {
			length = el.radius * math.Abs(el.angleDeg) * math.Pi / 180
			kappa = math.Copysign(1/el.radius, el.angleDeg)
		}
		// Step each element in whole steps of at most
		// step, sized so the element's total length (and
		// total turn) comes out exact — rounding the step
		// count instead would let heading errors of a
		// fraction of a degree per element accumulate
		// into visibly drifting traverses.
		n := int(math.Ceil(length / step))
		ds := length / float64(n)
		gradeSlope := el.grade / 100
		for i := 0; i < n; i++ {
			phi += kappa * ds
			x += math.Cos(phi) * ds
			z += math.Sin(phi) * ds
			y += gradeSlope * ds
			arcPos += ds
			pts = append(pts, vec3{x, y, z})
			kappas = append(kappas, kappa)
			arcLens = append(arcLens, arcPos)
		}
	}
	// Smooth the elevation profile (moving average over
	// +-10 m) so grade changes do not kink the road.
	ys := make([]float64, len(pts))
	for i := range pts {
		ys[i] = pts[i].y
	}
	const smoothWin = 10
	smoothed := make([]float64, len(ys))
	for i := range ys {
		sum, cnt := 0.0, 0.0
		for j := i - smoothWin; j <= i+smoothWin; j++ {
			if j >= 0 && j < len(ys) {
				sum += ys[j]
				cnt++
			}
		}
		smoothed[i] = sum / cnt
	}
	for i := range pts {
		pts[i].y = smoothed[i]
	}
	samples := make([]sample, len(pts))
	for i, p := range pts {
		prev := pts[max(0, i-1)]
		next := pts[min(len(pts)-1, i+1)]
		samples[i].pos = p
		samples[i].tan = next.sub(prev).unit()
		samples[i].arcLen = arcLens[i]
	}
	// Smooth curvature, then bank into the corners.
	const kWin = 6
	for i := range samples {
		sum, cnt := 0.0, 0.0
		for j := i - kWin; j <= i+kWin; j++ {
			if j >= 0 && j < len(kappas) {
				sum += kappas[j]
				cnt++
			}
		}
		samples[i].kappa = sum / cnt
	}
	// Road width profile: the standard width everywhere
	// except the finish area, which widens into a
	// plateau — the final corner, the finish straight
	// and the run-off run wide (finishHalf), ramping in
	// over the last 170..130 m of the course.
	totalLen := arcLens[len(arcLens)-1]
	for i := range samples {
		s := &samples[i]
		w := smoothstep(totalLen-170, totalLen-130, s.arcLen)
		s.half = roadHalf + (finishHalf-roadHalf)*w
		s.shoulder = s.half + (shoulderOut - roadHalf)
		s.bench = math.Max(benchHalf, s.shoulder+2.5)
	}
	worldUp := vec3{0, 1, 0}
	for i := range samples {
		s := &samples[i]
		bankDeg := math.Max(-8, math.Min(8, math.Abs(s.kappa)*70))
		bank := bankDeg * math.Pi / 180
		inside := cross(s.tan, worldUp).unit().scale(math.Copysign(1, s.kappa))
		up := worldUp
		if s.kappa != 0 && bank > 0 {
			up = worldUp.scale(math.Cos(bank)).add(inside.scale(math.Sin(bank))).unit()
		}
		s.up = up
		s.right = cross(s.tan, up).unit()
		s.edgeL = s.pos.add(s.right.scale(-s.shoulder)).add(up.scale(-shoulderDip)).y
		s.edgeR = s.pos.add(s.right.scale(s.shoulder)).add(up.scale(-shoulderDip)).y
	}
	return samples
}

// sampleIndex is a spatial hash over the centerline for
// nearest-sample queries (terrain, rails, trees).
type sampleIndex struct {
	samples []sample
	hash    map[[2]int][]int
}

const hashCell = 20.0

func newSampleIndex(samples []sample) *sampleIndex {
	si := &sampleIndex{samples: samples, hash: map[[2]int][]int{}}
	for i, s := range samples {
		key := [2]int{int(math.Floor(s.pos.x / hashCell)), int(math.Floor(s.pos.z / hashCell))}
		si.hash[key] = append(si.hash[key], i)
	}
	return si
}

// nearest returns the index of the closest sample in the
// ground plane, the signed lateral offset of the point
// from that sample (along its horizontal right vector),
// and the plan distance.
func (si *sampleIndex) nearest(px, pz float64) (int, float64, float64) {
	cx, cz := int(math.Floor(px/hashCell)), int(math.Floor(pz/hashCell))
	best, bestD := -1, math.Inf(1)
	for ring := 0; ring <= 3; ring++ {
		for gx := cx - ring; gx <= cx+ring; gx++ {
			for gz := cz - ring; gz <= cz+ring; gz++ {
				if ring > 0 && gx > cx-ring && gx < cx+ring && gz > cz-ring && gz < cz+ring {
					continue
				}
				for _, i := range si.hash[[2]int{gx, gz}] {
					d := math.Hypot(px-si.samples[i].pos.x, pz-si.samples[i].pos.z)
					if d < bestD {
						best, bestD = i, d
					}
				}
			}
		}
		if best >= 0 && float64(ring)*hashCell > bestD {
			break
		}
	}
	if best < 0 {
		for i, s := range si.samples {
			d := math.Hypot(px-s.pos.x, pz-s.pos.z)
			if d < bestD {
				best, bestD = i, d
			}
		}
	}
	s := si.samples[best]
	rh := vec3{s.right.x, 0, s.right.z}.unit()
	side := (px-s.pos.x)*rh.x + (pz-s.pos.z)*rh.z
	return best, side, bestD
}

// ----------------------------------------------------------------
// Mesh building.

type meshBuilder struct {
	pos    []float32
	normal []float32
	uv     []float32 // may stay empty
	idx    []uint32
}

func (m *meshBuilder) vertex(p, n vec3, uv *[2]float32) uint32 {
	m.pos = append(m.pos, float32(p.x), float32(p.y), float32(p.z))
	m.normal = append(m.normal, float32(n.x), float32(n.y), float32(n.z))
	if uv != nil {
		m.uv = append(m.uv, uv[0], uv[1])
	}
	return uint32(len(m.pos)/3 - 1)
}

func (m *meshBuilder) quad(a, b, c, d uint32) {
	m.idx = append(m.idx, a, b, c, a, c, d)
}

// strip builds a ribbon following the samples through
// the given cross-section (offset, height) points.
//
// Winding matters: the physics terrain only collides
// with front faces, and with right = tan x up the
// triangle (prev, row, next) faces -up whenever the
// section ascends along +right. Sections that ascend
// are therefore wound the other way, so every ground
// ribbon ends up facing +up.
func strip(samples []sample, section func(s *sample) [][2]float64, uvScale float64, present []bool) *meshBuilder {
	m := &meshBuilder{}
	var prev []uint32
	prevOK := false
	for i := range samples {
		s := &samples[i]
		ok := present == nil || present[i]
		sec := section(s)
		flip := len(sec) > 1 && sec[len(sec)-1][0] > sec[0][0]
		row := make([]uint32, len(sec))
		if ok {
			for j, c := range sec {
				p := s.pos.add(s.right.scale(c[0])).add(s.up.scale(c[1]))
				var uv *[2]float32
				if uvScale > 0 {
					uv = &[2]float32{float32(s.arcLen / uvScale), float32(c[0]/uvScale + 0.5)}
				}
				row[j] = m.vertex(p, s.up, uv)
			}
			if prevOK {
				for j := 0; j+1 < len(sec); j++ {
					if flip {
						m.quad(prev[j], prev[j+1], row[j+1], row[j])
					} else {
						m.quad(prev[j], row[j], row[j+1], prev[j+1])
					}
				}
			}
		}
		prev, prevOK = row, ok
	}
	return m
}

// buildRoad builds the asphalt ribbon.
func buildRoad(samples []sample) *meshBuilder {
	return strip(samples, func(s *sample) [][2]float64 {
		return [][2]float64{{-s.half, 0}, {s.half, 0}}
	}, 6, nil)
}

// buildShoulder builds the dirt shoulders on both sides.
func buildShoulder(samples []sample) *meshBuilder {
	m := &meshBuilder{}
	for _, side := range []float64{-1, 1} {
		part := strip(samples, func(s *sample) [][2]float64 {
			return [][2]float64{{side * s.half, 0}, {side * s.shoulder, -shoulderDip}}
		}, 5, nil)
		// Rebase indices and merge.
		base := uint32(len(m.pos) / 3)
		m.pos = append(m.pos, part.pos...)
		m.normal = append(m.normal, part.normal...)
		m.uv = append(m.uv, part.uv...)
		for _, ix := range part.idx {
			m.idx = append(m.idx, ix+base)
		}
	}
	return m
}

// buildLines builds the painted lines: continuous edge
// lines and a dashed centre line, floating a centimetre
// above the asphalt in the road frame.
func buildLines(samples []sample) (edge, centre *meshBuilder) {
	edge = &meshBuilder{}
	for _, side := range []float64{-1, 1} {
		part := strip(samples, func(s *sample) [][2]float64 {
			return [][2]float64{{side * (s.half - 0.32), 0.012}, {side * (s.half - 0.18), 0.012}}
		}, 0, nil)
		base := uint32(len(edge.pos) / 3)
		edge.pos = append(edge.pos, part.pos...)
		edge.normal = append(edge.normal, part.normal...)
		for _, ix := range part.idx {
			edge.idx = append(edge.idx, ix+base)
		}
	}
	// Dashed centre line: 3 m dash, 4.5 m gap.
	centre = &meshBuilder{}
	inDash := func(s float64) bool { return math.Mod(s, 7.5) < 3.0 }
	var prev [2]uint32
	prevOK := false
	for _, s := range samples {
		ok := inDash(s.arcLen)
		var row [2]uint32
		if ok {
			for j, off := range []float64{-0.09, 0.09} {
				p := s.pos.add(s.right.scale(off)).add(s.up.scale(0.012))
				row[j] = centre.vertex(p, s.up, nil)
			}
			if prevOK {
				centre.quad(prev[0], row[0], row[1], prev[1])
			}
		}
		prev, prevOK = row, ok
	}
	return edge, centre
}

// buildBar builds a start/finish line: a thin box top
// across the road at the given sample.
func buildBar(samples []sample, at int) *meshBuilder {
	m := &meshBuilder{}
	s := samples[at]
	halfW := s.half + 0.4
	halfD := 0.3
	var corners []uint32
	for _, sx := range []float64{-1, 1} {
		for _, sz := range []float64{-1, 1} {
			p := s.pos.add(s.right.scale(sx * halfW)).add(s.tan.scale(sz * halfD))
			p.y = s.pos.y + 0.02
			uv := &[2]float32{float32((sx + 1) / 2), float32((sz + 1) / 2)}
			corners = append(corners, m.vertex(p, vec3{0, 1, 0}, uv))
		}
	}
	m.idx = append(m.idx, corners[0], corners[1], corners[3], corners[0], corners[3], corners[2])
	return m
}

// ----------------------------------------------------------------
// Terrain heightfield.

// uphillG is the plan direction the slope face rises
// toward: the ladder stacks toward -Z.
var uphillG = vec3{0, 0, -1}

// Debug probe for the terrain height blend (set by
// the -probex/-probez flags in main).
var probeSet bool
var probeX, probeZ float64

// benchHalf is the half-width of the level bench the
// road sits on: the terrain follows the road's lower
// edge (minus a small step) out to this distance, and
// only beyond it does the mountainside rise or fall.
// At 7 m the uphill slope face stands ~4 m behind the
// asphalt edge instead of crowding the shoulder.
const benchHalf = 7.0

// blendReach is how far beyond the closest sample's
// distance the terrain height blend may reach (see
// heightAt): a few metres of along-road smoothing,
// never far enough to touch another part of the
// course.
const blendReach = 3.5

type terrain struct {
	minX, minZ float64
	cell       float64
	nx, nz     int
	heights    []float64
}

func buildTerrain(samples []sample, si *sampleIndex) *terrain {
	minX, minZ := math.Inf(1), math.Inf(1)
	maxX, maxZ := math.Inf(-1), math.Inf(-1)
	for _, s := range samples {
		minX = math.Min(minX, s.pos.x)
		maxX = math.Max(maxX, s.pos.x)
		minZ = math.Min(minZ, s.pos.z)
		maxZ = math.Max(maxZ, s.pos.z)
	}
	const margin = 110.0
	const cell = 4.0
	minX -= margin
	minZ -= margin
	maxX += margin
	maxZ += margin
	t := &terrain{
		minX: minX, minZ: minZ, cell: cell,
		nx: int(math.Ceil((maxX-minX)/cell)) + 1,
		nz: int(math.Ceil((maxZ-minZ)/cell)) + 1,
	}
	candidate := func(s *sample, px, pz float64) (h, dist float64) {
		dx, dz := px-s.pos.x, pz-s.pos.z
		rh := vec3{s.right.x, 0, s.right.z}.unit()
		th := vec3{s.tan.x, 0, s.tan.z}.unit()
		side := dx*rh.x + dz*rh.z
		along := dx*th.x + dz*th.z
		dist = math.Hypot(side, along)
		minEdge := math.Min(s.edgeL, s.edgeR)
		absSide := math.Abs(side)
		if absSide <= s.bench {
			return minEdge - 0.25, dist
		}
		base := s.edgeR
		if side < 0 {
			base = s.edgeL
		}
		sideDir := rh.scale(math.Copysign(1, side))
		uphill := dot(sideDir, uphillG) > 0
		excess := absSide - s.bench
		var slope float64
		if uphill {
			slope = base + 30*(1-math.Exp(-excess/26))
		} else {
			slope = base - 36*(1-math.Exp(-excess/30))
		}
		tt := smoothstep(s.bench, s.bench+9, absSide)
		return (minEdge-0.25)*(1-tt) + slope*tt, dist
	}
	heightAt := func(px, pz float64) float64 {
		cx, cz := int(math.Floor(px/hashCell)), int(math.Floor(pz/hashCell))
		type cand struct {
			h, d float64
			idx  int
		}
		var cands []cand
		dmin := math.Inf(1)
		// Collect ring by ring until a whole ring lies
		// beyond the blend cutoff (dmin+blendReach):
		// stopping at the first non-empty cell (20 m)
		// can leave only a foreign road's samples in
		// the set when the local road passes through
		// the next cell.
		for ring := 0; ring <= 4; ring++ {
			for gx := cx - ring; gx <= cx+ring; gx++ {
				for gz := cz - ring; gz <= cz+ring; gz++ {
					if ring > 0 && gx > cx-ring && gx < cx+ring && gz > cz-ring && gz < cz+ring {
						continue
					}
					for _, idx := range si.hash[[2]int{gx, gz}] {
						h, d := candidate(&samples[idx], px, pz)
						if d > 80 {
							continue
						}
						cands = append(cands, cand{h, d, idx})
						dmin = math.Min(dmin, d)
					}
				}
			}
			if float64(ring)*hashCell > dmin+blendReach {
				break
			}
		}
		if len(cands) == 0 {
			bi, _, _ := si.nearest(px, pz)
			h, _ := candidate(&samples[bi], px, pz)
			return h
		}
		// Blend only the samples near the closest one.
		// Shepard weights over every sample within 60 m
		// let the neighbouring traverse of a hairpin
		// stack (a whole road 20-odd metres upslope)
		// drag the terrain up through the local road.
		// The reach has to stay small: distinct parts
		// of the course pass within ~11 m of each other
		// in plan (the first return traverse runs just
		// north of the start straight, 47 m above it),
		// so the blend may only smooth a few metres
		// along the local road.
		var sumW, sumH float64
		for _, c := range cands {
			if c.d > dmin+blendReach {
				continue
			}
			w := 1 / (c.d*c.d + 4)
			sumW += w
			sumH += w * c.h
		}
		if probeSet && math.Abs(px-probeX) < 2.1 && math.Abs(pz-probeZ) < 2.1 {
			fmt.Printf("probe (%.1f, %.1f): dmin %.1f, blended %.2f\n", px, pz, dmin, sumH/sumW)
			for _, c := range cands {
				if c.d <= dmin+12 {
					s := samples[c.idx]
					fmt.Printf("  sample %d (arc %.0f, pos %.1f, %.1f, %.1f): h %.2f d %.1f\n",
						c.idx, s.arcLen, s.pos.x, s.pos.y, s.pos.z, c.h, c.d)
				}
			}
		}
		return sumH / sumW
	}
	t.heights = make([]float64, t.nx*t.nz)
	for j := 0; j < t.nz; j++ {
		for i := 0; i < t.nx; i++ {
			t.heights[j*t.nx+i] = heightAt(t.minX+float64(i)*cell, t.minZ+float64(j)*cell)
		}
	}
	return t
}

func smoothstep(a, b, x float64) float64 {
	if x <= a {
		return 0
	}
	if x >= b {
		return 1
	}
	t := (x - a) / (b - a)
	return t * t * (3 - 2*t)
}

// HeightAt samples the finished heightfield with
// bilinear interpolation.
func (t *terrain) HeightAt(px, pz float64) float64 {
	fx := (px - t.minX) / t.cell
	fz := (pz - t.minZ) / t.cell
	i := int(math.Floor(fx))
	j := int(math.Floor(fz))
	i = max(0, min(t.nx-2, i))
	j = max(0, min(t.nz-2, j))
	tx, tz := fx-float64(i), fz-float64(j)
	tx = math.Max(0, math.Min(1, tx))
	tz = math.Max(0, math.Min(1, tz))
	h00 := t.heights[j*t.nx+i]
	h10 := t.heights[j*t.nx+i+1]
	h01 := t.heights[(j+1)*t.nx+i]
	h11 := t.heights[(j+1)*t.nx+i+1]
	return (h00*(1-tx)+h10*tx)*(1-tz) + (h01*(1-tx)+h11*tx)*tz
}

func (t *terrain) buildMesh() *meshBuilder {
	m := &meshBuilder{}
	idx := func(i, j int) uint32 { return uint32(j*t.nx + i) }
	for j := 0; j < t.nz; j++ {
		for i := 0; i < t.nx; i++ {
			x := t.minX + float64(i)*t.cell
			z := t.minZ + float64(j)*t.cell
			h := t.heights[j*t.nx+i]
			hl := t.heights[j*t.nx+max(0, i-1)]
			hr := t.heights[j*t.nx+min(t.nx-1, i+1)]
			hd := t.heights[max(0, j-1)*t.nx+i]
			hu := t.heights[min(t.nz-1, j+1)*t.nx+i]
			n := vec3{-(hr - hl) / (2 * t.cell), 1, -(hu - hd) / (2 * t.cell)}.unit()
			uv := &[2]float32{float32(x / 7), float32(z / 7)}
			m.vertex(vec3{x, h, z}, n, uv)
		}
	}
	for j := 0; j+1 < t.nz; j++ {
		for i := 0; i+1 < t.nx; i++ {
			m.quad(idx(i, j), idx(i, j+1), idx(i+1, j+1), idx(i+1, j))
		}
	}
	return m
}

// ----------------------------------------------------------------
// Guardrails: present only where the ground falls away.
//
// For each sample and side, the terrain height ~7 m
// beyond the shoulder edge is compared with the road
// edge: a drop of more than 1.3 m means a guardrail.
// The raw mask is cleaned into runs (short gaps filled,
// short runs dropped) so rails do not flicker.

func railPresence(samples []sample, terr *terrain) (left, right []bool) {
	n := len(samples)
	raw := make([][2]bool, n)
	for i, s := range samples {
		rh := vec3{s.right.x, 0, s.right.z}.unit()
		for k, side := range []float64{-1, 1} {
			px := s.pos.x + rh.x*side*(s.shoulder+7)
			pz := s.pos.z + rh.z*side*(s.shoulder+7)
			edge := s.edgeR
			if side < 0 {
				edge = s.edgeL
			}
			drop := edge - terr.HeightAt(px, pz)
			raw[i][k] = drop > 1.3
		}
	}
	clean := func(get func(i int) bool) []bool {
		out := make([]bool, n)
		for i := range out {
			out[i] = get(i)
		}
		// Fill gaps shorter than 12 m.
		for i := 0; i < n; {
			if out[i] {
				i++
				continue
			}
			j := i
			for j < n && !out[j] {
				j++
			}
			if i > 0 && j < n && j-i < 12 {
				for k := i; k < j; k++ {
					out[k] = true
				}
			}
			i = j
		}
		// Drop runs shorter than 15 m.
		for i := 0; i < n; {
			if !out[i] {
				i++
				continue
			}
			j := i
			for j < n && out[j] {
				j++
			}
			if j-i < 15 {
				for k := i; k < j; k++ {
					out[k] = false
				}
			}
			i = j
		}
		return out
	}
	left = clean(func(i int) bool { return raw[i][0] })
	right = clean(func(i int) bool { return raw[i][1] })
	return left, right
}

// boxStrip builds a closed box-section ribbon following
// the samples where present is true: the section is a
// loop of (offset, height) points, wrapped around.
func boxStrip(samples []sample, section func(s *sample) [][2]float64, present []bool) *meshBuilder {
	m := &meshBuilder{}
	var prev []uint32
	prevOK := false
	for i := range samples {
		s := &samples[i]
		ok := present == nil || present[i]
		sec := section(s)
		row := make([]uint32, len(sec))
		if ok {
			for j, c := range sec {
				p := s.pos.add(s.right.scale(c[0])).add(s.up.scale(c[1]))
				row[j] = m.vertex(p, s.up, nil)
			}
			if prevOK {
				for j := range sec {
					j2 := (j + 1) % len(sec)
					m.quad(prev[j], row[j], row[j2], prev[j2])
				}
			}
		}
		prev, prevOK = row, ok
	}
	return m
}

// addBox adds a flat-shaded box (no bottom face) in the
// given frame: centre at origin + right*off, spanning
// +-halfR along right, +-halfT along tan, y0..y1 along
// up.
func addBox(m *meshBuilder, origin, right, tan, up vec3, off, halfR, halfT, y0, y1 float64) {
	c := origin.add(right.scale(off))
	corners := func(sr, st float64, y float64) vec3 {
		return c.add(right.scale(sr * halfR)).add(tan.scale(st * halfT)).add(up.scale(y))
	}
	face := func(a, b, cc, d vec3, n vec3) {
		ia := m.vertex(a, n, nil)
		ib := m.vertex(b, n, nil)
		ic := m.vertex(cc, n, nil)
		id := m.vertex(d, n, nil)
		m.quad(ia, ib, ic, id)
	}
	// +right, -right, +tan, -tan, top.
	face(corners(1, -1, y0), corners(1, 1, y0), corners(1, 1, y1), corners(1, -1, y1), right)
	face(corners(-1, 1, y0), corners(-1, -1, y0), corners(-1, -1, y1), corners(-1, 1, y1), right.scale(-1))
	face(corners(1, 1, y0), corners(-1, 1, y0), corners(-1, 1, y1), corners(1, 1, y1), tan)
	face(corners(-1, -1, y0), corners(1, -1, y0), corners(1, -1, y1), corners(-1, -1, y1), tan.scale(-1))
	face(corners(-1, -1, y1), corners(1, -1, y1), corners(1, 1, y1), corners(-1, 1, y1), up)
}

// buildGuardrail builds one side's guardrail: a metal
// band (closed box strip, 0.38..0.74 m) on posts every
// ~4 m, only where present.
func buildGuardrail(samples []sample, side float64, present []bool) *meshBuilder {
	m := boxStrip(samples, func(s *sample) [][2]float64 {
		rail := s.shoulder - (shoulderOut - railOff)
		section := [][2]float64{
			{side * (rail + 0.07), 0.38},
			{side * (rail + 0.07), 0.74},
			{side * (rail - 0.07), 0.74},
			{side * (rail - 0.07), 0.38},
		}
		if side < 0 {
			// The loop must wind the same way around
			// the box on both sides, or the left
			// rail's faces point into the box and
			// physics ignores them.
			for i, j := 0, len(section)-1; i < j; i, j = i+1, j-1 {
				section[i], section[j] = section[j], section[i]
			}
		}
		return section
	}, present)
	// Posts.
	for i, s := range samples {
		if !present[i] || i%4 != 0 {
			continue
		}
		addBox(m, s.pos, s.right, s.tan, s.up, side*(s.shoulder-(shoulderOut-railOff)), 0.07, 0.07, -0.05, 0.45)
	}
	return m
}

// buildBarrier closes the road across at the given
// sample: a guardrail-height box spanning the road
// and shoulders on two posts. Barriers are their own
// collidable nodes, so the car physically cannot
// leave the course there. Used behind the spawn
// (course start) and at the end of the run-off.
func buildBarrier(samples []sample, at int) *meshBuilder {
	m := &meshBuilder{}
	s := samples[at]
	addBox(m, s.pos, s.right, s.tan, s.up, 0, s.shoulder+0.4, 0.18, -0.15, 0.8)
	addBox(m, s.pos, s.right, s.tan, s.up, -(s.shoulder - 0.2), 0.09, 0.09, -0.15, 0.85)
	addBox(m, s.pos, s.right, s.tan, s.up, s.shoulder-0.2, 0.09, 0.09, -0.15, 0.85)
	return m
}

// ----------------------------------------------------------------
// Trees: low-poly conifers (trunk box + two cones),
// scattered deterministically over the slopes away from
// the road.

func addCone(m *meshBuilder, base vec3, radius, height float64, segs int) {
	apex := base.add(vec3{0, height, 0})
	ring := make([]uint32, segs)
	for k := 0; k < segs; k++ {
		a := float64(k) / float64(segs) * 2 * math.Pi
		dir := vec3{math.Cos(a), 0, math.Sin(a)}
		p := base.add(dir.scale(radius))
		n := dir.scale(height).add(vec3{0, radius, 0}).unit()
		ring[k] = m.vertex(p, n, nil)
	}
	ai := m.vertex(apex, vec3{0, 1, 0}, nil)
	for k := 0; k < segs; k++ {
		k2 := (k + 1) % segs
		m.idx = append(m.idx, ring[k], ai, ring[k2])
	}
}

func buildTrees(samples []sample, si *sampleIndex, terr *terrain) (trunks, crowns *meshBuilder, count int) {
	trunks = &meshBuilder{}
	crowns = &meshBuilder{}
	rng := rand.New(rand.NewSource(20261129))
	minX, maxX := terr.minX+10, terr.minX+float64(terr.nx-1)*terr.cell-10
	minZ, maxZ := terr.minZ+10, terr.minZ+float64(terr.nz-1)*terr.cell-10
	for attempts := 0; attempts < 8000 && count < 420; attempts++ {
		x := minX + rng.Float64()*(maxX-minX)
		z := minZ + rng.Float64()*(maxZ-minZ)
		bi, side, dist := si.nearest(x, z)
		clear := samples[bi].shoulder + 3.2
		if dist < clear || dist > 55 || math.Abs(side) < clear {
			continue
		}
		// Slope check from the heightfield gradient.
		e := 1.5
		gx := (terr.HeightAt(x+e, z) - terr.HeightAt(x-e, z)) / (2 * e)
		gz := (terr.HeightAt(x, z+e) - terr.HeightAt(x, z-e)) / (2 * e)
		if math.Hypot(gx, gz) > 1.05 {
			continue
		}
		y := terr.HeightAt(x, z) - 0.15
		scale := 0.85 + rng.Float64()*0.75
		yaw := rng.Float64() * 2 * math.Pi
		right := vec3{math.Cos(yaw), 0, math.Sin(yaw)}
		tan := vec3{-math.Sin(yaw), 0, math.Cos(yaw)}
		base := vec3{x, y, z}
		addBox(trunks, base, right, tan, vec3{0, 1, 0}, 0, 0.11*scale, 0.11*scale, 0, 1.6*scale)
		addCone(crowns, base.add(vec3{0, 1.3 * scale, 0}), 1.5*scale, 2.7*scale, 7)
		addCone(crowns, base.add(vec3{0, 2.9 * scale, 0}), 1.05*scale, 2.1*scale, 7)
		count++
	}
	return trunks, crowns, count
}

// ----------------------------------------------------------------
// GLB writing. The asphalt texture and the Track /
// StartLine materials come from the reference GLB; the
// grass and dirt textures are the embedded CC0 assets.

type glbParts struct {
	sampler      json.RawMessage
	trackMat     json.RawMessage
	startLineMat json.RawMessage
	asphaltPNG   []byte
}

func readReference(path string) (*glbParts, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 20 || string(data[0:4]) != "glTF" {
		return nil, fmt.Errorf("not a GLB")
	}
	jsonLen := int(binary.LittleEndian.Uint32(data[12:16]))
	var doc struct {
		Materials []json.RawMessage `json:"materials"`
		Samplers  []json.RawMessage `json:"samplers"`
		Images    []struct {
			BufferView int `json:"bufferView"`
		} `json:"images"`
		BufferViews []struct {
			ByteOffset int `json:"byteOffset"`
			ByteLength int `json:"byteLength"`
		} `json:"bufferViews"`
	}
	if err := json.Unmarshal(data[20:20+jsonLen], &doc); err != nil {
		return nil, err
	}
	binStart := 20 + jsonLen + 8
	parts := &glbParts{}
	if len(doc.Samplers) > 0 {
		parts.sampler = doc.Samplers[0]
	}
	// Materials and images are looked up by name, so the
	// reference may be the original Blender course or a
	// previously generated one.
	matByName := func(prefix string) (json.RawMessage, error) {
		for _, raw := range doc.Materials {
			var m struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &m); err == nil && len(m.Name) >= len(prefix) && m.Name[:len(prefix)] == prefix {
				return raw, nil
			}
		}
		return nil, fmt.Errorf("material %q not found in reference", prefix)
	}
	parts.startLineMat, err = matByName("StartLine")
	if err != nil {
		return nil, err
	}
	trackRaw, err := matByName("Track")
	if err != nil {
		return nil, err
	}
	// Track material, with its texture repointed at
	// texture index 0 in the new file.
	var tm map[string]any
	if err := json.Unmarshal(trackRaw, &tm); err != nil {
		return nil, err
	}
	tm["pbrMetallicRoughness"].(map[string]any)["baseColorTexture"] = map[string]any{"index": 0}
	parts.trackMat, _ = json.Marshal(tm)
	// Image names live in the raw JSON; re-decode with
	// names to find the asphalt texture.
	imgIdx := -1
	var doc2 struct {
		Images []struct {
			BufferView int    `json:"bufferView"`
			Name       string `json:"name"`
		} `json:"images"`
	}
	if err := json.Unmarshal(data[20:20+jsonLen], &doc2); err != nil {
		return nil, err
	}
	for _, im := range doc2.Images {
		if im.Name == "asphalt" {
			imgIdx = im.BufferView
		}
	}
	if imgIdx < 0 {
		return nil, fmt.Errorf("asphalt image not found in reference")
	}
	bv := doc.BufferViews[imgIdx]
	parts.asphaltPNG = data[binStart+bv.ByteOffset : binStart+bv.ByteOffset+bv.ByteLength]
	return parts, nil
}

func flatMat(name string, r, g, b, metallic, roughness float64) json.RawMessage {
	m := map[string]any{
		"name":        name,
		"doubleSided": true,
		"pbrMetallicRoughness": map[string]any{
			"baseColorFactor": []float64{r, g, b, 1},
			"metallicFactor":  metallic,
			"roughnessFactor": roughness,
		},
	}
	out, _ := json.Marshal(m)
	return out
}

func texMat(name string, texIdx int) json.RawMessage {
	m := map[string]any{
		"name":        name,
		"doubleSided": true,
		"pbrMetallicRoughness": map[string]any{
			"baseColorTexture": map[string]any{"index": texIdx},
			"metallicFactor":   0.0,
			"roughnessFactor":  0.9,
		},
	}
	out, _ := json.Marshal(m)
	return out
}

type glbWriter struct{ bin []byte }

func (w *glbWriter) addView(data []byte) int {
	for len(w.bin)%4 != 0 {
		w.bin = append(w.bin, 0)
	}
	off := len(w.bin)
	w.bin = append(w.bin, data...)
	return off
}

func floatsToBytes(f []float32) []byte {
	b := make([]byte, 4*len(f))
	for i, v := range f {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(v))
	}
	return b
}

func uintsToBytes(u []uint32) []byte {
	b := make([]byte, 4*len(u))
	for i, v := range u {
		binary.LittleEndian.PutUint32(b[4*i:], v)
	}
	return b
}

type gltfNode struct {
	Name       string
	Collidable bool
}

func writeGLB(path string, parts *glbParts, nodes []gltfNode, meshes []*meshBuilder, meshMats []int) error {
	w := &glbWriter{}
	type bv struct {
		Buffer  int `json:"buffer"`
		ByteOff int `json:"byteOffset"`
		ByteLen int `json:"byteLength"`
		Target  int `json:"target,omitempty"`
	}
	type acc struct {
		BufferView int       `json:"bufferView"`
		Component  int       `json:"componentType"`
		Count      int       `json:"count"`
		Type       string    `json:"type"`
		Min        []float64 `json:"min,omitempty"`
		Max        []float64 `json:"max,omitempty"`
	}
	var bufferViews []bv
	var accessors []acc
	addBuffer := func(data []byte, target int) int {
		off := w.addView(data)
		bufferViews = append(bufferViews, bv{Buffer: 0, ByteOff: off, ByteLen: len(data), Target: target})
		return len(bufferViews) - 1
	}
	images := [][]byte{parts.asphaltPNG, grassPNG, dirtPNG}
	var imageViews []int
	for _, png := range images {
		imageViews = append(imageViews, addBuffer(png, 0))
	}
	type prim struct {
		Attributes map[string]int `json:"attributes"`
		Indices    int            `json:"indices"`
		Material   int            `json:"material"`
	}
	type gltfMesh struct {
		Name       string         `json:"name"`
		Primitives []prim         `json:"primitives"`
		Extras     map[string]int `json:"extras,omitempty"`
	}
	var gltfMeshes []gltfMesh
	for mi, m := range meshes {
		posView := addBuffer(floatsToBytes(m.pos), 34962)
		minP := []float64{math.Inf(1), math.Inf(1), math.Inf(1)}
		maxP := []float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
		for i := 0; i < len(m.pos); i += 3 {
			for k := 0; k < 3; k++ {
				v := float64(m.pos[i+k])
				minP[k] = math.Min(minP[k], v)
				maxP[k] = math.Max(maxP[k], v)
			}
		}
		accessors = append(accessors, acc{BufferView: posView, Component: 5126, Count: len(m.pos) / 3, Type: "VEC3", Min: minP, Max: maxP})
		posAcc := len(accessors) - 1
		norView := addBuffer(floatsToBytes(m.normal), 34962)
		accessors = append(accessors, acc{BufferView: norView, Component: 5126, Count: len(m.normal) / 3, Type: "VEC3"})
		norAcc := len(accessors) - 1
		attrs := map[string]int{"POSITION": posAcc, "NORMAL": norAcc}
		if len(m.uv) > 0 {
			uvView := addBuffer(floatsToBytes(m.uv), 34962)
			accessors = append(accessors, acc{BufferView: uvView, Component: 5126, Count: len(m.uv) / 2, Type: "VEC2"})
			attrs["TEXCOORD_0"] = len(accessors) - 1
		}
		idxView := addBuffer(uintsToBytes(m.idx), 34963)
		accessors = append(accessors, acc{BufferView: idxView, Component: 5125, Count: len(m.idx), Type: "SCALAR"})
		idxAcc := len(accessors) - 1
		gm := gltfMesh{
			Name:       nodes[mi].Name,
			Primitives: []prim{{Attributes: attrs, Indices: idxAcc, Material: meshMats[mi]}},
		}
		if nodes[mi].Collidable {
			gm.Extras = map[string]int{"collidable": 1}
		}
		gltfMeshes = append(gltfMeshes, gm)
	}
	// Materials: 0 Infield(grass), 1 StartLine, 2 Track,
	// 3 Shoulder(dirt), 4 Guardrail, 5 RoadLine,
	// 6 TreeTrunk, 7 TreeCrown.
	materials := []json.RawMessage{
		texMat("Infield", 1),
		parts.startLineMat,
		parts.trackMat,
		texMat("Shoulder", 2),
		flatMat("Guardrail", 0.62, 0.64, 0.66, 0.35, 0.5),
		flatMat("RoadLine", 0.92, 0.92, 0.90, 0.0, 0.85),
		flatMat("TreeTrunk", 0.30, 0.21, 0.13, 0.0, 0.95),
		flatMat("TreeCrown", 0.13, 0.27, 0.11, 0.0, 0.95),
	}
	type gltfNodeOut struct {
		Name   string         `json:"name"`
		Mesh   *int           `json:"mesh,omitempty"`
		Extras map[string]int `json:"extras,omitempty"`
	}
	var outNodes []gltfNodeOut
	var sceneNodes []int
	for i, n := range nodes {
		mi := i
		on := gltfNodeOut{Name: n.Name, Mesh: &mi}
		if n.Collidable {
			on.Extras = map[string]int{"collidable": 1}
		}
		outNodes = append(outNodes, on)
		sceneNodes = append(sceneNodes, i)
	}
	doc := map[string]any{
		"asset":     map[string]any{"version": "2.0", "generator": "coursegen"},
		"scene":     0,
		"scenes":    []any{map[string]any{"name": "Scene", "nodes": sceneNodes}},
		"nodes":     outNodes,
		"meshes":    gltfMeshes,
		"materials": materials,
		"textures": []any{
			map[string]any{"sampler": 0, "source": 0},
			map[string]any{"sampler": 0, "source": 1},
			map[string]any{"sampler": 0, "source": 2},
		},
		"samplers": []any{parts.sampler},
		"images": []any{
			map[string]any{"bufferView": imageViews[0], "mimeType": "image/png", "name": "asphalt"},
			map[string]any{"bufferView": imageViews[1], "mimeType": "image/png", "name": "grass"},
			map[string]any{"bufferView": imageViews[2], "mimeType": "image/png", "name": "dirt"},
		},
		"bufferViews": bufferViews,
		"accessors":   accessors,
		"buffers":     []any{map[string]any{"byteLength": len(w.bin)}},
	}
	jsonBytes, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	for len(jsonBytes)%4 != 0 {
		jsonBytes = append(jsonBytes, ' ')
	}
	binChunk := w.bin
	for len(binChunk)%4 != 0 {
		binChunk = append(binChunk, 0)
	}
	total := 12 + 8 + len(jsonBytes) + 8 + len(binChunk)
	out := make([]byte, 0, total)
	hdr := make([]byte, 12)
	copy(hdr[0:4], "glTF")
	binary.LittleEndian.PutUint32(hdr[4:8], 2)
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(total))
	out = append(out, hdr...)
	chunkHdr := make([]byte, 8)
	binary.LittleEndian.PutUint32(chunkHdr[0:4], uint32(len(jsonBytes)))
	copy(chunkHdr[4:8], "JSON")
	out = append(out, chunkHdr...)
	out = append(out, jsonBytes...)
	binary.LittleEndian.PutUint32(chunkHdr[0:4], uint32(len(binChunk)))
	copy(chunkHdr[4:8], "BIN\x00")
	out = append(out, chunkHdr...)
	out = append(out, binChunk...)
	return os.WriteFile(path, out, 0o644)
}

// ----------------------------------------------------------------
// Preview plot (top view + elevation profile) as a PNG,
// with guardrail runs in orange and trees as green dots.

func writePreview(path string, samples []sample, terr *terrain, railL, railR []bool, treePts [][2]float64) error {
	const W, H = 1100, 760
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{24, 26, 24, 255}}, image.Point{}, draw.Src)
	minX, maxX := terr.minX, terr.minX+float64(terr.nx-1)*terr.cell
	minZ, maxZ := terr.minZ, terr.minZ+float64(terr.nz-1)*terr.cell
	mapH := H - 130
	sx := func(x float64) int { return int((x-minX)/(maxX-minX)*float64(W-20)) + 10 }
	sz := func(z float64) int { return int((z-minZ)/(maxZ-minZ)*float64(mapH-20)) + 10 }
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, h := range terr.heights {
		minY = math.Min(minY, h)
		maxY = math.Max(maxY, h)
	}
	for j := 0; j < terr.nz; j += 2 {
		for i := 0; i < terr.nx; i += 2 {
			h := terr.heights[j*terr.nx+i]
			t := (h - minY) / (maxY - minY)
			c := color.RGBA{uint8(30 + 60*t), uint8(70 + 60*t), uint8(30 + 30*t), 255}
			img.Set(sx(terr.minX+float64(i)*terr.cell), sz(terr.minZ+float64(j)*terr.cell), c)
		}
	}
	for _, tp := range treePts {
		img.Set(sx(tp[0]), sz(tp[1]), color.RGBA{40, 200, 40, 255})
	}
	white := color.RGBA{240, 240, 240, 255}
	orange := color.RGBA{255, 150, 40, 255}
	for i := 1; i < len(samples); i++ {
		drawLine(img, sx(samples[i-1].pos.x), sz(samples[i-1].pos.z), sx(samples[i].pos.x), sz(samples[i].pos.z), white)
		if railL[i] || railR[i] {
			img.Set(sx(samples[i].pos.x), sz(samples[i].pos.z), orange)
		}
	}
	mark := func(s sample, c color.Color) {
		for dx := -4; dx <= 4; dx++ {
			for dy := -4; dy <= 4; dy++ {
				img.Set(sx(s.pos.x)+dx, sz(s.pos.z)+dy, c)
			}
		}
	}
	mark(samples[10], color.RGBA{60, 255, 60, 255})
	mark(samples[len(samples)-10], color.RGBA{255, 60, 60, 255})
	base := H - 110
	maxLen := samples[len(samples)-1].arcLen
	for _, s := range samples {
		x := int(s.arcLen/maxLen*float64(W-20)) + 10
		y := base + 80 - int((s.pos.y-minY)/(maxY-minY)*75)
		img.Set(x, y, white)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func drawLine(img *image.RGBA, x0, y0, x1, y1 int, c color.Color) {
	dx, dy := math.Abs(float64(x1-x0)), math.Abs(float64(y1-y0))
	steps := int(math.Max(dx, dy))
	if steps == 0 {
		img.Set(x0, y0, c)
		return
	}
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		img.Set(int(float64(x0)+(float64(x1-x0))*t), int(float64(y0)+(float64(y1-y0))*t), c)
	}
}

// ----------------------------------------------------------------

func main() {
	ref := flag.String("ref", "resources/raw/models/course.glb", "reference GLB for the asphalt texture and materials")
	out := flag.String("out", "resources/raw/models/course.glb", "output GLB")
	preview := flag.String("preview", "", "optional preview PNG path")
	probex := flag.Float64("probex", 0, "debug: terrain probe X (with -probez)")
	probez := flag.Float64("probez", 0, "debug: terrain probe Z (with -probex)")
	flag.Parse()
	if *probex != 0 || *probez != 0 {
		probeSet, probeX, probeZ = true, *probex, *probez
	}

	parts, err := readReference(*ref)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read reference:", err)
		os.Exit(1)
	}
	samples := buildCenterline()
	si := newSampleIndex(samples)
	terr := buildTerrain(samples, si)
	railL, railR := railPresence(samples, terr)
	// The start pocket is fenced on both sides for its
	// first ~25 m regardless of the drop test, and a
	// barrier closes the road behind the spawn (see
	// buildBarrier): the car starts there and should
	// not be able to leave backwards. The run-off past
	// the goal is fenced the same way, with its own
	// barrier at the very end.
	totalArc := samples[len(samples)-1].arcLen
	for i, s := range samples {
		if i < 25 || s.arcLen >= totalArc-70 {
			railL[i] = true
			railR[i] = true
		}
	}
	trunks, crowns, treeCount := buildTrees(samples, si, terr)
	// Tree positions for the preview: rebuild the point
	// list from the trunk vertices is overkill; the
	// preview marks rails and the road, trees are dense
	// enough to skip.
	road := buildRoad(samples)
	shoulder := buildShoulder(samples)
	terrainMesh := terr.buildMesh()
	guardL := buildGuardrail(samples, -1, railL)
	guardR := buildGuardrail(samples, 1, railR)
	startBarrier := buildBarrier(samples, 1)
	endBarrier := buildBarrier(samples, len(samples)-2)
	edgeLines, centreLine := buildLines(samples)
	startBar := buildBar(samples, 6)
	// The goal line sits where the run-off begins.
	finishIdx := len(samples) - 1
	for i, s := range samples {
		if s.arcLen >= totalArc-70 {
			finishIdx = i
			break
		}
	}
	finishBar := buildBar(samples, finishIdx)

	nodes := []gltfNode{
		{Name: "Track", Collidable: true},
		{Name: "Shoulder", Collidable: true},
		{Name: "Infield", Collidable: true},
		{Name: "GuardrailLeft", Collidable: true},
		{Name: "GuardrailRight", Collidable: true},
		{Name: "EdgeLines"},
		{Name: "CenterLine"},
		{Name: "TreeTrunks"},
		{Name: "TreeCrowns"},
		{Name: "StartLine"},
		{Name: "FinishLine"},
		{Name: "StartBarrier", Collidable: true},
		{Name: "EndBarrier", Collidable: true},
	}
	meshes := []*meshBuilder{road, shoulder, terrainMesh, guardL, guardR, edgeLines, centreLine, trunks, crowns, startBar, finishBar, startBarrier, endBarrier}
	// Materials: 0 Infield, 1 StartLine, 2 Track,
	// 3 Shoulder, 4 Guardrail, 5 RoadLine, 6 Trunk, 7 Crown.
	meshMats := []int{2, 3, 0, 4, 4, 5, 5, 6, 7, 1, 1, 4, 4}
	if err := writeGLB(*out, parts, nodes, meshes, meshMats); err != nil {
		fmt.Fprintln(os.Stderr, "write:", err)
		os.Exit(1)
	}
	if *preview != "" {
		if err := writePreview(*preview, samples, terr, railL, railR, nil); err != nil {
			fmt.Fprintln(os.Stderr, "preview:", err)
			os.Exit(1)
		}
	}
	totalLen := samples[len(samples)-1].arcLen
	gain := samples[len(samples)-1].pos.y - samples[0].pos.y
	spawn := samples[12]
	yawDeg := math.Atan2(spawn.tan.x, spawn.tan.z) * 180 / math.Pi
	railCount, railLC, railRC := 0, 0, 0
	for i := range railL {
		if railL[i] || railR[i] {
			railCount++
		}
		if railL[i] {
			railLC++
		}
		if railR[i] {
			railRC++
		}
	}
	fmt.Printf("guardrail by side: left %.0f%%, right %.0f%%\n",
		float64(railLC)/float64(len(samples))*100, float64(railRC)/float64(len(samples))*100)
	tris := 0
	for _, m := range meshes {
		tris += len(m.idx) / 3
	}
	fmt.Printf("length: %.0f m, elevation gain: %.0f m, samples: %d\n", totalLen, gain, len(samples))
	fmt.Printf("guardrail coverage: %.0f%% of the course, trees: %d, triangles: %d\n",
		float64(railCount)/float64(len(samples))*100, treeCount, tris)
	fmt.Printf("spawn: position (%.2f, %.2f, %.2f), yaw %.1f deg\n",
		spawn.pos.x, spawn.pos.y+0.5, spawn.pos.z, yawDeg)
	maxGrade := 0.0
	for i := 1; i < len(samples); i++ {
		if d := samples[i].pos.y - samples[i-1].pos.y; d > maxGrade {
			maxGrade = d
		}
	}
	fmt.Printf("max smoothed grade: %.1f%%\n", maxGrade*100)
	// Diagnostic: the terrain must never poke through
	// the road. Sample the finished heightfield at both
	// road edges of every course sample and report the
	// worst intrusion (negative means clearance).
	worst := math.Inf(-1)
	worstI, worstSide := -1, 0.0
	for i, s := range samples {
		rh := vec3{s.right.x, 0, s.right.z}.unit()
		for _, side := range []float64{-1, 1} {
			px := s.pos.x + rh.x*side*(s.half-0.1)
			pz := s.pos.z + rh.z*side*(s.half-0.1)
			edge := s.edgeR
			if side < 0 {
				edge = s.edgeL
			}
			if d := terr.HeightAt(px, pz) - edge; d > worst {
				worst, worstI, worstSide = d, i, side
			}
		}
	}
	fmt.Printf("max terrain intrusion at road edge: %.2f m (sample %d, side %.0f, arc %.0f m)\n",
		worst, worstI, worstSide, samples[worstI].arcLen)
	if worst > 0 {
		ws := samples[worstI]
		fmt.Printf("  worst sample pos: (%.1f, %.1f, %.1f) right: (%.2f, %.2f)\n",
			ws.pos.x, ws.pos.y, ws.pos.z, ws.right.x, ws.right.z)
	}
}
