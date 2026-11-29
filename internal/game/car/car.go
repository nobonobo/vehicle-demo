// Package car implements a drivable car on top of the lacking physics
// engine, following the design of github.com/mokiat/rally-mka
// (chassis + 4 wheels on coilover suspension, steering via a direction
// solver, acceleration/braking by spinning the wheels).
//
// rally-mka targets lacking v0.23, while this project uses v0.25, whose
// physics API changed (handle-based bodies, *Solver types with config
// structs, no differential solver). The behaviour is ported, not the
// exact API calls.
package car

import (
	"math"

	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/lacking/core/spatial/placement3d"
	"github.com/mokiat/lacking/core/spatial/shape3d"
	"github.com/mokiat/lacking/game"
	"github.com/mokiat/lacking/game/hierarchy"
	"github.com/mokiat/lacking/game/physics"
)

func NewChassisDefinition() *ChassisDefinition {
	return &ChassisDefinition{}
}

type ChassisDefinition struct {
	nodeName           string
	headLightNodeNames []string
	tailLightNodeNames []string
	beamLightNodeNames []string
	stopLightNodeNames []string
}

func (d *ChassisDefinition) WithNodeName(name string) *ChassisDefinition {
	d.nodeName = name
	return d
}

func (d *ChassisDefinition) WithHeadLightNodeNames(names ...string) *ChassisDefinition {
	d.headLightNodeNames = names
	return d
}

func (d *ChassisDefinition) WithTailLightNodeNames(names ...string) *ChassisDefinition {
	d.tailLightNodeNames = names
	return d
}

func (d *ChassisDefinition) WithBeamLightNodeNames(names ...string) *ChassisDefinition {
	d.beamLightNodeNames = names
	return d
}

func (d *ChassisDefinition) WithStopLightNodeNames(names ...string) *ChassisDefinition {
	d.stopLightNodeNames = names
	return d
}

func NewWheelDefinition() *WheelDefinition {
	return &WheelDefinition{}
}

type WheelDefinition struct {
	nodeName string
}

func (d *WheelDefinition) WithNodeName(name string) *WheelDefinition {
	d.nodeName = name
	return d
}

func NewHubDefinition() *HubDefinition {
	return &HubDefinition{}
}

type HubDefinition struct {
	nodeName string
}

func (d *HubDefinition) WithNodeName(name string) *HubDefinition {
	d.nodeName = name
	return d
}

func NewAxisDefinition() *AxisDefinition {
	return &AxisDefinition{
		position:         dprec.ZeroVec3(),
		width:            2.0,
		suspensionLength: 0.5,
	}
}

type AxisDefinition struct {
	position              dprec.Vec3
	width                 float64
	suspensionLength      float64
	springLength          float64
	springFrequency       float64
	springDamping         float64
	coiloverRelaxedLength float64
	antiRollBarStiffness  float64
	corneringStiffness    float64
	maxSteeringAngle      dprec.Angle
	maxAcceleration       float64
	maxBraking            float64
	reverseRatio          float64
	leftWheelDef          *WheelDefinition
	rightWheelDef         *WheelDefinition
	leftHubDef            *HubDefinition
	rightHubDef           *HubDefinition
}

func (d *AxisDefinition) WithPosition(position dprec.Vec3) *AxisDefinition {
	d.position = position
	return d
}

func (d *AxisDefinition) WithWidth(width float64) *AxisDefinition {
	d.width = width
	return d
}

func (d *AxisDefinition) WithSuspensionLength(length float64) *AxisDefinition {
	d.suspensionLength = length
	return d
}

func (d *AxisDefinition) WithSpringLength(length float64) *AxisDefinition {
	d.springLength = length
	return d
}

func (d *AxisDefinition) WithSpringFrequency(frequency float64) *AxisDefinition {
	d.springFrequency = frequency
	return d
}

func (d *AxisDefinition) WithSpringDamping(damping float64) *AxisDefinition {
	d.springDamping = damping
	return d
}

func (d *AxisDefinition) WithCoiloverRelaxedLength(length float64) *AxisDefinition {
	d.coiloverRelaxedLength = length
	return d
}

func (d *AxisDefinition) WithAntiRollBarStiffness(stiffness float64) *AxisDefinition {
	d.antiRollBarStiffness = stiffness
	return d
}

// WithCorneringStiffness sets the tire's lateral stiffness in N per
// radian of slip angle (0 disables the tire model).
func (d *AxisDefinition) WithCorneringStiffness(stiffness float64) *AxisDefinition {
	d.corneringStiffness = stiffness
	return d
}

func (d *AxisDefinition) WithLeftWheelDefinition(def *WheelDefinition) *AxisDefinition {
	d.leftWheelDef = def
	return d
}

func (d *AxisDefinition) WithRightWheelDefinition(def *WheelDefinition) *AxisDefinition {
	d.rightWheelDef = def
	return d
}

func (d *AxisDefinition) WithLeftHubDefinition(def *HubDefinition) *AxisDefinition {
	d.leftHubDef = def
	return d
}

func (d *AxisDefinition) WithRightHubDefinition(def *HubDefinition) *AxisDefinition {
	d.rightHubDef = def
	return d
}

func (d *AxisDefinition) WithMaxSteeringAngle(maxAngle dprec.Angle) *AxisDefinition {
	d.maxSteeringAngle = maxAngle
	return d
}

func (d *AxisDefinition) WithMaxAcceleration(maxAcceleration float64) *AxisDefinition {
	d.maxAcceleration = maxAcceleration
	return d
}

