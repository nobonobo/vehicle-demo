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

// SmokeSystem emits tire smoke from the wheels that are slipping.
// Each puff is a low-poly sphere with a cloudy translucent texture.
// A sphere looks the same from every direction, so no billboarding
// is needed: its orientation stays fixed and only its position and
// scale change.
//
// The puff material is alpha-blended (alphaMode BLEND) and is
// rendered by the lacking fork's forward pass. Its opacity fades
// in and out over the puff's life in the shader, driven by the
// material's fadeLifetime extras value: showing a pooled puff
// resets the mesh's spawn time, from which the shader derives the
// puff's age. The puff therefore only grows and rises while it
// lives; the fade handles the dissipation.
const (
	smokePoolSize = 96
	// smokeLifetime is how long a puff lives. It must match the
	// fadeLifetime extras value of the smoke material in
	// resources/raw/models/smoke.glb (currently 2.0), which drives
	// the shader-side opacity fade over the same span.
	smokeLifetime    = 2.0
	smokeRate        = 16.0  // puffs per second per wheel at full slip
	smokeStartScale  = 0.6   // metres (sphere diameter at birth)
	smokeMaxScale    = 2.8   // metres (sphere diameter at full size)
	smokeRiseSpeed   = 0.5   // m/s upward drift (slow, leisurely)
	smokeSpawnHeight = 0.5   // metres above the ground
	smokeWheelMaxY   = 0.6   // only emit while the wheel is near the ground
	smokeSlipDead    = 0.5   // m/s of slip speed below which nothing emits
	smokeSlipRamp    = 5.0   // m/s of slip speed from the dead zone to full smoke
)

// smokeHideY is where idle puffs are parked: far below the terrain
// and at zero scale, so even if hiding fails they can never be seen.
const smokeHideY = -100.0

// SmokeSystem owns the smoke puff pool for one play scene.
type SmokeSystem struct {
	scene *game.Scene
	car   *Car

	wheels [4]*Wheel // front-left, front-right, rear-left, rear-right

	puffs     []smokePuff
	next      int
	emitAccum [4]float64
	spawned   int
}

type smokePuff struct {
	node     hierarchy.NodeHandle
	active   bool
	age      float64
	lifetime float64
	pos      dprec.Vec3
	vel      dprec.Vec3
	maxScale float64
}

// NewSmokeSystem instantiates a pool of smoke spheres in the scene.
// The template is the smoke model (a single sphere named "Puff").
// All puffs start hidden, parked underground at zero scale.
func NewSmokeSystem(scene *game.Scene, template *game.ModelTemplate, car *Car) *SmokeSystem {
	var wheels [4]*Wheel
	i := 0
	for _, axis := range car.Axes() {
		wheels[i] = axis.LeftWheel()
		i++
		wheels[i] = axis.RightWheel()
		i++
	}

	s := &SmokeSystem{scene: scene, car: car, wheels: wheels}
	s.puffs = make([]smokePuff, smokePoolSize)
	for n := range s.puffs {
		// IsDynamic must be true: a static model's mesh is baked at
		// instantiation and does NOT follow later node matrix changes,
		// so the puffs would stay parked underground forever.
		model := scene.InstantiateModel(game.ModelInfo{
			Template:  template,
			Name:      opt.V(fmt.Sprintf("Smoke%d", n)),
			Position:  opt.V(dprec.NewVec3(0, smokeHideY, 0)),
			Rotation:  opt.V(dprec.NewQuat(1, 0, 0, 0)),
			IsDynamic: true,
		})
		nodeID := model.FindNode("Puff")
		if nodeID == hierarchy.NilNodeID {
			slog.Warn("smoke puff node not found", "index", n)
		}
		node := scene.Hierarchy().Nodes().Handle(nodeID)
		node.SetHidden(true)
		node.SetAbsoluteMatrix(puffMatrix(dprec.NewVec3(0, smokeHideY, 0), 0))
		s.puffs[n].node = node
		s.puffs[n].lifetime = smokeLifetime
	}
	return s
}

// Update emits new puffs from the slipping wheels and advances the
// live ones. Call once per fixed step, after the car system has run.
func (s *SmokeSystem) Update(elapsedSeconds float64) {
	s.emit(elapsedSeconds)
	s.advance(elapsedSeconds)
}

// Reset hides every puff and clears the emission accumulators,
// for a fresh run (Restart, or re-entering Play from Home).
func (s *SmokeSystem) Reset() {
	for i := range s.puffs {
		s.puffs[i].active = false
		s.puffs[i].node.SetHidden(true)
		s.puffs[i].node.SetAbsoluteMatrix(puffMatrix(dprec.NewVec3(0, smokeHideY, 0), 0))
	}
	s.emitAccum = [4]float64{}
}

// SpawnedTotal returns how many puffs have been emitted so far.
func (s *SmokeSystem) SpawnedTotal() int {
	return s.spawned
}

// ActiveCount returns how many puffs are currently visible.
func (s *SmokeSystem) ActiveCount() int {
	n := 0
	for i := range s.puffs {
		if s.puffs[i].active {
			n++
		}
	}
	return n
}

