package car

import (
	"fmt"
	"log/slog"
	"math"

	"github.com/mokiat/gog/opt"
	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/lacking/game"
	"github.com/mokiat/lacking/game/hierarchy"
)

// SkidMarkSystem lays dark tire marks on the track where the wheels
// slip. Each mark is a flat dark quad stretched between two
// consecutive slip positions of one wheel (a ribbon segment), so
// the marks form a continuous line along the wheel's path.
//
// The marks are placed once and never move, but the pool reuses
// the oldest marks once it wraps, so they are dynamic models:
// a static model's mesh is baked at instantiation and does NOT
// follow later node matrix changes (see the smoke IsDynamic
// lesson), which would leave reused marks stuck at their first
// position.
const (
	skidPoolSize   = 1024 // ribbon segments in the pool
	skidMarkWidth  = 0.35 // metres (tire width; baked into the model)
	skidMarkY      = 0.02 // metres above the track (avoids z-fighting)
	skidMinSegment = 0.30 // metres of travel before a new segment (1.2x the original 0.25)
	skidMaxSegment = 2.0  // longer jumps are teleports, not marks
	skidLatFull    = 6.0  // m/s of sideways speed for full lateral marks
	skidThreshold  = 0.10 // slip below this leaves no mark
)

// skidHideY is where idle marks are parked: far below the terrain
// and at zero scale, so even if hiding fails they can never be seen.
const skidHideY = -100.0

// SkidMarkSystem owns the skid mark pool for one play scene.
type SkidMarkSystem struct {
	scene *game.Scene
	car   *Car

	wheels [4]*Wheel // front-left, front-right, rear-left, rear-right

	marks   []skidMark
	next    int
	placed  int
	lastPos [4]dprec.Vec3
	hasLast [4]bool
}

type skidMark struct {
	node   hierarchy.NodeHandle
	active bool
}

// NewSkidMarkSystem instantiates a pool of flat dark quads in the
// scene. The template is the skid mark model (a single quad named
// "Mark", 0.35 m wide and 1 m long, lying flat). All marks start
// hidden, parked underground at zero scale.
func NewSkidMarkSystem(scene *game.Scene, template *game.ModelTemplate, car *Car) *SkidMarkSystem {
	var wheels [4]*Wheel
	i := 0
	for _, axis := range car.Axes() {
		wheels[i] = axis.LeftWheel()
		i++
		wheels[i] = axis.RightWheel()
		i++
	}

	s := &SkidMarkSystem{scene: scene, car: car, wheels: wheels}
	s.marks = make([]skidMark, skidPoolSize)
	for n := range s.marks {
		// IsDynamic must be true: the pool reuses marks, so a mark
		// has to follow its node when it is moved to a new segment.
		model := scene.InstantiateModel(game.ModelInfo{
			Template:  template,
			Name:      opt.V(fmt.Sprintf("SkidMark%d", n)),
			Position:  opt.V(dprec.NewVec3(0, skidHideY, 0)),
			Rotation:  opt.V(dprec.NewQuat(1, 0, 0, 0)),
			IsDynamic: true,
		})
		nodeID := model.FindNode("Mark")
		if nodeID == hierarchy.NilNodeID {
			slog.Warn("skid mark node not found", "index", n)
		}
		node := scene.Hierarchy().Nodes().Handle(nodeID)
		node.SetHidden(true)
		node.SetAbsoluteMatrix(markMatrix(dprec.NewVec3(0, skidHideY, 0), dprec.NewVec3(0, skidHideY, 0)))
		s.marks[n].node = node
	}
	return s
}