func (d *AxisDefinition) WithMaxBraking(maxBraking float64) *AxisDefinition {
	d.maxBraking = maxBraking
	return d
}

func (d *AxisDefinition) WithReverseRatio(ratio float64) *AxisDefinition {
	d.reverseRatio = ratio
	return d
}

func NewCarDefinition() *CarDefinition {
	return &CarDefinition{
		params: DefaultVehicleParams(),
	}
}

type CarDefinition struct {
	params     VehicleParams
	chassisDef *ChassisDefinition
	axesDef    []*AxisDefinition
}

func (d *CarDefinition) WithChassisDefinition(def *ChassisDefinition) *CarDefinition {
	d.chassisDef = def
	return d
}

func (d *CarDefinition) WithAxisDefinition(def *AxisDefinition) *CarDefinition {
	d.axesDef = append(d.axesDef, def)
	return d
}

// NewRallyCarDefinition returns the car definition used by rally-mka:
// a 260 kg chassis, 20 kg wheels, coilover suspension and 45 degrees
// of front steering. It is the default vehicle params in definition
// form; the game normally builds from params/vehicle.json instead.
func NewRallyCarDefinition() *CarDefinition {
	return NewCarDefinitionFromParams(DefaultVehicleParams())
}

// NewCarDefinitionFromParams builds a car definition from the loaded
// vehicle params.
func NewCarDefinitionFromParams(params VehicleParams) *CarDefinition {
	chassisDef := NewChassisDefinition().
		WithNodeName(params.Chassis.NodeName).
		WithHeadLightNodeNames(params.Chassis.HeadLightNodes...).
		WithTailLightNodeNames(params.Chassis.TailLightNodes...).
		WithBeamLightNodeNames(params.Chassis.BeamLightNodes...).
		WithStopLightNodeNames(params.Chassis.StopLightNodes...)

	def := NewCarDefinition().WithChassisDefinition(chassisDef)
	def.params = params
	for _, axis := range params.Axes {
		def.WithAxisDefinition(NewAxisDefinition().
			WithPosition(vec3(axis.Position)).
			WithWidth(axis.Width).
			WithSuspensionLength(axis.SuspensionLength).
			WithSpringLength(axis.SpringLength).
			WithSpringFrequency(axis.SpringFrequency).
			WithSpringDamping(axis.SpringDamping).
			WithCoiloverRelaxedLength(axis.CoiloverRelaxedLength).
			WithAntiRollBarStiffness(axis.AntiRollBarStiffness).
			WithCorneringStiffness(axis.CorneringStiffness).
			WithLeftWheelDefinition(NewWheelDefinition().WithNodeName(axis.LeftWheelNode)).
			WithRightWheelDefinition(NewWheelDefinition().WithNodeName(axis.RightWheelNode)).
			WithLeftHubDefinition(NewHubDefinition().WithNodeName(axis.LeftHubNode)).
			WithRightHubDefinition(NewHubDefinition().WithNodeName(axis.RightHubNode)).
			WithMaxSteeringAngle(dprec.Degrees(axis.MaxSteeringAngle)).
			WithMaxAcceleration(axis.MaxAcceleration).
			WithMaxBraking(axis.MaxBraking).
			WithReverseRatio(axis.ReverseRatio))
	}
	return def
}

