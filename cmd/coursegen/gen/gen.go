// Package gen is the procedural course generator shared
// by every course pattern under cmd/coursegen. A pattern
// (a subpackage such as touge) supplies a Spec — an
// element program plus the parameters that give the
// course its character — and Generate walks it at ~1 m
// steps, banks the road into the corners, and writes a
// GLB in the same format as the Blender-authored
// course.glb it can replace: the "collidable" extras
// marker on the ground and guardrail meshes makes the
// normal asset pack turn them into physics terrain
// exactly like the hand-made course.
//
// The generator builds:
//
//   - an asphalt road with edge lines and a dashed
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
package gen

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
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
// Course patterns: the Spec a pattern supplies.

// Vec3 is a direction in the ground plane (X, Z).
type Vec3 struct{ X, Z float64 }

// Surface selects the road surface texture a
// pattern runs on.
type Surface int

const (
	// Asphalt uses the road texture and materials
	// lifted from the reference GLB.
	Asphalt Surface = iota
	// Dirt uses the embedded dirt texture for the
	// road as well as the shoulders (a gravel stage).
	Dirt
)

// Spec describes one course pattern: the element
// program that lays out the centreline, plus every
// parameter the generator needs beyond the shared
// road-building machinery.
type Spec struct {
	// Layout is the element program (straights and
	// arcs with per-element grades).
	Layout []Element
	// Uphill is the plan direction the slope face
	// rises toward (a unit Vec3).
	Uphill Vec3
	// HalfWidth is the drivable half width of the
	// road at its standard width.
	HalfWidth float64
	// ShoulderExtra is how far the dirt shoulder's
	// outer edge extends past the road edge.
	ShoulderExtra float64
	// WidenHalf, when > 0, widens the road to this
	// half width toward the end of the course,
	// ramping in over the last WidenStart..WidenFull
	// metres (a finish plateau).
	WidenHalf  float64
	WidenStart float64
	WidenFull  float64
	// HalfWidth2, when > 0, shifts the base half width
	// from HalfWidth to HalfWidth2 along the course:
	// the shift ramps over the arc-length interval
	// WidthShiftStart..WidthShiftFull (smoothstep).
	// A course can change character mid-way (a wide
	// fast climb into a narrow technical descent).
	// The end widening still applies on top.
	HalfWidth2      float64
	WidthShiftStart float64
	WidthShiftFull  float64
	// RunOff is the length of the fenced deceleration
	// area past the finish line; the finish line sits
	// where the run-off begins. 0 means no run-off:
	// the finish line is the last sample.
	RunOff float64
	// FenceStartSamples forces guardrails on both
	// sides for this many samples at the start,
	// regardless of the drop test (the start pocket).
	FenceStartSamples int
	// StartBarrier / EndBarrier close the road with a
	// barrier just behind the spawn / at the very end
	// of the run-off.
	StartBarrier bool
	EndBarrier   bool
	// SpawnSample is the centreline sample reported
	// as the spawn point; StartLineSample is where
	// the start line is painted (negative = no
	// separate start line; the finish line serves
	// as both, e.g. a circuit).
	SpawnSample     int
	StartLineSample int
	// TreeSeed / TreeCount drive the tree scattering.
	TreeSeed  int64
	TreeCount int
	// Surface is the road surface texture.
	Surface Surface
	// PaintLines draws the painted edge and centre
	// lines (asphalt courses). Gravel stages have
	// none.
	PaintLines bool
	// Flat keeps the terrain at bench height in
	// every direction (a flat venue such as a
	// stadium lot) instead of modelling a slope
	// face along Uphill.
	Flat bool
	// Gate builds a start/finish gate (two posts, a
	// beam and a banner panel) over the finish line.
	Gate bool
	// ShoulderBank, when > 0, raises the shoulders
	// into an earth bank (berm) of this height in
	// metres instead of the usual dipped flat
	// shoulder: the cross-section rises from the road
	// edge to a crest and falls back to the tucked
	// outer edge. Gravel stages use it; 0 keeps the
	// original profile.
	ShoulderBank float64
	// SkirtDepth, when > 0, drops a steep skirt from
	// the shoulder profile's outer edge down by this
	// many metres (flaring 0.3 m outward). The road
	// ribbon has no underside and its collision is
	// one-sided, so wherever the ribbon floats above
	// the terrain a car approaching from the side can
	// nose under the edge and clip into it; the skirt
	// is a collidable wall that closes that gap. It is
	// buried (invisible) wherever the terrain already
	// meets the road.
	SkirtDepth float64
	// TerrainCell overrides the terrain grid cell size
	// in metres (0 keeps 4 m). A finer grid follows
	// the road's elevation more tightly: on a flat
	// venue it turns a jump's raised ribbon into an
	// earth mound instead of a floating slab.
	TerrainCell float64
	// WidthWaveAmp / WidthWaveCycles, when the amp
	// is > 0, vary the road half width sinusoidally
	// along the course: half = HalfWidth + amp *
	// sin(2*pi*cycles*arc/total), so the width
	// breathes between 2*(HalfWidth-amp) and
	// 2*(HalfWidth+amp) and always returns to
	// HalfWidth at the seam.
	WidthWaveAmp    float64
	WidthWaveCycles float64
	// WidthWaveStraightAmp is extra width-wave
	// amplitude that applies only where the road is
	// straight: the effective amplitude fades from
	// WidthWaveAmp + WidthWaveStraightAmp on long
	// straights down to WidthWaveAmp near curvature.
	WidthWaveStraightAmp float64
	// WidthCornerScale widens the road in corners:
	// the half width is multiplied by
	// 1 + WidthCornerScale where the road is fully
	// curved (0.5 makes corners 1.5x), fading to no
	// widening on the straights.
	WidthCornerScale float64
	// Loop marks a closed circuit: the layout must
	// end where it started. For a loop the generator
	// guarantees the start and the goal agree — the
	// elevation and curvature smoothing windows wrap
	// around the seam (so the grade and the banking
	// match across it), the width wave must complete
	// a whole number of cycles per lap (so the width
	// matches), end-of-course widening is rejected,
	// and Generate fails if the walk does not close.
	Loop bool
}