// Update lays new mark segments from the slipping wheels. Call once
// per fixed step, after the car system has run.
func (s *SkidMarkSystem) Update(elapsedSeconds float64) {
	_ = elapsedSeconds
	car := s.car
	chassisBody := car.Chassis().Body()
	chassisRot := chassisBody.Rotation()
	forward := dprec.QuatVec3Rotation(chassisRot, dprec.NewVec3(0, 0, 1))
	right := dprec.QuatVec3Rotation(chassisRot, dprec.NewVec3(1, 0, 0))

	// Lateral scrub: when the car slides sideways the tires scrub
	// even if no single wheel is spinning, so a sideways slide
	// marks from all four wheels.
	latSpeed := math.Abs(dprec.Vec3Dot(chassisBody.Velocity(), right))
	latFactor := math.Min(latSpeed/skidLatFull, 1.0)

	radius := car.WheelRadius()
	// Ground contact per wheel (FL, FR, BL, BR, the same
	// order as s.wheels). Contact is the airborne test: the
	// wheel's world Y cannot be used, since a climbing
	// course puts the whole car tens of metres up.
	ground := car.WheelGroundStates()
	for i, wheel := range s.wheels {
		wheelPos := wheel.Body().Position()
		if !ground[i].Contact {
			// Airborne: no ground to mark.
			s.hasLast[i] = false
			continue
		}
		fwdSpeed := dprec.Vec3Dot(wheel.Body().Velocity(), forward)
		intensity := math.Max(skidSlip(wheel.Velocity(), fwdSpeed, radius), latFactor)
		if intensity < skidThreshold {
			// Not slipping: the next slip starts a fresh segment
			// instead of a long stretch from before.
			s.hasLast[i] = false
			continue
		}
		// The mark lies on the road under this wheel: the
		// wheel centre minus its radius, plus the small
		// anti-z-fight offset. An absolute height would
		// bury the marks inside the mountain on a climb.
		cur := dprec.NewVec3(wheelPos.X, wheelPos.Y-radius+skidMarkY, wheelPos.Z)
		if !s.hasLast[i] {
			s.lastPos[i] = cur
			s.hasLast[i] = true
			continue
		}
		prev := s.lastPos[i]
		dx := cur.X - prev.X
		dz := cur.Z - prev.Z
		dist := math.Hypot(dx, dz)
		if dist < skidMinSegment {
			continue
		}
		if dist > skidMaxSegment {
			// A jump this long is a teleport (reset, freeze), not a mark.
			s.lastPos[i] = cur
			continue
		}
		s.place(prev, cur)
		s.lastPos[i] = cur
	}
}

// Reset hides every mark and clears the per-wheel anchors,
// for a fresh run (Restart, or re-entering Play from Home).
func (s *SkidMarkSystem) Reset() {
	for i := range s.marks {
		s.marks[i].active = false
		s.marks[i].node.SetHidden(true)
		s.marks[i].node.SetAbsoluteMatrix(markMatrix(dprec.NewVec3(0, skidHideY, 0), dprec.NewVec3(0, skidHideY, 0)))
		s.marks[i].node.Snap()
	}
	s.next = 0
	s.placed = 0
	s.hasLast = [4]bool{}
}

// PlacedTotal returns how many mark segments have been laid so far.
func (s *SkidMarkSystem) PlacedTotal() int {
	return s.placed
}

// ActiveCount returns how many marks are currently visible.
func (s *SkidMarkSystem) ActiveCount() int {
	n := 0
	for i := range s.marks {
		if s.marks[i].active {
			n++
		}
	}
	return n
}

// place lays one ribbon segment from prev to cur, reusing the
// oldest mark in the pool.
func (s *SkidMarkSystem) place(prev, cur dprec.Vec3) {
	mark := &s.marks[s.next]
	s.next = (s.next + 1) % len(s.marks)
	s.placed++
	mark.active = true
	mark.node.SetHidden(false)
	mark.node.SetAbsoluteMatrix(markMatrix(prev, cur))
	// Teleport: collapse the interpolation so the mark appears
	// instantly at the new segment instead of visibly sliding
	// across the track from wherever it was before.
	mark.node.Snap()
}

// skidSlip returns how much a wheel is scrubbing: 0 when rolling
// freely, ~1 when locked or spinning hard. It compares the tire
// surface speed (spin * radius) with the car's forward speed,
// normalized by the larger of the two, so a launch from a
// standstill reads as full slip while normal rolling reads as ~0.
func skidSlip(spin, forwardSpeed, radius float64) float64 {
	surfaceSpeed := spin * radius
	denom := math.Max(math.Abs(surfaceSpeed), math.Abs(forwardSpeed))
	if denom < 0.5 {
		return 0
	}
	return math.Abs(surfaceSpeed-forwardSpeed) / denom
}

// markMatrix builds a matrix that stretches the flat 0.35 m x 1 m
// quad from prev to cur. The quad's local X is its width (0.35 m,
// baked into the model) and its local Z is its length (1 m, scaled
// by the segment length here). The basis is right-handed, so the
// quad keeps its front face up.
func markMatrix(prev, cur dprec.Vec3) dprec.Mat4 {
	dx := cur.X - prev.X
	dz := cur.Z - prev.Z
	length := math.Hypot(dx, dz)
	if length < 1e-6 {
		length = 1e-6
	}
	dirX := dx / length
	dirZ := dz / length
	mid := dprec.NewVec3((prev.X+cur.X)/2, (prev.Y+cur.Y)/2, (prev.Z+cur.Z)/2)
	return dprec.TransformationMat4(
		dprec.NewVec3(dirZ, 0, -dirX),
		dprec.NewVec3(0, 1, 0),
		dprec.NewVec3(dirX*length, 0, dirZ*length),
		mid,
	)
}