func (d *CarDefinition) ApplyToModel(scene *game.Scene, info CarApplyInfo) *Car {
	physicsScene := scene.Physics()

	// All car shapes share one collision reject group, so the chassis,
	// wheels and hubs never collide with each other.
	rejectGroup := physicsScene.NextCollisionRejectGroup()

	// Center of mass, in chassis-local space (default (0,0,0) = the
	// chassis node origin). The body origin IS the center of mass,
	// so moving it moves the body relative to the model: the
	// suspension anchors, the collision box and the travel range
	// are all shifted by the same amount so the wheels stay where
	// the model puts them. Note the visual follows the body:
	// lowering the CoM also lowers how the body shell sits over
	// the wheels.
	com := vec3(d.params.Chassis.CenterOfMass)

	chassisNode := info.Model.FindNode(d.chassisDef.nodeName)
	chassisBody := physicsScene.Bodies().CreateHandle(
		dprec.Vec3Sum(info.Position, dprec.QuatVec3Rotation(info.Rotation, com)),
		info.Rotation,
	)
	chassisBody.SetMass(d.params.Chassis.Mass)
	chassisBody.SetMomentOfInertia(physics.SymmetricMomentOfInertia(d.params.Chassis.Inertia))
	chassisBody.AttachCollisionBox(physics.CollisionBox{
		Shape:                  shape3d.NewBox(dprec.Vec3Diff(vec3(d.params.Chassis.CollisionBoxCenter), com), shape3d.IdentityRotation(), vec3(d.params.Chassis.CollisionBoxHalfExtents)),
		FrictionCoefficient:    d.params.Chassis.Friction,
		RestitutionCoefficient: d.params.Chassis.Restitution,
		Filtering: placement3d.FilterInfo{
			RejectGroup: rejectGroup,
		},
	})
	scene.BodyBindingSet().Bind(chassisNode, chassisBody.ID())

	chassis := &Chassis{
		node:       chassisNode,
		body:       chassisBody,
		headLights: findNodes(scene, info.Model, d.chassisDef.headLightNodeNames),
		tailLights: findNodes(scene, info.Model, d.chassisDef.tailLightNodeNames),
		beamLights: findNodes(scene, info.Model, d.chassisDef.beamLightNodeNames),
		stopLights: findNodes(scene, info.Model, d.chassisDef.stopLightNodeNames),
	}

	// Tire model: each wheel's lateral force is clamped to the
	// friction limit (mu * static normal force on that wheel).
	// The static load is distributed over the axles by the lever
	// rule around the centre of mass, not shared equally over
	// the four wheels: with an equal split, a front-heavy car
	// saturates its front tires first and understeers at the
	// limit while the rear tires still have grip in reserve.
	// Load transfer within an axle is ignored for the clamp.
	totalMass := d.params.Chassis.Mass + 4.0*(d.params.Wheels.Mass+d.params.Hubs.Mass)
	axleShares := staticAxleShares(d.axesDef, com)

	var axes []*Axis
	for axisIndex, axisDef := range d.axesDef {
		maxTireForce := d.params.Wheels.Friction * totalMass * 9.8 * axleShares[axisIndex] / 2.0
		springOffset := dprec.NewVec3(0.0, -axisDef.springLength, 0.0)

		leftWheel, leftHub := d.createWheel(scene, info, axisDef, chassisBody, rejectGroup, springOffset, 1.0, axisDef.leftWheelDef, axisDef.leftHubDef, com)
		rightWheel, rightHub := d.createWheel(scene, info, axisDef, chassisBody, rejectGroup, springOffset, -1.0, axisDef.rightWheelDef, axisDef.rightHubDef, com)

		// Anti-roll bar: one AccelerationSolver per wheel, coupled
		// by the left/right suspension deflection difference.
		// +1 is the left wheel, -1 the right wheel.
		leftBar := NewAntiRollBarSolver(chassisBody, leftWheel.Body(), rightWheel.Body(), 1.0, axisDef.antiRollBarStiffness)
		rightBar := NewAntiRollBarSolver(chassisBody, leftWheel.Body(), rightWheel.Body(), -1.0, axisDef.antiRollBarStiffness)
		physicsScene.BodyAccelerators().Create(leftWheel.Body().ID(), leftBar)
		physicsScene.BodyAccelerators().Create(rightWheel.Body().ID(), rightBar)

		// Anti-roll bar, chassis side: the bar's reaction torque
		// on the chassis mounts (the actual anti-roll action).
		chassisBar := NewAntiRollBarChassisSolver(chassisBody, leftWheel.Body(), rightWheel.Body(), axisDef.width, axisDef.antiRollBarStiffness)
		physicsScene.BodyAccelerators().Create(chassisBody.ID(), chassisBar)

		// Slip-angle tire model: one solver per wheel, registered
		// on the chassis so the lateral force lands at the wheel's
		// offset and yaws the car.
		leftTire := NewTireSolver(leftWheel.Body(), chassisBody, axisDef.corneringStiffness, maxTireForce)
		rightTire := NewTireSolver(rightWheel.Body(), chassisBody, axisDef.corneringStiffness, maxTireForce)
		physicsScene.BodyAccelerators().Create(chassisBody.ID(), leftTire)
		physicsScene.BodyAccelerators().Create(chassisBody.ID(), rightTire)

		axes = append(axes, &Axis{
			positionY:          axisDef.position.Y,
			positionZ:          axisDef.position.Z,
			trackWidth:         axisDef.width,
			centerOfMass:       com,
			maxSteeringAngle:   axisDef.maxSteeringAngle,
			maxAcceleration:    axisDef.maxAcceleration,
			maxBraking:         axisDef.maxBraking,
			reverseRatio:       axisDef.reverseRatio,
			leftWheel:          leftWheel,
			rightWheel:         rightWheel,
			leftHub:            leftHub,
			rightHub:           rightHub,
			antiRollBars:       [2]*AntiRollBarSolver{leftBar, rightBar},
			antiRollBarChassis: chassisBar,
			tireSolvers:        [2]*TireSolver{leftTire, rightTire},
		})
	}

	return &Car{
		params:     d.params,
		chassis:    chassis,
		axes:       axes,
		diveFactor: 1.0,
		// TEMP DEBUG: bodies currently touching the terrain, fed by
		// the play screen's SubscribeSoloCollision handler.
		contact: make(map[physics.BodyID]bool),
	}
}

