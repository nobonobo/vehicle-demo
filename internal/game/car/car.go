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
	position         dprec.Vec3
	width            float64
	suspensionLength float64
	springLength     float64
	springFrequency  float64
	springDamping    float64
	maxSteeringAngle dprec.Angle
	maxAcceleration  float64
	maxBraking       float64
	reverseRatio     float64
	leftWheelDef     *WheelDefinition
	rightWheelDef    *WheelDefinition
	leftHubDef       *HubDefinition
	rightHubDef      *HubDefinition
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
	return &CarDefinition{}
}

type CarDefinition struct {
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
// of front steering.
func NewRallyCarDefinition() *CarDefinition {
	chassisDef := NewChassisDefinition().
		WithNodeName("Chassis").
		WithHeadLightNodeNames("FLLight", "FRLight").
		WithTailLightNodeNames("BLLight", "BRLight").
		WithBeamLightNodeNames("FLBeamLight", "FRBeamLight").
		WithStopLightNodeNames("BLStopLight", "BRStopLight")

	frontAxisDef := NewAxisDefinition().
		WithPosition(dprec.NewVec3(0.0, -0.18, 0.96)).
		WithWidth(1.7).
		WithSuspensionLength(0.16).
		WithSpringLength(0.25).
		WithSpringFrequency(2.9).
		WithSpringDamping(0.8).
		WithLeftWheelDefinition(NewWheelDefinition().WithNodeName("FLWheel")).
		WithRightWheelDefinition(NewWheelDefinition().WithNodeName("FRWheel")).
		WithLeftHubDefinition(NewHubDefinition().WithNodeName("FLHub")).
		WithRightHubDefinition(NewHubDefinition().WithNodeName("FRHub")).
		WithMaxSteeringAngle(dprec.Degrees(45)).
		WithMaxAcceleration(145 * 1.4).
		WithMaxBraking(250 * 1.5).
		WithReverseRatio(0.5)

	rearAxisDef := NewAxisDefinition().
		WithPosition(dprec.NewVec3(0.0, -0.18, -1.37)).
		WithWidth(1.7).
		WithSuspensionLength(0.16).
		WithSpringLength(0.25).
		WithSpringFrequency(2.7).
		WithSpringDamping(0.8).
		WithLeftWheelDefinition(NewWheelDefinition().WithNodeName("BLWheel")).
		WithRightWheelDefinition(NewWheelDefinition().WithNodeName("BRWheel")).
		WithLeftHubDefinition(NewHubDefinition().WithNodeName("BLHub")).
		WithRightHubDefinition(NewHubDefinition().WithNodeName("BRHub")).
		WithMaxSteeringAngle(dprec.Degrees(0)).
		WithMaxAcceleration(145 * 1.4).
		WithMaxBraking(180 * 3.0).
		WithReverseRatio(0.5)

	return NewCarDefinition().
		WithChassisDefinition(chassisDef).
		WithAxisDefinition(frontAxisDef).
		WithAxisDefinition(rearAxisDef)
}

func (d *CarDefinition) ApplyToModel(scene *game.Scene, info CarApplyInfo) *Car {
	physicsScene := scene.Physics()

	// All car shapes share one collision reject group, so the chassis,
	// wheels and hubs never collide with each other.
	rejectGroup := physicsScene.NextCollisionRejectGroup()

	chassisNode := info.Model.FindNode(d.chassisDef.nodeName)
	chassisBody := physicsScene.Bodies().CreateHandle(info.Position, info.Rotation)
	chassisBody.SetMass(260.0)
	chassisBody.SetMomentOfInertia(physics.SymmetricMomentOfInertia(208.0))
	chassisBody.AttachCollisionBox(physics.CollisionBox{
		// rally-mka's box is 1.6 x 1.18 x 3.64 in full size;
		// lacking v0.25 takes half extents.
		Shape:                  shape3d.NewBox(dprec.NewVec3(0.0, 0.34, -0.3), shape3d.IdentityRotation(), dprec.NewVec3(0.8, 0.59, 1.82)),
		FrictionCoefficient:    0.5,
		RestitutionCoefficient: 0.0,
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

	var axes []*Axis
	for _, axisDef := range d.axesDef {
		springOffset := dprec.NewVec3(0.0, -axisDef.springLength, 0.0)

		leftWheel, leftHub := d.createWheel(scene, info, axisDef, chassisBody, rejectGroup, springOffset, 1.0, axisDef.leftWheelDef, axisDef.leftHubDef)
		rightWheel, rightHub := d.createWheel(scene, info, axisDef, chassisBody, rejectGroup, springOffset, -1.0, axisDef.rightWheelDef, axisDef.rightHubDef)

		axes = append(axes, &Axis{
			maxSteeringAngle: axisDef.maxSteeringAngle,
			maxAcceleration:  axisDef.maxAcceleration,
			maxBraking:       axisDef.maxBraking,
			reverseRatio:     axisDef.reverseRatio,
			leftWheel:        leftWheel,
			rightWheel:       rightWheel,
			leftHub:          leftHub,
			rightHub:         rightHub,
		})
	}

	return &Car{
		chassis: chassis,
		axes:    axes,
	}
}

func (d *CarDefinition) createWheel(scene *game.Scene, info CarApplyInfo, axisDef *AxisDefinition, chassisBody physics.BodyHandle, rejectGroup uint32, springOffset dprec.Vec3, side float64, wheelDef *WheelDefinition, hubDef *HubDefinition) (*Wheel, *Hub) {
	physicsScene := scene.Physics()

	wheelRelativePosition := dprec.Vec3Sum(
		axisDef.position,
		dprec.NewVec3(axisDef.width/2.0*side, 0.0, 0.0),
	)
	wheelAbsolutePosition := dprec.Vec3Sum(
		info.Position,
		dprec.QuatVec3Rotation(info.Rotation, wheelRelativePosition),
	)

	wheelNode := info.Model.FindNode(wheelDef.nodeName)
	wheelBody := physicsScene.Bodies().CreateHandle(wheelAbsolutePosition, info.Rotation)
	wheelBody.SetMass(20.0)
	wheelBody.SetMomentOfInertia(physics.SymmetricMomentOfInertia(0.9))
	wheelBody.AttachCollisionSphere(physics.CollisionSphere{
		Shape:                  shape3d.NewSphere(dprec.ZeroVec3(), 0.25),
		FrictionCoefficient:    1.0,
		RestitutionCoefficient: 0.0,
		Filtering: placement3d.FilterInfo{
			RejectGroup: rejectGroup,
		},
	})
	scene.BodyBindingSet().Bind(wheelNode, wheelBody.ID())

	// Steering: keeps the wheel's X axis parallel to a direction on the
	// chassis that the car system rotates with the steering angle.
	directionSolver := physics.NewMatchAxesSolver(physics.MatchAxesSolverConfig{
		PrimaryBodyAxis:   dprec.BasisXVec3(),
		SecondaryBodyAxis: dprec.BasisXVec3(),
	})
	physicsScene.PairConstraints().Create(chassisBody.ID(), wheelBody.ID(), physics.NewCompositePairConstraintSolver(
		physics.NewAxisDisplacementSolver(physics.AxisDisplacementSolverConfig{
			PrimaryBodyAnchorOffset:   wheelRelativePosition,
			PrimaryBodyAxis:           dprec.BasisXVec3(),
			SecondaryBodyAnchorOffset: dprec.ZeroVec3(),
			Displacement:              0.0,
		}),
		physics.NewAxisDisplacementSolver(physics.AxisDisplacementSolverConfig{
			PrimaryBodyAnchorOffset:   wheelRelativePosition,
			PrimaryBodyAxis:           dprec.BasisZVec3(),
			SecondaryBodyAnchorOffset: dprec.ZeroVec3(),
			Displacement:              0.0,
		}),
		physics.NewAxisRangeSolver(physics.AxisRangeSolverConfig{
			PrimaryBodyAnchorOffset:   dprec.ZeroVec3(),
			PrimaryBodyAxis:           dprec.BasisYVec3(),
			SecondaryBodyAnchorOffset: dprec.ZeroVec3(),
			MinDisplacement:           axisDef.position.Y - axisDef.suspensionLength,
			MaxDisplacement:           axisDef.position.Y,
			RestitutionCoefficient:    0.0,
		}),
		physics.NewCoiloverSolver(physics.CoiloverSolverConfig{
			PrimaryBodyAnchorOffset:   dprec.Vec3Sum(wheelRelativePosition, springOffset),
			SecondaryBodyAnchorOffset: dprec.ZeroVec3(),
			Frequency:                 axisDef.springFrequency,
			Damping:                   axisDef.springDamping,
			// rally-mka's coilover pulls the anchors together;
			// v0.25 needs the relaxed length spelled out.
			RelaxedLength: 0.0,
		}),
		directionSolver,
	))

	wheel := &Wheel{
		node:            wheelNode,
		body:            wheelBody,
		directionSolver: directionSolver,
	}

	var hub *Hub
	if hubDef != nil {
		hubNode := info.Model.FindNode(hubDef.nodeName)
		hubBody := physicsScene.Bodies().CreateHandle(wheelAbsolutePosition, info.Rotation)
		hubBody.SetMass(1.0)
		hubBody.SetMomentOfInertia(physics.SymmetricMomentOfInertia(0.01))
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
	chassis *Chassis
	axes    []*Axis
}

func (c *Car) Chassis() *Chassis {
	return c.chassis
}

func (c *Car) Axes() []*Axis {
	return c.axes
}

func (c *Car) Velocity() float64 {
	return c.Chassis().Body().Velocity().Length()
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
	maxSteeringAngle dprec.Angle
	maxAcceleration  float64
	maxBraking       float64
	reverseRatio     float64
	leftWheel        *Wheel
	rightWheel       *Wheel
	leftHub          *Hub
	rightHub         *Hub
}

func (a *Axis) MaxSteeringAngle() dprec.Angle {
	return a.maxSteeringAngle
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
	node            hierarchy.NodeID
	body            physics.BodyHandle
	directionSolver *physics.MatchAxesSolver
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
