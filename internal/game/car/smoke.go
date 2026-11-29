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
	smokeRate        = 16.0   // puffs per second per wheel at full slip
	smokeStartScale  = 0.6    // metres (sphere diameter at birth)
	smokeMaxScale    = 2.8    // metres (sphere diameter at full size)
	smokeRiseSpeed   = 0.5    // m/s upward drift (slow, leisurely)
	smokeSpawnHeight = 0.2    // metres above the wheel centre at spawn
	smokePowerDead   = 400.0  // W of frictional power below which nothing emits
	smokePowerRamp   = 2600.0 // W of frictional power from the dead zone to full smoke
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
	axes := car.Axes()
	// Ground contact per wheel (FL, FR, BL, BR, the same
	// order as s.wheels). Contact is the airborne test: the
	// wheel's world Y cannot be used, since a climbing
	// course puts the whole car tens of metres up.
	ground := car.WheelGroundStates()
	for i, wheel := range s.wheels {
		wheelPos := wheel.Body().Position()
		if !ground[i].Contact {
			// Airborne: no ground to smoke against.
			s.emitAccum[i] = 0
			continue
		}
		intensity := slipPowerIntensity(wheelSlipPower(wheel, axes[i/2].tireSolvers[i%2], car))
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

// wheelSlipVelocities returns a wheel's slip velocity in the
// wheel's own frame: the longitudinal component (tire surface
// speed minus the wheel centre's speed along its rolling
// direction) and the lateral component (the centre's speed
// along the axle). Measuring per wheel, in its own frame,
// keeps the steering geometry out of the reading: a wheel
// rolling around a turn centre reads zero however far it is
// steered, where the chassis frame would charge it the
// difference between its path speed and the car's forward
// speed (over 2 m/s of phantom slip at full lock). A genuine
// sideways slide still registers, as each wheel's own
// sideways speed.
func wheelSlipVelocities(wheel *Wheel, radius float64) (longSlip, latSlip float64) {
	body := wheel.Body()
	axle := body.Rotation().OrientationX()
	forward := dprec.Vec3Cross(axle, dprec.BasisYVec3())
	if dprec.Vec3Dot(forward, forward) < 1e-6 {
		return 0, 0
	}
	forward = dprec.UnitVec3(forward)
	velocity := body.Velocity()
	longSlip = wheel.Velocity()*radius - dprec.Vec3Dot(velocity, forward)
	latSlip = dprec.Vec3Dot(velocity, axle)
	return longSlip, latSlip
}

// wheelSlipPower returns the frictional power a wheel's
// contact patch dissipates, in watts: the longitudinal
// road-load force times the longitudinal slip velocity,
// plus the lateral tire force times the lateral slip
// velocity. Slip velocity alone is not heat — a tire
// scrubbing gently under a light load barely warms up
// however fast it slides — so the smoke and the slip
// sound key on the power, and low-energy scrubbing at
// parking speeds stays quiet. The longitudinal force is
// the road load's force law (see applyRoadLoad) without
// its relaxation lag, which a measure does not need; its
// load factor is recovered from the lateral solver's
// friction cap, which the same step's load set.
func wheelSlipPower(wheel *Wheel, tire *TireSolver, car *Car) float64 {
	params := car.params.Wheels
	longSlip, latSlip := wheelSlipVelocities(wheel, params.Radius)
	loadFactor := 0.0
	if params.Friction > 0 {
		if staticLoad := car.StaticWheelLoad(); staticLoad > 0 {
			loadFactor = tire.MaxForce() / (params.Friction * staticLoad)
		}
	}
	longForce := params.RoadLoadStiffness * loadFactor * longSlip
	if cap := tire.MaxForce(); longForce > cap {
		longForce = cap
	} else if longForce < -cap {
		longForce = -cap
	}
	return math.Abs(longForce*longSlip) + math.Abs(tire.Force()*latSlip)
}

// slipPowerIntensity rates a wheel's frictional power as
// a 0..1 intensity: zero below smokePowerDead and ramping
// to full over smokePowerRamp.
func slipPowerIntensity(power float64) float64 {
	return math.Min(math.Max((power-smokePowerDead)/smokePowerRamp, 0), 1)
}

func (s *SmokeSystem) spawn(wheelPos dprec.Vec3) {
	puff := &s.puffs[s.next]
	s.next = (s.next + 1) % len(s.puffs)
	s.spawned++

	// Deterministic sideways jitter so puffs don't stack exactly.
	jx := 0.25 * math.Sin(float64(s.spawned)*2.3)
	jz := 0.25 * math.Cos(float64(s.spawned)*1.7)
	puff.pos = dprec.NewVec3(wheelPos.X+jx, wheelPos.Y+smokeSpawnHeight, wheelPos.Z+jz)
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