func (d *CarDefinition) createWheel(scene *game.Scene, info CarApplyInfo, axisDef *AxisDefinition, chassisBody physics.BodyHandle, rejectGroup uint32, springOffset dprec.Vec3, side float64, wheelDef *WheelDefinition, hubDef *HubDefinition, com dprec.Vec3) (*Wheel, *Hub) {
	physicsScene := scene.Physics()

	wheelRelativePosition := dprec.Vec3Sum(
		axisDef.position,
		dprec.NewVec3(axisDef.width/2.0*side, 0.0, 0.0),
	)
	// The suspension anchors are body-local: with a center-of-mass
	// offset they move by -com so the wheels stay where the model
	// puts them.
	anchorOffset := dprec.Vec3Diff(wheelRelativePosition, com)
	wheelAbsolutePosition := dprec.Vec3Sum(
		info.Position,
		dprec.QuatVec3Rotation(info.Rotation, wheelRelativePosition),
	)

	wheelNode := info.Model.FindNode(wheelDef.nodeName)
	wheelBody := physicsScene.Bodies().CreateHandle(wheelAbsolutePosition, info.Rotation)
	wheelBody.SetMass(d.params.Wheels.Mass)
	wheelBody.SetMomentOfInertia(physics.SymmetricMomentOfInertia(d.params.Wheels.Inertia))
	wheelBody.AttachCollisionSphere(physics.CollisionSphere{
		Shape:                  shape3d.NewSphere(dprec.ZeroVec3(), d.params.Wheels.Radius),
		FrictionCoefficient:    d.params.Wheels.Friction,
		RestitutionCoefficient: d.params.Wheels.Restitution,
		Filtering: placement3d.FilterInfo{
			RejectGroup: rejectGroup,
		},
	})
	scene.BodyBindingSet().Bind(wheelNode, wheelBody.ID())

	// Steering: keeps the wheel's X axis parallel to a direction on the
	// chassis that the car system rotates with the steering angle.
	// The range and coilover solvers are kept on the wheel so the
	// hot reload can retune the suspension live.
	directionSolver := physics.NewMatchAxesSolver(physics.MatchAxesSolverConfig{
		PrimaryBodyAxis:   dprec.BasisXVec3(),
		SecondaryBodyAxis: dprec.BasisXVec3(),
	})
	rangeSolver := physics.NewAxisRangeSolver(physics.AxisRangeSolverConfig{
		PrimaryBodyAnchorOffset:   dprec.ZeroVec3(),
		PrimaryBodyAxis:           dprec.BasisYVec3(),
		SecondaryBodyAnchorOffset: dprec.ZeroVec3(),
		// The travel range is measured between the body origin and
		// the wheel centre, so it shifts by -com.Y with the offset.
		MinDisplacement:        axisDef.position.Y - axisDef.suspensionLength - com.Y,
		MaxDisplacement:        axisDef.position.Y - com.Y,
		RestitutionCoefficient: 0.0,
	})
	coiloverSolver := physics.NewCoiloverSolver(physics.CoiloverSolverConfig{
		PrimaryBodyAnchorOffset:   dprec.Vec3Sum(anchorOffset, springOffset),
		SecondaryBodyAnchorOffset: dprec.ZeroVec3(),
		Frequency:                 axisDef.springFrequency,
		Damping:                   axisDef.springDamping,
		// rally-mka's coilover pulls the anchors together;
		// v0.25 needs the relaxed length spelled out.
		RelaxedLength: axisDef.coiloverRelaxedLength,
	})
	physicsScene.PairConstraints().Create(chassisBody.ID(), wheelBody.ID(), physics.NewCompositePairConstraintSolver(
		physics.NewAxisDisplacementSolver(physics.AxisDisplacementSolverConfig{
			PrimaryBodyAnchorOffset:   anchorOffset,
			PrimaryBodyAxis:           dprec.BasisXVec3(),
			SecondaryBodyAnchorOffset: dprec.ZeroVec3(),
			Displacement:              0.0,
		}),
		physics.NewAxisDisplacementSolver(physics.AxisDisplacementSolverConfig{
			PrimaryBodyAnchorOffset:   anchorOffset,
			PrimaryBodyAxis:           dprec.BasisZVec3(),
			SecondaryBodyAnchorOffset: dprec.ZeroVec3(),
			Displacement:              0.0,
		}),
		rangeSolver,
		coiloverSolver,
		directionSolver,
	))

	wheel := &Wheel{
		node:             wheelNode,
		body:             wheelBody,
		directionSolver:  directionSolver,
		relativePosition: wheelRelativePosition,
		coiloverSolver:   coiloverSolver,
		rangeSolver:      rangeSolver,
	}

	var hub *Hub
	if hubDef != nil {
		hubNode := info.Model.FindNode(hubDef.nodeName)
		hubBody := physicsScene.Bodies().CreateHandle(wheelAbsolutePosition, info.Rotation)
		hubBody.SetMass(d.params.Hubs.Mass)
		hubBody.SetMomentOfInertia(physics.SymmetricMomentOfInertia(d.params.Hubs.Inertia))
		scene.BodyBindingSet().Bind(hubNode, hubBody.ID())

		physicsScene.PairConstraints().Create(hubBody.ID(), wheelBody.ID(), physics.NewCompositePairConstraintSolver(
			physics.NewCopyPositionSolver(),
			physics.NewCopyAxisSolver(physics.CopyAxisSolverConfig{
				PrimaryBodyAxis:   dprec.BasisXVec3(),
				SecondaryBodyAxis: dprec.BasisXVec3(),
			}),
		))
		physicsScene.PairConstraints().Create(hubBody.ID(), chassisBody.ID(), physics.NewCopyAxisSolver(physics.CopyAxisSolverConfig{
			PrimaryBodyAxis:   dprec.BasisYVec3(),
			SecondaryBodyAxis: dprec.BasisYVec3(),
		}))

		hub = &Hub{
			node: hubNode,
			body: hubBody,
		}
	}

	return wheel, hub
}

func findNodes(scene *game.Scene, model *game.Model, names []string) []hierarchy.NodeHandle {
	result := make([]hierarchy.NodeHandle, 0, len(names))
	for _, name := range names {
		if nodeID := model.FindNode(name); nodeID != hierarchy.NilNodeID {
			result = append(result, scene.Hierarchy().Nodes().Handle(nodeID))
		}
	}
	return result
}

type CarApplyInfo struct {
	Model    *game.Model
	Position dprec.Vec3
	Rotation dprec.Quat
}

