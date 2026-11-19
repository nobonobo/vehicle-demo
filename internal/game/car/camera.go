package car

import (
	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/lacking/game"
	"github.com/mokiat/lacking/game/graphics"
	"github.com/mokiat/lacking/game/hierarchy"
	"github.com/mokiat/lacking/game/physics"
)

// FollowCamera is a chase camera that smoothly follows the car,
// ported from rally-mka's preset.FollowCameraSystem (without its
// keyboard orbit controls and ECS layer).
type FollowCamera struct {
	node       hierarchy.NodeHandle
	targetBody physics.BodyHandle
	anchorPos  dprec.Vec3
	anchorDist float64
	cameraDist float64
	pitchAngle dprec.Angle
	yawAngle   dprec.Angle
	zoom       float64
}

func NewFollowCamera(scene *game.Scene, camera *graphics.Camera, targetBody physics.BodyHandle) *FollowCamera {
	nodeID := scene.Hierarchy().Nodes().Create()
	scene.CameraBindingSet().Bind(nodeID, camera)

	targetPosition := targetBody.Position()
	return &FollowCamera{
		node:       scene.Hierarchy().Nodes().Handle(nodeID),
		targetBody: targetBody,
		anchorPos:  dprec.Vec3Sum(targetPosition, dprec.NewVec3(0.0, 0.0, -6.0)),
		anchorDist: 6.0,
		cameraDist: 15.0,
		pitchAngle: dprec.Degrees(-35),
		yawAngle:   dprec.Degrees(0),
		zoom:       1.0,
	}
}

// Update repositions the camera behind the car. It is meant to be
// called on every fixed update.
func (c *FollowCamera) Update() {
	targetPosition := c.targetBody.Position()

	// We use a camera anchor to achieve the smooth effect of a
	// camera following the target.
	anchorVector := dprec.Vec3Diff(c.anchorPos, targetPosition)
	anchorVector = dprec.ResizedVec3(anchorVector, c.anchorDist)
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
		dprec.RotationMat4(c.yawAngle, 0.0, 1.0, 0.0),
		dprec.RotationMat4(c.pitchAngle, 1.0, 0.0, 0.0),
		dprec.TranslationMat4(0.0, 0.0, c.cameraDist*c.zoom),
	)
	c.node.SetAbsoluteMatrix(matrix)
}