// Options are the run-time inputs to Generate.
type Options struct {
	Ref     string // reference GLB for the asphalt texture and materials
	Out     string // output GLB path
	Preview string // optional preview PNG path
	// ProbeSet / ProbeX / ProbeZ: debug probe for the
	// terrain height blend.
	ProbeSet bool
	ProbeX   float64
	ProbeZ   float64
}

// ----------------------------------------------------------------
// Course layout elements: the element program a pattern
// is written in. Headings are measured in the ground
// plane: the heading vector is (cos phi, sin phi) in
// (x, z).

type Element struct {
	arc      bool
	radius   float64 // arcs only
	angleDeg float64 // arcs only, signed
	length   float64 // straights only
	grade    float64 // percent, both kinds
}

func Straight(length, grade float64) Element {
	return Element{length: length, grade: grade}
}

func Arc(radius, angleDeg, grade float64) Element {
	return Element{arc: true, radius: radius, angleDeg: angleDeg, grade: grade}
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
	shoulderDip  = 0.16 // shoulder outer edge drop
	bankFootDrop = 0.02 // a bank's foot sits this far below the road frame
	railInset    = 0.28 // guardrail centreline sits this far inside the shoulder edge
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

// wrapIndex maps a possibly out-of-range sample index
// onto the ring of a looping course.
func wrapIndex(j, n int) int {
	return ((j % n) + n) % n
}

// Width-wave straightness gate: the extra amplitude for
// straights fades out where any real curvature is near.
const (
	widthStraightWin  = 20         // samples either side
	widthStraightGate = 1.0 / 30.0 // curvature of an R30 arc
)

// straightness reports how straight the road is around
// sample i: 1 when no curvature tighter than the gate
// radius appears within the window, fading to 0 at the
// gate. samples' kappa must already be smoothed.
func straightness(samples []sample, i int, loop bool) float64 {
	maxK := 0.0
	for j := i - widthStraightWin; j <= i+widthStraightWin; j++ {
		jj := j
		if loop {
			jj = wrapIndex(j, len(samples))
		} else if j < 0 || j >= len(samples) {
			continue
		}
		if k := math.Abs(samples[jj].kappa); k > maxK {
			maxK = k
		}
	}
	return 1 - math.Min(1, maxK/widthStraightGate)
}

func buildCenterline(spec Spec) []sample {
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
	for _, el := range spec.Layout {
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
			if spec.Loop {
				// Wrap around the seam: the grade
				// must agree across start/goal.
				sum += ys[wrapIndex(j, len(ys))]
				cnt++
			} else if j >= 0 && j < len(ys) {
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
			if spec.Loop {
				sum += kappas[wrapIndex(j, len(kappas))]
				cnt++
			} else if j >= 0 && j < len(kappas) {
				sum += kappas[j]
				cnt++
			}
		}
		samples[i].kappa = sum / cnt
	}
	// Road width profile: the standard width everywhere
	// except where the spec widens the road toward the
	// end of the course (WidenHalf, ramping in over the
	// last WidenStart..WidenFull metres).
	totalLen := arcLens[len(arcLens)-1]
	for i := range samples {
		s := &samples[i]
		w := 0.0
		if spec.WidenHalf > 0 {
			w = smoothstep(totalLen-spec.WidenStart, totalLen-spec.WidenFull, s.arcLen)
		}
		base := spec.HalfWidth
		if spec.HalfWidth2 > 0 {
			sw := smoothstep(spec.WidthShiftStart, spec.WidthShiftFull, s.arcLen)
			base = spec.HalfWidth + (spec.HalfWidth2-spec.HalfWidth)*sw
		}
		s.half = base + (spec.WidenHalf-base)*w
		if spec.WidthWaveAmp > 0 || spec.WidthCornerScale > 0 {
			st := straightness(samples, i, spec.Loop)
			if spec.WidthWaveAmp > 0 {
				amp := spec.WidthWaveAmp + spec.WidthWaveStraightAmp*st
				s.half += amp * math.Sin(2*math.Pi*spec.WidthWaveCycles*s.arcLen/totalLen)
			}
			if spec.WidthCornerScale > 0 {
				// Corners run wider: the half width
				// scales up by the factor where the
				// road is fully curved, fading back
				// to 1 on the straights (the same
				// straightness gate as the wave boost,
				// inverted).
				s.half *= 1 + spec.WidthCornerScale*(1-st)
			}
		}
		s.shoulder = s.half + spec.ShoulderExtra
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
		// The shoulder strip's outer edge sits this far
		// below the road frame: the flat shoulder dips,
		// a bank's foot lands almost level. edgeL/edgeR
		// track the strip's real edge so the terrain
		// can meet it.
		edgeDrop := shoulderDip
		if spec.ShoulderBank > 0 {
			edgeDrop = bankFootDrop
		}
		s.edgeL = s.pos.add(s.right.scale(-s.shoulder)).add(up.scale(-edgeDrop)).y
		s.edgeR = s.pos.add(s.right.scale(s.shoulder)).add(up.scale(-edgeDrop)).y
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

// stripSloped is strip with per-vertex normals derived
// from the section's own slope instead of the sample's up:
// a section point with height slope dh/do (height per
// lateral metre) gets the normal up - right*slope, so a
// raised profile (an earth bank) shades like the mound it
// is. The winding logic is identical to strip.
func stripSloped(samples []sample, section func(s *sample) [][2]float64, uvScale float64, present []bool) *meshBuilder {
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
				// Slope at this point from its section
				// neighbours (one-sided at the ends).
				lo, hi := j, j
				if j > 0 {
					lo = j - 1
				}
				if j+1 < len(sec) {
					hi = j + 1
				}
				slope := 0.0
				if hi != lo && sec[hi][0] != sec[lo][0] {
					slope = (sec[hi][1] - sec[lo][1]) / (sec[hi][0] - sec[lo][0])
				}
				n := s.up.add(s.right.scale(-slope)).unit()
				p := s.pos.add(s.right.scale(c[0])).add(s.up.scale(c[1]))
				var uv *[2]float32
				if uvScale > 0 {
					uv = &[2]float32{float32(s.arcLen / uvScale), float32(c[0]/uvScale + 0.5)}
				}
				row[j] = m.vertex(p, n, uv)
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
// With bank > 0 the profile is an earth bank: it rises from
// the road edge to a crest, then runs out long and gentle
// to meet the ground almost level at the outer edge, and
// the vertices carry slope normals (stripSloped) so the
// bank shades like a mound.
func buildShoulder(samples []sample, bank, skirt float64) *meshBuilder {
	m := &meshBuilder{}
	for _, side := range []float64{-1, 1} {
		var part *meshBuilder
		if bank > 0 {
			// The inner face is steep: it climbs to
			// the crest within the first 20% of the
			// shoulder, a cut-bank wall beside the
			// road. The outer side runs out long and
			// gentle to the foot, and an apron
			// continues past the foot, sinking
			// gradually to the bench level: the
			// terrain grid (4 m cells) sags below the
			// foot line where it interpolates the
			// lowered under-road heights, and the
			// apron bridges that sag so the bank
			// never floats above the grass.
			part = stripSloped(samples, func(s *sample) [][2]float64 {
				e := s.shoulder - s.half
				sec := [][2]float64{
					{side * s.half, 0},
					{side * (s.half + 0.10*e), bank * 0.75},
					{side * (s.half + 0.20*e), bank},
					{side * (s.half + 0.45*e), bank * 0.62},
					{side * (s.half + 0.75*e), bank * 0.25},
					{side * s.shoulder, -bankFootDrop},
					{side * (s.shoulder + 0.9), -0.08},
					{side * (s.shoulder + 1.8), -0.16},
					{side * (s.shoulder + 2.7), -0.26},
				}
				if skirt > 0 {
					sec = append(sec, [2]float64{side * (s.shoulder + 3.0), -0.26 - skirt})
				}
				return sec
			}, 5, nil)
		} else {
			part = strip(samples, func(s *sample) [][2]float64 {
				sec := [][2]float64{{side * s.half, 0}, {side * s.shoulder, -shoulderDip}}
				if skirt > 0 {
					sec = append(sec, [2]float64{side * (s.shoulder + 0.3), -shoulderDip - skirt})
				}
				return sec
			}, 5, nil)
		}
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

func buildTerrain(samples []sample, si *sampleIndex, uphillG vec3, flat bool, bank, cellSize float64) *terrain {
	minX, minZ := math.Inf(1), math.Inf(1)
	maxX, maxZ := math.Inf(-1), math.Inf(-1)
	for _, s := range samples {
		minX = math.Min(minX, s.pos.x)
		maxX = math.Max(maxX, s.pos.x)
		minZ = math.Min(minZ, s.pos.z)
		maxZ = math.Max(maxZ, s.pos.z)
	}
	const margin = 110.0
	cell := 4.0
	if cellSize > 0 {
		cell = cellSize
	}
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
		if flat || absSide <= s.bench {
			if bank > 0 && absSide > s.shoulder {
				// Beside the road, meet the bank's
				// foot on this side, tucked just
				// under it, so the bank grows out
				// of the ground instead of floating
				// above a lowered bench plane. (On a
				// banked corner the two feet differ
				// by metres; the lower edge would
				// leave the uphill bank hovering.)
				base := s.edgeR
				if side < 0 {
					base = s.edgeL
				}
				return base - 0.03, dist
			}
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
		rail := s.shoulder - railInset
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
		addBox(m, s.pos, s.right, s.tan, s.up, side*(s.shoulder-railInset), 0.07, 0.07, -0.05, 0.45)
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

// buildGate builds a start/finish gate over the road
// at the given sample: two posts just outside the
// shoulders, a beam across the top and a banner panel
// hanging under it. It is a visual landmark only (its
// node is not collidable), drawn in the guardrail
// metal material.
func buildGate(samples []sample, at int) *meshBuilder {
	m := &meshBuilder{}
	s := samples[at]
	postOff := s.shoulder + 0.5
	addBox(m, s.pos, s.right, s.tan, s.up, -postOff, 0.16, 0.16, -0.2, 5.0)
	addBox(m, s.pos, s.right, s.tan, s.up, postOff, 0.16, 0.16, -0.2, 5.0)
	addBox(m, s.pos, s.right, s.tan, s.up, 0, postOff, 0.22, 4.7, 5.3)
	addBox(m, s.pos, s.right, s.tan, s.up, 0, s.half*0.75, 0.07, 3.8, 4.7)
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

func buildTrees(samples []sample, si *sampleIndex, terr *terrain, seed int64, target int) (trunks, crowns *meshBuilder, count int) {
	trunks = &meshBuilder{}
	crowns = &meshBuilder{}
	rng := rand.New(rand.NewSource(seed))
	minX, maxX := terr.minX+10, terr.minX+float64(terr.nx-1)*terr.cell-10
	minZ, maxZ := terr.minZ+10, terr.minZ+float64(terr.nz-1)*terr.cell-10
	for attempts := 0; attempts < 8000 && count < target; attempts++ {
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

// texMatTint is texMat with a base colour factor
// multiplying the texture (below 1 darkens it).
func texMatTint(name string, texIdx int, tint float64) json.RawMessage {
	m := map[string]any{
		"name":        name,
		"doubleSided": true,
		"pbrMetallicRoughness": map[string]any{
			"baseColorFactor":  []float64{tint, tint, tint, 1},
			"baseColorTexture": map[string]any{"index": texIdx},
			"metallicFactor":   0.0,
			"roughnessFactor":  0.9,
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

func writeGLB(path string, parts *glbParts, nodes []gltfNode, meshes []*meshBuilder, meshMats []int, surface Surface) error {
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
	trackMat := parts.trackMat
	if surface == Dirt {
		trackMat = texMat("Track", 2)
	}
	materials := []json.RawMessage{
		texMat("Infield", 1),
		parts.startLineMat,
		trackMat,
		texMatTint("Shoulder", 2, 0.8),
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

// ----------------------------------------------------------------
// Generation entry point.

// Generate builds the course described by spec and
// writes it as a GLB (plus an optional preview PNG),
// printing the same build report the command has
// always printed.
func Generate(spec Spec, opts Options) error {
	if opts.ProbeSet {
		probeSet, probeX, probeZ = true, opts.ProbeX, opts.ProbeZ
	}

	// Loop constraints: the start and the goal are the
	// same line, so they must agree. End-of-course
	// widening can never match across the seam, and a
	// width wave matches only if it completes a whole
	// number of cycles per lap. (Grade and banking
	// agreement is structural: the smoothing windows
	// wrap for loops, in buildCenterline.)
	if spec.Loop {
		if spec.WidenHalf > 0 {
			return fmt.Errorf("loop course cannot widen toward the end (WidenHalf %v)", spec.WidenHalf)
		}
		if spec.WidthWaveAmp > 0 && spec.WidthWaveCycles != math.Trunc(spec.WidthWaveCycles) {
			return fmt.Errorf("loop course width wave must complete whole cycles per lap, got %v", spec.WidthWaveCycles)
		}
	}

	parts, err := readReference(opts.Ref)
	if err != nil {
		return fmt.Errorf("read reference: %w", err)
	}
	samples := buildCenterline(spec)
	if spec.Loop {
		first, last := samples[0].pos, samples[len(samples)-1].pos
		if gap := math.Hypot(first.x-last.x, first.z-last.z); gap > 0.05 {
			return fmt.Errorf("loop does not close: seam gap %.3f m", gap)
		}
	}
	si := newSampleIndex(samples)
	terr := buildTerrain(samples, si, vec3{spec.Uphill.X, 0, spec.Uphill.Z}, spec.Flat, spec.ShoulderBank, spec.TerrainCell)
	railL, railR := railPresence(samples, terr)
	// The start pocket is fenced on both sides for its
	// first samples regardless of the drop test, and a
	// barrier closes the road behind the spawn (see
	// buildBarrier): the car starts there and should
	// not be able to leave backwards. The run-off past
	// the goal is fenced the same way, with its own
	// barrier at the very end.
	totalArc := samples[len(samples)-1].arcLen
	for i, s := range samples {
		if i < spec.FenceStartSamples || (spec.RunOff > 0 && s.arcLen >= totalArc-spec.RunOff) {
			railL[i] = true
			railR[i] = true
		}
	}
	trunks, crowns, treeCount := buildTrees(samples, si, terr, spec.TreeSeed, spec.TreeCount)
	// Tree positions for the preview: rebuild the point
	// list from the trunk vertices is overkill; the
	// preview marks rails and the road, trees are dense
	// enough to skip.
	road := buildRoad(samples)
	shoulder := buildShoulder(samples, spec.ShoulderBank, spec.SkirtDepth)
	terrainMesh := terr.buildMesh()
	guardL := buildGuardrail(samples, -1, railL)
	guardR := buildGuardrail(samples, 1, railR)
	startBarrier := buildBarrier(samples, 1)
	endBarrier := buildBarrier(samples, len(samples)-2)
	// The goal line sits where the run-off begins.
	finishIdx := len(samples) - 1
	if spec.RunOff > 0 {
		for i, s := range samples {
			if s.arcLen >= totalArc-spec.RunOff {
				finishIdx = i
				break
			}
		}
	}
	finishBar := buildBar(samples, finishIdx)

	nodes := []gltfNode{
		{Name: "Track", Collidable: true},
		{Name: "Shoulder", Collidable: true},
		{Name: "Infield", Collidable: true},
	}
	meshes := []*meshBuilder{road, shoulder, terrainMesh}
	// Materials: 0 Infield, 1 StartLine, 2 Track,
	// 3 Shoulder, 4 Guardrail, 5 RoadLine, 6 Trunk, 7 Crown.
	meshMats := []int{2, 3, 0}
	// A course with no guardrails on a side (flat
	// ground, where the drop test never fires) omits
	// the empty rail mesh entirely.
	if len(guardL.idx) > 0 {
		nodes = append(nodes, gltfNode{Name: "GuardrailLeft", Collidable: true})
		meshes = append(meshes, guardL)
		meshMats = append(meshMats, 4)
	}
	if len(guardR.idx) > 0 {
		nodes = append(nodes, gltfNode{Name: "GuardrailRight", Collidable: true})
		meshes = append(meshes, guardR)
		meshMats = append(meshMats, 4)
	}
	if spec.PaintLines {
		edgeLines, centreLine := buildLines(samples)
		nodes = append(nodes, gltfNode{Name: "EdgeLines"}, gltfNode{Name: "CenterLine"})
		meshes = append(meshes, edgeLines, centreLine)
		meshMats = append(meshMats, 5, 5)
	}
	nodes = append(nodes, gltfNode{Name: "TreeTrunks"}, gltfNode{Name: "TreeCrowns"})
	meshes = append(meshes, trunks, crowns)
	meshMats = append(meshMats, 6, 7)
	if spec.StartLineSample >= 0 {
		nodes = append(nodes, gltfNode{Name: "StartLine"})
		meshes = append(meshes, buildBar(samples, spec.StartLineSample))
		meshMats = append(meshMats, 1)
	}
	nodes = append(nodes, gltfNode{Name: "FinishLine"})
	meshes = append(meshes, finishBar)
	meshMats = append(meshMats, 1)
	if spec.StartBarrier {
		nodes = append(nodes, gltfNode{Name: "StartBarrier", Collidable: true})
		meshes = append(meshes, startBarrier)
		meshMats = append(meshMats, 4)
	}
	if spec.EndBarrier {
		nodes = append(nodes, gltfNode{Name: "EndBarrier", Collidable: true})
		meshes = append(meshes, endBarrier)
		meshMats = append(meshMats, 4)
	}
	if spec.Gate {
		nodes = append(nodes, gltfNode{Name: "StartGate"})
		meshes = append(meshes, buildGate(samples, finishIdx))
		meshMats = append(meshMats, 4)
	}
	if err := writeGLB(opts.Out, parts, nodes, meshes, meshMats, spec.Surface); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if opts.Preview != "" {
		if err := writePreview(opts.Preview, samples, terr, railL, railR, nil); err != nil {
			return fmt.Errorf("preview: %w", err)
		}
	}
	totalLen := samples[len(samples)-1].arcLen
	gain := samples[len(samples)-1].pos.y - samples[0].pos.y
	spawn := samples[spec.SpawnSample]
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
	return nil
}