type Car struct {
	params  VehicleParams
	chassis *Chassis
	axes    []*Axis

	// diveFactor is the suspension-load multiplier the
	// last SteeringAlignTorque call applied (1.0 until
	// the first call). Read via CarSystem for the log.
	diveFactor float64

	// TEMP DEBUG: bodies currently touching the terrain.
	contact map[physics.BodyID]bool
}

// TEMP DEBUG: suspension state snapshot for the two-wheel diagnosis log.
// Displacement is the wheel position along the chassis Y axis, the same
// quantity the range solver limits to [positionY-suspensionLength,
// positionY] (about [-0.34, -0.18], rest about -0.29).
// WheelGroundState is one wheel's ground contact and load,
// used by the road-load reaction: Contact reports whether the
// wheel touches the terrain, LoadFactor is the suspension load
// relative to the static rest load (1.0 at rest, 0 at full
// droop, up to 1.5 at full compression).
type WheelGroundState struct {
	Contact    bool
	LoadFactor float64
}

// restTravelFraction is the fraction of the suspension travel
// that is compressed at rest, measured on the course (rest
// displacement -0.29 m within the range [-0.34, -0.18] m). The
// load factor is normalized so a wheel at rest reads 1.0.
const restTravelFraction = 0.69

// TotalMass returns the car's total mass (chassis, wheels and
// hubs), in kilograms.
func (c *Car) TotalMass() float64 {
	return c.params.Chassis.Mass + 4.0*(c.params.Wheels.Mass+c.params.Hubs.Mass)
}

// pneumaticTrailBase is a tire's pneumatic trail at zero
// lateral force, in metres: the lateral force acts behind
// the contact patch's centre, and the offset shrinks as
// the force approaches the friction limit (the patch's
// rear gives up first), which is what makes a real car's
// steering go light at the limit.
const pneumaticTrailBase = 0.03

// alignTorque returns one steered wheel's self-aligning
// torque contribution, in N·m about the (near-vertical)
// steering axis: the tire's lateral force acting through
// the total trail — the mechanical trail the caster angle
// leaves behind the steering axis (wheel radius ×
// tan(caster)) plus the pneumatic trail, which fades to
// zero as the force saturates. The sign follows from the
// solver's own frame (the moment about the up axis is
// -trail × the force along the axle, whichever way the
// axle points), so a force that centres the tire produces
// a torque that centres the steering.
func alignTorque(force, maxForce, wheelRadius, casterDeg float64) float64 {
	trail := wheelRadius * math.Tan(casterDeg*math.Pi/180)
	pneumatic := pneumaticTrailBase
	if maxForce > 0 {
		pneumatic *= max(0, 1-math.Abs(force)/maxForce)
	}
	return -force * (trail + pneumatic)
}

// ackermannSteer returns one wheel's steer angle under
// Ackermann geometry: the wheels' rolling axes all meet
// on the reference axle's line, so the inner wheel steers
// more than the outer and neither scrubs sideways in a
// tight turn. delta is the axle-centre (bicycle-model)
// steer angle; wheelbase is the distance to the reference
// (unsteered) axle; lateral is the wheel's signed offset
// from the axle centre along the lateral axis, positive
// on the side the turn centre lies for a positive delta
// (here: the left wheel is at +track/2). A zero delta (or
// no wheelbase) steers every wheel by delta itself.
func ackermannSteer(delta dprec.Angle, wheelbase, lateral float64) dprec.Angle {
	if delta == 0 || wheelbase <= 0 {
		return delta
	}
	r := wheelbase / math.Tan(float64(delta))
	return dprec.Angle(math.Atan(wheelbase / (r - lateral)))
}

// diveTorqueFactor returns the multiplier a steered
// axle's suspension load applies to its self-aligning
// torque: 1 + gain x (load - 1), where load is the
// axle's mean wheel load factor (1.0 at rest, 0 at full
// droop, 1.5 at full compression). The result is
// clamped to [0.3, 2.0] so an airborne or bottomed-out
// axle lightens the wheel without ever inverting or
// exploding the signal. A zero gain disables the
// effect (factor 1 at any load).
func diveTorqueFactor(gain, load float64) float64 {
	if gain <= 0 {
		return 1
	}
	return min(2.0, max(0.3, 1+gain*(load-1)))
}

// SteeringAlignTorque returns the steered axle's total
// self-aligning torque, in N·m at the road wheels, from
// the lateral forces the last physics step applied (see
// TireSolver.Force). It is the signal the steering
// wheel's force feedback reproduces. Zero at a standstill
// (the tire model applies no force there).
//
// Each steered axle's torque is scaled by its
// suspension load via diveTorqueFactor (see
// AxisParams.DiveTorqueGain): dive under braking and
// roll load in a corner press the front tires into the
// road and the steering grows heavier, while a crest
// that unloads the front makes it go light. A wheel at
// full droop (compression ~0) is airborne: it has no
// contact patch and contributes nothing, so with both
// front wheels off the ground the steering goes
// completely loose.
func (c *Car) SteeringAlignTorque() float64 {
	comps := c.WheelCompressions()
	total := 0.0
	recorded := false
	for i, axisParams := range c.params.Axes {
		if axisParams.MaxSteeringAngle <= 0 || i >= len(c.axes) {
			continue
		}
		axle := 0.0
		contactLoad, contactCount := 0.0, 0
		for j, solver := range c.axes[i].tireSolvers {
			comp := restCompressionFraction
			if 2*i+j < len(comps) {
				comp = comps[2*i+j]
			}
			if comp <= airborneCompression {
				continue // airborne: no aligning torque
			}
			contactLoad += compressionLoad(comp)
			contactCount++
			axle += alignTorque(solver.Force(), solver.MaxForce(),
				c.params.Wheels.Radius, axisParams.CasterAngle)
		}
		if contactCount == 0 {
			if !recorded {
				c.diveFactor = 0
				recorded = true
			}
			continue
		}
		factor := diveTorqueFactor(axisParams.DiveTorqueGain,
			contactLoad/float64(contactCount))
		if !recorded {
			c.diveFactor = factor
			recorded = true
		}
		total += axle * factor
	}
	return total
}

