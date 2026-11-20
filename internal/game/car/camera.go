package car

import (
	"log/slog"

	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/gomath/sprec"
	"github.com/mokiat/lacking/game"
	"github.com/mokiat/lacking/game/graphics"
	"github.com/mokiat/lacking/game/hierarchy"
	"github.com/mokiat/lacking/game/physics"
)

// CameraController positions the driver view, the bonnet view and
// the rear follow camera, and cycles between them with the C key.
// The chase view is ported from rally-mka's preset.FollowCameraSystem
// (without its keyboard orbit controls and ECS layer).
type CameraController struct {
	camera       *graphics.Camera
	node         hierarchy.NodeHandle
	targetBody   physics.BodyHandle
	anchorPos    dprec.Vec3
	cameraPos    dprec.Vec3
	views        []CameraViewParams
	active       int
	centerOfMass dprec.Vec3
	driverOrigin dprec.Vec3
	pendingLog   bool
}

func NewCameraController(scene *game.Scene, camera *graphics.Camera, targetBody physics.BodyHandle) *CameraController {
	nodeID := scene.Hierarchy().Nodes().Create()
	scene.CameraBindingSet().Bind(nodeID, camera)

	targetPosition := targetBody.Position()
	// The anchor starts behind the car, along its forward axis
	// (model +Z), so the chase view opens from the rear. The
	// anchor direction is fixed in world space afterwards; only
	// its distance is kept at anchorDistance.
	forward := dprec.QuatVec3Rotation(targetBody.Rotation(), dprec.NewVec3(0.0, 0.0, 1.0))
	anchorPos := dprec.Vec3Diff(targetPosition, dprec.Vec3Prod(forward, 6.0))
	return &CameraController{
		camera:     camera,
		node:       scene.Hierarchy().Nodes().Handle(nodeID),
		targetBody: targetBody,
		anchorPos:  anchorPos,
	}
}

// ApplyParams retunes the camera views live from reloaded params.
// The active view is kept when it still exists; otherwise the
// configured startup view is used.
func (c *CameraController) ApplyParams(params CameraParams) {
	activeName := c.ActiveViewName()
	c.views = append([]CameraViewParams(nil), params.Views...)
	c.active = 0
	if idx := c.indexOf(activeName); idx >= 0 {
		c.active = idx
	} else if idx := c.indexOf(params.ActiveView); idx >= 0 {
		c.active = idx
	}
	c.applyCurrentView()
}

// ApplyVehicleParams takes the driver eye position and the center of
// mass from the vehicle params. Both are chassis-local (the model
// frame); the controller compensates for the center of mass, since
// the body origin IS the center of mass.
func (c *CameraController) ApplyVehicleParams(params VehicleParams) {
	c.centerOfMass = vec3(params.Chassis.CenterOfMass)
	c.driverOrigin = dprec.Vec3Diff(vec3(params.Chassis.DriverOrigin), c.centerOfMass)
}

// Reset re-initializes the chase anchor behind the car, as at
// play start. It must be called after the car itself was reset,
// so the target body is already back on the start line. The
// active view is kept.
func (c *CameraController) Reset() {
	targetPosition := c.targetBody.Position()
	forward := dprec.QuatVec3Rotation(c.targetBody.Rotation(), dprec.NewVec3(0.0, 0.0, 1.0))
	c.anchorPos = dprec.Vec3Diff(targetPosition, dprec.Vec3Prod(forward, 6.0))
}

// CycleView switches to the next view in the configured order.
func (c *CameraController) CycleView() {
	if len(c.views) == 0 {
		return
	}
	c.active = (c.active + 1) % len(c.views)
	c.applyCurrentView()
}

// ActiveViewName returns the name of the current view.
func (c *CameraController) ActiveViewName() string {
	if len(c.views) == 0 || c.active >= len(c.views) {
		return ""
	}
	return c.views[c.active].Name
}

// CameraPosition returns the world-space camera position from the
// last update.
func (c *CameraController) CameraPosition() dprec.Vec3 {
	return c.cameraPos
}

func (c *CameraController) indexOf(name string) int {
	for i, view := range c.views {
		if view.Name == name {
			return i
		}
	}
	return -1
}

func (c *CameraController) applyCurrentView() {
	if len(c.views) == 0 {
		return
	}
	view := c.views[c.active]
	c.camera.SetFoV(sprec.Degrees(float32(view.FoV)))
	c.pendingLog = true
}

// Update repositions the camera. It is meant to be called on every
// fixed update.
func (c *CameraController) Update() {
	if len(c.views) == 0 {
		return
	}
	switch c.views[c.active].Kind {
	case CameraViewKindDriver:
		c.updateAttached(c.driverOrigin)
	case CameraViewKindHood:
		c.updateAttached(dprec.Vec3Diff(vec3(c.views[c.active].Position), c.centerOfMass))
	default: // chase
		c.updateChase()
	}
	if c.pendingLog {
		c.pendingLog = false
		slog.Info("camera view active", "view", c.views[c.active].Name,
			"fov", c.views[c.active].FoV, "cameraPos", c.cameraPos)
	}
}

// updateAttached puts the camera at a body-local offset and looks
// along the car's forward axis (model +Z). The camera rolls and
// pitches with the car.
func (c *CameraController) updateAttached(offset dprec.Vec3) {
	rotation := c.targetBody.Rotation()
	position := dprec.Vec3Sum(c.targetBody.Position(), dprec.QuatVec3Rotation(rotation, offset))
	c.cameraPos = position
	c.node.SetAbsoluteMatrix(dprec.TransformationMat4(
		dprec.QuatVec3Rotation(rotation, dprec.NewVec3(-1.0, 0.0, 0.0)),
		dprec.QuatVec3Rotation(rotation, dprec.NewVec3(0.0, 1.0, 0.0)),
		dprec.QuatVec3Rotation(rotation, dprec.NewVec3(0.0, 0.0, -1.0)),
		position,
	))
}

// updateChase repositions the camera behind the car, from a fixed
// world direction. It uses a camera anchor to achieve the smooth
// effect of a camera following the target.
func (c *CameraController) updateChase() {
	targetPosition := c.targetBody.Position()
	view := c.views[c.active]

	anchorVector := dprec.Vec3Diff(c.anchorPos, targetPosition)
	anchorVector = dprec.ResizedVec3(anchorVector, view.AnchorDistance)
	c.anchorPos = dprec.Vec3Sum(targetPosition, anchorVector)

	cameraVectorZ := anchorVector
	cameraVectorX := dprec.Vec3Cross(dprec.BasisYVec3(), cameraVectorZ)
	cameraVectorY := dprec.Vec3Cross(cameraVectorZ, cameraVectorX)

	matrix := dprec.Mat4MultiProd(
		dprec.TransformationMat4(
			dprec.UnitVec3(cameraVectorX),
			dprec.UnitVec3(cameraVectorY),
			dprec.UnitVec3(cameraVectorZ),
			targetPosition,
		),
		dprec.RotationMat4(dprec.Degrees(0), 0.0, 1.0, 0.0),
		dprec.RotationMat4(dprec.Degrees(view.Pitch), 1.0, 0.0, 0.0),
		dprec.TranslationMat4(0.0, 0.0, view.CameraDistance),
	)
	c.node.SetAbsoluteMatrix(matrix)
	// The translation column of the final matrix is the camera
	// position (the pitch rotation is already folded in).
	c.cameraPos = dprec.NewVec3(matrix.M14, matrix.M24, matrix.M34)
}