// emit spawns puffs from the wheels that are scrubbing. Each wheel
// has its own accumulator so the emission rate follows its slip.
func (s *SmokeSystem) emit(elapsedSeconds float64) {
	car := s.car
	chassisBody := car.Chassis().Body()
	chassisRot := chassisBody.Rotation()
	forward := dprec.QuatVec3Rotation(chassisRot, dprec.NewVec3(0, 0, 1))
	right := dprec.QuatVec3Rotation(chassisRot, dprec.NewVec3(1, 0, 0))

	// Lateral slip velocity: when the car slides sideways the
	// tires scrub even if no single wheel is spinning, so a
	// sideways slide smokes from all four wheels.
	latSlip := dprec.Vec3Dot(chassisBody.Velocity(), right)

	radius := car.WheelRadius()
	for i, wheel := range s.wheels {
		wheelPos := wheel.Body().Position()
		if wheelPos.Y > smokeWheelMaxY {
			// Airborne: no ground to smoke against.
			s.emitAccum[i] = 0
			continue
		}
		fwdSpeed := dprec.Vec3Dot(wheel.Body().Velocity(), forward)
		longSlip := wheel.Velocity()*radius - fwdSpeed
		intensity := smokeIntensity(longSlip, latSlip)
		if intensity <= 0 {
			s.emitAccum[i] = 0
			continue
		}
		s.emitAccum[i] += intensity * elapsedSeconds * smokeRate
		for s.emitAccum[i] >= 1.0 {
			s.emitAccum[i] -= 1.0
			s.spawn(wheelPos)
		}
	}
}

// smokeIntensity rates how hard a tire is scrubbing from its
// slip velocity: the velocity of the tire surface relative to
// the ground at the contact patch, combining the longitudinal
// component (surface speed minus forward speed) and the lateral
// component (sideways slide). Smoke comes from frictional heat,
// which scales with the slip speed itself, not with a slip
// ratio: a ratio reads high for a gentle scrub at crawling
// speed and smoked unnaturally, so the intensity is zero below
// smokeSlipDead and ramps up to full over smokeSlipRamp.
func smokeIntensity(longSlip, latSlip float64) float64 {
	slipSpeed := math.Sqrt(longSlip*longSlip + latSlip*latSlip)
	return math.Min(math.Max((slipSpeed-smokeSlipDead)/smokeSlipRamp, 0), 1)
}

func (s *SmokeSystem) spawn(wheelPos dprec.Vec3) {
	puff := &s.puffs[s.next]
	s.next = (s.next + 1) % len(s.puffs)
	s.spawned++

	// Deterministic sideways jitter so puffs don't stack exactly.
	jx := 0.25 * math.Sin(float64(s.spawned)*2.3)
	jz := 0.25 * math.Cos(float64(s.spawned)*1.7)
	puff.pos = dprec.NewVec3(wheelPos.X+jx, smokeSpawnHeight, wheelPos.Z+jz)
	puff.vel = dprec.NewVec3(jx*0.5, smokeRiseSpeed, jz*0.5)
	puff.age = 0
	puff.lifetime = smokeLifetime
	puff.maxScale = smokeMaxScale
	puff.active = true
	puff.node.SetHidden(false)
	puff.node.SetAbsoluteMatrix(puffMatrix(puff.pos, smokeStartScale))
}

// advance ages the live puffs, moves them up, and grows them.
// A puff whose life is over is parked underground at zero scale
// and hidden.
func (s *SmokeSystem) advance(elapsedSeconds float64) {
	for i := range s.puffs {
		puff := &s.puffs[i]
		if !puff.active {
			continue
		}
		puff.age += elapsedSeconds
		if puff.age >= puff.lifetime {
			puff.active = false
			puff.node.SetHidden(true)
			puff.node.SetAbsoluteMatrix(puffMatrix(dprec.NewVec3(0, smokeHideY, 0), 0))
			continue
		}
		puff.pos = dprec.Vec3Sum(puff.pos, dprec.Vec3Prod(puff.vel, elapsedSeconds))
		scale := smokeScale(puff.age/puff.lifetime, puff.maxScale)
		puff.node.SetAbsoluteMatrix(puffMatrix(puff.pos, scale))
	}
}

// smokeScale grows the puff from its birth size to full size over
// most of its life, then holds that size. The puff is never
// shrunk: it dissipates through the shader's opacity fade instead
// (see the fadeLifetime note at smokeLifetime).
func smokeScale(t, maxScale float64) float64 {
	if t >= 0.85 {
		return maxScale
	}
	f := t / 0.85
	f = f * f * (3 - 2*f) // smoothstep
	return smokeStartScale + (maxScale-smokeStartScale)*f
}

// puffMatrix builds a matrix that places a sphere at pos, scaled
// to scale. The sphere is rotationally symmetric, so no rotation
// is needed and its orientation stays fixed.
func puffMatrix(pos dprec.Vec3, scale float64) dprec.Mat4 {
	return dprec.TransformationMat4(
		dprec.Vec3Prod(dprec.BasisXVec3(), scale),
		dprec.Vec3Prod(dprec.BasisYVec3(), scale),
		dprec.Vec3Prod(dprec.BasisZVec3(), scale),
		pos,
	)
}