// StaticWheelLoad returns the static load on one wheel (the
// total weight spread over four wheels), in newtons.
func (c *Car) StaticWheelLoad() float64 {
	return c.TotalMass() * 9.8 / 4.0
}

// staticAxleShares returns the share of the car's static weight
// carried by each axle, in the order of the given definitions.
// For two axles the shares follow the lever rule around the
// centre of mass (the front axle carries the share the distance
// to the rear axle dictates); any other axle count shares the
// weight equally.
func staticAxleShares(defs []*AxisDefinition, com dprec.Vec3) []float64 {
	shares := make([]float64, len(defs))
	if len(defs) == 2 {
		frontZ := defs[0].position.Z
		rearZ := defs[1].position.Z
		if span := frontZ - rearZ; span > 0 {
			shares[0] = (com.Z - rearZ) / span
			shares[1] = (frontZ - com.Z) / span
			return shares
		}
	}
	for i := range shares {
		shares[i] = 1.0 / float64(len(defs))
	}
	return shares
}

// wheelTravel is one wheel's suspension geometry: disp is
// the wheel's displacement along the chassis up axis,
// ranging from posY-travel at full droop (the wheel
// hanging at the end of its travel) up to posY at full
// compression.
type wheelTravel struct {
	disp   float64
	posY   float64
	travel float64
}

// wheelTravels snapshots every wheel's suspension
// displacement in FL, FR, BL, BR order (axes in order,
// left wheel first), matching the iteration order of
// the car system.
func (c *Car) wheelTravels() [4]wheelTravel {
	var out [4]wheelTravel
	chassisBody := c.chassis.body
	chassisPos := chassisBody.Position()
	up := dprec.QuatVec3Rotation(chassisBody.Rotation(), dprec.BasisYVec3())
	i := 0
	for ai, axis := range c.axes {
		maxDisp := axis.positionY
		travel := 0.16
		if ai < len(c.params.Axes) {
			travel = c.params.Axes[ai].SuspensionLength
		}
		for _, wheel := range []*Wheel{axis.leftWheel, axis.rightWheel} {
			rel := dprec.Vec3Diff(wheel.body.Position(), chassisPos)
			out[i] = wheelTravel{
				disp:   dprec.Vec3Dot(up, rel),
				posY:   maxDisp,
				travel: travel,
			}
			i++
		}
	}
	return out
}

// WheelGroundStates snapshots the ground state of all four
// wheels in FL, FR, BL, BR order (axes in order, left wheel
// first), matching the iteration order of the car system.
func (c *Car) WheelGroundStates() [4]WheelGroundState {
	var states [4]WheelGroundState
	travels := c.wheelTravels()
	i := 0
	for _, axis := range c.axes {
		for _, wheel := range []*Wheel{axis.leftWheel, axis.rightWheel} {
			t := travels[i]
			load := (t.posY - t.disp) / (restTravelFraction * t.travel)
			if load < 0 {
				load = 0
			} else if load > 1.5 {
				load = 1.5
			}
			states[i] = WheelGroundState{
				Contact:    c.contact[wheel.body.ID()],
				LoadFactor: load,
			}
			i++
		}
	}
	return states
}

// restCompressionFraction is the fraction of the
// suspension travel compressed at rest. restTravelFraction
// measures the rest position from the compression end of
// the travel, so the compression at rest is its
// complement (measured on the course: rest displacement
// -0.29 m within [-0.34, -0.18] m, i.e. 0.05 of 0.16 m
// from the droop end).
const restCompressionFraction = 1 - restTravelFraction

// airborneCompression is the compression fraction at or
// below which a wheel counts as airborne for the force
// feedback: the suspension is (nearly) at full droop, so
// the tire has no contact patch to align against.
const airborneCompression = 0.02

// WheelCompressions returns each wheel's suspension
// compression as a fraction of its travel, in FL, FR,
// BL, BR order: 0 at full droop (wheel hanging free),
// 1 at full compression. Unlike
// WheelGroundState.LoadFactor, whose scale runs from
// the compression end, this is the raw geometry.
func (c *Car) WheelCompressions() [4]float64 {
	var out [4]float64
	for i, t := range c.wheelTravels() {
		if t.travel <= 0 {
			continue
		}
		comp := (t.disp - (t.posY - t.travel)) / t.travel
		out[i] = min(1, max(0, comp))
	}
	return out
}

// compressionLoad maps a wheel's compression fraction to
// the load scale the dive factor uses: 1.0 at rest,
// rising linearly with compression and capped at 1.5,
// and 0 at full droop.
func compressionLoad(comp float64) float64 {
	return min(1.5, comp/restCompressionFraction)
}

type WheelSuspensionState struct {
	Name            string
	Displacement    float64
	MinDisplacement float64
	MaxDisplacement float64
	Contact         bool
}

// TEMP DEBUG: one suspension sample.
type SuspensionState struct {
	Speed          float64
	RollDegrees    float64 // >0 = leaning to the car's left
	ChassisY       float64
	ChassisContact bool
	Wheels         []WheelSuspensionState // FL, FR, BL, BR
}

// NoteSoloCollision records a body/terrain contact change. Called from
// the play screen's SubscribeSoloCollision handler.
func (c *Car) NoteSoloCollision(bodyID physics.BodyID, started bool) {
	if started {
		c.contact[bodyID] = true
	} else {
		delete(c.contact, bodyID)
	}
}

// SuspensionState snapshots the suspension for the TEMP debug log.
func (c *Car) SuspensionState() SuspensionState {
	chassisBody := c.chassis.body
	chassisPos := chassisBody.Position()
	chassisRot := chassisBody.Rotation()
	up := dprec.QuatVec3Rotation(chassisRot, dprec.BasisYVec3())
	forward := dprec.QuatVec3Rotation(chassisRot, dprec.BasisZVec3())
	// Horizontal left direction, from the forward vector.
	left := dprec.NewVec3(forward.Z, 0.0, -forward.X)
	if left.Length() < 1e-6 {
		left = dprec.BasisXVec3()
	} else {
		left = dprec.UnitVec3(left)
	}
	roll := math.Atan2(dprec.Vec3Dot(up, left), up.Y) * 180.0 / math.Pi

	state := SuspensionState{
		Speed:          c.Velocity(),
		RollDegrees:    roll,
		ChassisY:       chassisPos.Y,
		ChassisContact: c.contact[chassisBody.ID()],
	}
	names := []string{"FL", "FR", "BL", "BR"}
	i := 0
	for ai, axis := range c.axes {
		minDisp := axis.positionY
		maxDisp := axis.positionY
		if ai < len(c.params.Axes) {
			minDisp = axis.positionY - c.params.Axes[ai].SuspensionLength
			maxDisp = axis.positionY
		}
		for _, wheel := range []*Wheel{axis.leftWheel, axis.rightWheel} {
			rel := dprec.Vec3Sum(wheel.body.Position(), dprec.Vec3Prod(chassisPos, -1.0))
			state.Wheels = append(state.Wheels, WheelSuspensionState{
				Name:            names[i],
				Displacement:    dprec.Vec3Dot(up, rel),
				MinDisplacement: minDisp,
				MaxDisplacement: maxDisp,
				Contact:         c.contact[wheel.body.ID()],
			})
			i++
		}
	}
	return state
}

func (c *Car) Chassis() *Chassis {
	return c.chassis
}

func (c *Car) Axes() []*Axis {
	return c.axes
}

// Reset restores the car to its play-start configuration: the
// chassis, wheels and hubs return to the given position and
// rotation with zero velocity, as if the scene had just been
// created. The suspension constraints settle over the next few
// physics steps; the steering direction is reapplied by the car
// system on the next fixed update.
func (c *Car) Reset(position dprec.Vec3, rotation dprec.Quat) {
	resetBody := func(body physics.BodyHandle, relativePosition dprec.Vec3) {
		body.SetPosition(dprec.Vec3Sum(position, dprec.QuatVec3Rotation(rotation, relativePosition)))
		body.SetRotation(rotation)
		body.SetVelocity(dprec.ZeroVec3())
		body.SetAngularVelocity(dprec.ZeroVec3())
	}
	resetBody(c.chassis.body, vec3(c.params.Chassis.CenterOfMass))
	for _, axis := range c.axes {
		for i, wheel := range []*Wheel{axis.leftWheel, axis.rightWheel} {
			resetBody(wheel.body, wheel.relativePosition)
			hub := axis.leftHub
			if i == 1 {
				hub = axis.rightHub
			}
			if hub != nil {
				resetBody(hub.body, wheel.relativePosition)
			}
		}
	}
	c.contact = make(map[physics.BodyID]bool)
}

// ApplyParams retunes the car live from reloaded params: masses,
// inertias, suspension (coilover frequency/damping/relaxed length,
// spring length via the anchor offset, suspension length via the
// travel range) and per-axis drive/steering limits. It returns the
// names of creation-time values that changed and need a restart
// (node names, axle position/width, collision shapes).
func (c *Car) ApplyParams(params VehicleParams) []string {
	notes := params.NeedsRestart(c.params)
	c.params = params

	c.chassis.body.SetMass(params.Chassis.Mass)
	c.chassis.body.SetMomentOfInertia(physics.SymmetricMomentOfInertia(params.Chassis.Inertia))
	for i, axis := range c.axes {
		if i >= len(params.Axes) {
			break
		}
		axis.applyParams(params.Axes[i], params.Wheels, params.Hubs)
	}
	return notes
}

func (c *Car) Velocity() float64 {
	return c.Chassis().Body().Velocity().Length()
}

// ABSStrength returns the ABS strength from the current params
// (0 disables ABS; 1.0 is the strongest intervention). It follows
// hot reloads because ApplyParams replaces c.params.
func (c *Car) ABSStrength() float64 {
	return c.params.ABSStrength
}

// WheelRadius returns the wheel radius from the current params.
func (c *Car) WheelRadius() float64 {
	return c.params.Wheels.Radius
}

// WheelInertia returns the wheel moment of inertia from the
// current params.
func (c *Car) WheelInertia() float64 {
	return c.params.Wheels.Inertia
}

// EngineParams returns the engine params the car currently runs
// with. It follows hot reloads because ApplyParams replaces
// c.params.
func (c *Car) EngineParams() EngineParams {
	return c.params.Engine
}

// GearboxParams returns the gearbox params the car currently
// runs with.
func (c *Car) GearboxParams() GearboxParams {
	return c.params.Gearbox
}

type Chassis struct {
	node       hierarchy.NodeID
	body       physics.BodyHandle
	headLights []hierarchy.NodeHandle
	tailLights []hierarchy.NodeHandle
	beamLights []hierarchy.NodeHandle
	stopLights []hierarchy.NodeHandle
}

func (c *Chassis) Node() hierarchy.NodeID {
	return c.node
}

func (c *Chassis) Body() physics.BodyHandle {
	return c.body
}

func (c *Chassis) HeadLights() []hierarchy.NodeHandle {
	return c.headLights
}

func (c *Chassis) TailLights() []hierarchy.NodeHandle {
	return c.tailLights
}

func (c *Chassis) BeamLights() []hierarchy.NodeHandle {
	return c.beamLights
}

func (c *Chassis) StopLights() []hierarchy.NodeHandle {
	return c.stopLights
}

type Axis struct {
	positionY          float64
	positionZ          float64
	trackWidth         float64
	centerOfMass       dprec.Vec3
	maxSteeringAngle   dprec.Angle
	maxAcceleration    float64
	maxBraking         float64
	reverseRatio       float64
	leftWheel          *Wheel
	rightWheel         *Wheel
	leftHub            *Hub
	rightHub           *Hub
	antiRollBars       [2]*AntiRollBarSolver
	antiRollBarChassis *AntiRollBarChassisSolver
	tireSolvers        [2]*TireSolver
}

func (a *Axis) applyParams(params AxisParams, wheels WheelParams, hubs HubParams) {
	a.maxSteeringAngle = dprec.Degrees(params.MaxSteeringAngle)
	a.maxAcceleration = params.MaxAcceleration
	a.maxBraking = params.MaxBraking
	a.reverseRatio = params.ReverseRatio
	for _, wheel := range []*Wheel{a.leftWheel, a.rightWheel} {
		wheel.body.SetMass(wheels.Mass)
		wheel.body.SetMomentOfInertia(physics.SymmetricMomentOfInertia(wheels.Inertia))
		wheel.coiloverSolver.
			SetFrequency(params.SpringFrequency).
			SetDamping(params.SpringDamping).
			SetRelaxedLength(params.CoiloverRelaxedLength).
			SetPrimaryBodyAnchorOffset(dprec.Vec3Sum(
				dprec.Vec3Diff(wheel.relativePosition, a.centerOfMass),
				dprec.NewVec3(0.0, -params.SpringLength, 0.0),
			))
		wheel.rangeSolver.
			SetMinDisplacement(a.positionY - params.SuspensionLength - a.centerOfMass.Y).
			SetMaxDisplacement(a.positionY - a.centerOfMass.Y)
	}
	for _, hub := range []*Hub{a.leftHub, a.rightHub} {
		if hub == nil {
			continue
		}
		hub.body.SetMass(hubs.Mass)
		hub.body.SetMomentOfInertia(physics.SymmetricMomentOfInertia(hubs.Inertia))
	}
	for _, bar := range a.antiRollBars {
		bar.SetStiffness(params.AntiRollBarStiffness)
	}
	a.antiRollBarChassis.SetStiffness(params.AntiRollBarStiffness)
	for _, tire := range a.tireSolvers {
		tire.SetStiffness(params.CorneringStiffness)
	}
}

func (a *Axis) MaxSteeringAngle() dprec.Angle {
	return a.maxSteeringAngle
}

// PositionZ returns the axle's longitudinal position in
// the model frame; the distance between the two axles'
// positions is the wheelbase the Ackermann geometry
// needs.
func (a *Axis) PositionZ() float64 {
	return a.positionZ
}

// TrackWidth returns the distance between the axle's two
// wheels; the wheels sit at ±TrackWidth/2 from the centre
// (the left wheel on the positive side).
func (a *Axis) TrackWidth() float64 {
	return a.trackWidth
}

func (a *Axis) MaxAcceleration() float64 {
	return a.maxAcceleration
}

func (a *Axis) MaxBraking() float64 {
	return a.maxBraking
}

func (a *Axis) ReverseRatio() float64 {
	return a.reverseRatio
}

func (a *Axis) LeftWheel() *Wheel {
	return a.leftWheel
}

func (a *Axis) RightWheel() *Wheel {
	return a.rightWheel
}

func (a *Axis) LeftHub() *Hub {
	return a.leftHub
}

func (a *Axis) RightHub() *Hub {
	return a.rightHub
}

type Wheel struct {
	node             hierarchy.NodeID
	body             physics.BodyHandle
	directionSolver  *physics.MatchAxesSolver
	relativePosition dprec.Vec3
	coiloverSolver   *physics.CoiloverSolver
	rangeSolver      *physics.AxisRangeSolver
}

func (w *Wheel) Velocity() float64 {
	return dprec.Vec3Dot(w.body.AngularVelocity(), w.body.Rotation().OrientationX())
}

func (w *Wheel) Node() hierarchy.NodeID {
	return w.node
}

func (w *Wheel) Body() physics.BodyHandle {
	return w.body
}

func (w *Wheel) DirectionSolver() *physics.MatchAxesSolver {
	return w.directionSolver
}

type Hub struct {
	node hierarchy.NodeID
	body physics.BodyHandle
}

func (h *Hub) Node() hierarchy.NodeID {
	return h.node
}

func (h *Hub) Body() physics.BodyHandle {
	return h.body
}
