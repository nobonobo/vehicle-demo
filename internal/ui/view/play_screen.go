package view

import (
	"time"

	"example.com/nobo/vehicle-demo/internal/game/car"
	"example.com/nobo/vehicle-demo/internal/ui/global"
	"example.com/nobo/vehicle-demo/internal/ui/model"
	"github.com/mokiat/gog/opt"
	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/gomath/sprec"
	"github.com/mokiat/lacking/core/spatial/shape3d"
	"github.com/mokiat/lacking/debug/metric/metricui"
	"github.com/mokiat/lacking/game"
	"github.com/mokiat/lacking/game/graphics"
	"github.com/mokiat/lacking/game/physics"
	"github.com/mokiat/lacking/ui"
	co "github.com/mokiat/lacking/ui/component"
	"github.com/mokiat/lacking/ui/layout"
	"github.com/mokiat/lacking/ui/std"
)

var PlayScreen = co.Define[*playScreenComponent]()

type PlayScreenData struct {
	AppModel  *model.ApplicationModel
	PlayModel *model.PlayModel
}

type playScreenComponent struct {
	co.BaseComponent

	debugVisible bool

	engine      *game.Engine
	resourceSet *game.ResourceSet

	appModel  *model.ApplicationModel
	playModel *model.PlayModel

	carSystem    *car.CarSystem
	followCamera *car.FollowCamera
}

var _ ui.ElementKeyboardHandler = (*playScreenComponent)(nil)

func (c *playScreenComponent) OnCreate() {
	c.debugVisible = false

	globalState := co.TypedValue[global.State](c.Scope())
	c.engine = globalState.Engine
	c.resourceSet = globalState.ResourceSet

	componentData := co.GetData[PlayScreenData](c.Properties())
	c.appModel = componentData.AppModel
	c.playModel = componentData.PlayModel

	playScene := c.playModel.Scene()
	if playScene == nil {
		playScene = c.createScene()
		c.playModel.SetScene(playScene)
	}
	c.engine.SetActiveScene(playScene.Scene)
	c.engine.ResetDeltaTime()
}

func (c *playScreenComponent) OnDelete() {
	c.engine.SetActiveScene(nil)
}

func (c *playScreenComponent) OnKeyboardEvent(element *ui.Element, event ui.KeyboardEvent) bool {
	switch event.Code {

	case ui.KeyCodeEscape:
		co.Window(c.Scope()).Close()
		return true

	case ui.KeyCodeTab:
		if event.Action == ui.KeyboardActionDown {
			c.debugVisible = !c.debugVisible
			c.Invalidate()
		}
		return true

	default:
		if c.carSystem != nil {
			return c.carSystem.OnKeyboardEvent(event)
		}
		return false
	}
}

func (c *playScreenComponent) Render() co.Instance {
	return co.New(std.Element, func() {
		co.WithData(std.ElementData{
			Essence:       c,
			CanAutoFocus:  opt.V(true),
			CreateFocused: true,
			Layout:        layout.Anchor(),
		})

		if c.debugVisible {
			co.WithChild("flamegraph", co.New(metricui.FlameGraph, func() {
				co.WithData(metricui.FlameGraphData{
					UpdateInterval: time.Second,
				})
				co.WithLayoutData(layout.Data{
					Top:   opt.V(0),
					Left:  opt.V(0),
					Right: opt.V(0),
				})
			}))
		}
	})
}

func (c *playScreenComponent) createScene() *model.PlayScene {
	sceneData := c.playModel.Data()

	scene := c.engine.CreateScene(game.SceneInfo{
		IncludeECS: opt.V(false),
	})

	scene.InstantiateModel(game.ModelInfo{
		Template:  sceneData.Scene,
		Name:      opt.V("Scene"),
		IsDynamic: false,
	})

	scene.InstantiateModel(game.ModelInfo{
		Template:  sceneData.Course,
		Name:      opt.V("Course"),
		IsDynamic: false,
	})

	physicsScene := scene.Physics()

	// rally-mka softens the impulse solver; the default is too stiff
	// for the car suspension.
	physicsScene.SetImpulseDriftAdjustmentRatio(0.06)

	// Course ground: a terrain (static, immovable geometry) so the car
	// can drive on it. Unlike a body, a terrain has no mass, velocity or
	// transform of its own, so the contact solver never yields it to the
	// car. Meshes are specified in world space; the course sits at the
	// origin, so the numbers match the Blender course directly (ground
	// top at y=0, 40 x 30, walls 1 high around the perimeter).
	courseTerrain := physicsScene.Terrains().CreateHandle()
	courseTerrain.AttachCollisionMesh(physics.CollisionMesh{
		Shape:                  boxMesh(dprec.NewVec3(0.0, -0.25, 0.0), dprec.NewVec3(20.0, 0.25, 15.0)),
		FrictionCoefficient:    0.8,
		RestitutionCoefficient: 0.0,
	})
	courseTerrain.AttachCollisionMesh(physics.CollisionMesh{
		Shape:                  boxMesh(dprec.NewVec3(0.0, 0.5, 15.0), dprec.NewVec3(20.0, 0.5, 0.25)),
		FrictionCoefficient:    0.5,
		RestitutionCoefficient: 0.3,
	})
	courseTerrain.AttachCollisionMesh(physics.CollisionMesh{
		Shape:                  boxMesh(dprec.NewVec3(0.0, 0.5, -15.0), dprec.NewVec3(20.0, 0.5, 0.25)),
		FrictionCoefficient:    0.5,
		RestitutionCoefficient: 0.3,
	})
	courseTerrain.AttachCollisionMesh(physics.CollisionMesh{
		Shape:                  boxMesh(dprec.NewVec3(20.0, 0.5, 0.0), dprec.NewVec3(0.25, 0.5, 15.0)),
		FrictionCoefficient:    0.5,
		RestitutionCoefficient: 0.3,
	})
	courseTerrain.AttachCollisionMesh(physics.CollisionMesh{
		Shape:                  boxMesh(dprec.NewVec3(-20.0, 0.5, 0.0), dprec.NewVec3(0.25, 0.5, 15.0)),
		FrictionCoefficient:    0.5,
		RestitutionCoefficient: 0.3,
	})

	physicsScene.GlobalAccelerators().Create(physics.NewGravitySolver())

	// Vehicle (rally-mka model) on the start line, facing +X.
	vehiclePosition := dprec.NewVec3(-14.0, 0.5, 0.0)
	vehicleRotation := dprec.RotationQuat(dprec.Degrees(90), dprec.BasisYVec3())
	vehicleModel := scene.InstantiateModel(game.ModelInfo{
		Template:  sceneData.Vehicle,
		Name:      opt.V("Vehicle"),
		Position:  opt.V(vehiclePosition),
		Rotation:  opt.V(vehicleRotation),
		IsDynamic: true,
	})
	vehicle := car.NewRallyCarDefinition().ApplyToModel(scene, car.CarApplyInfo{
		Model:    vehicleModel,
		Position: vehiclePosition,
		Rotation: vehicleRotation,
	})
	c.carSystem = car.NewCarSystem(vehicle, car.CarKeyboardConfig{
		AccelerateKey:           ui.KeyCodeArrowUp,
		DecelerateKey:           ui.KeyCodeArrowDown,
		TurnLeftKey:             ui.KeyCodeArrowLeft,
		TurnRightKey:            ui.KeyCodeArrowRight,
		ShiftUpKey:              ui.KeyCodeD,
		ShiftDownKey:            ui.KeyCodeR,
		RecoverKey:              ui.KeyCodeLeftShift,
		AccelerationChangeSpeed: 2.0,
		DecelerationChangeSpeed: 4.0,
		SteeringChangeSpeed:     3.0,
		SteeringRestoreSpeed:    6.0,
	})

	followCamera := c.createCamera(scene.Graphics())
	followCamera.SetFoV(sprec.Degrees(66))
	scene.Graphics().SetActiveCamera(followCamera)
	c.followCamera = car.NewFollowCamera(scene, followCamera, vehicle.Chassis().Body())

	scene.SubscribeFixedUpdate(func(elapsedTime time.Duration) {
		c.carSystem.OnFixedUpdate(elapsedTime.Seconds())
		c.followCamera.Update()
	})

	return &model.PlayScene{
		Scene: scene,
	}
}

// boxMesh builds a closed triangle mesh for an axis-aligned box centered
// at center with the given half extents. Triangles are wound so their
// normals point outward.
func boxMesh(center, half dprec.Vec3) shape3d.Mesh {
	cx, cy, cz := center.X, center.Y, center.Z
	hx, hy, hz := half.X, half.Y, half.Z
	v0 := dprec.NewVec3(cx-hx, cy-hy, cz-hz)
	v1 := dprec.NewVec3(cx+hx, cy-hy, cz-hz)
	v2 := dprec.NewVec3(cx+hx, cy+hy, cz-hz)
	v3 := dprec.NewVec3(cx-hx, cy+hy, cz-hz)
	v4 := dprec.NewVec3(cx-hx, cy-hy, cz+hz)
	v5 := dprec.NewVec3(cx+hx, cy-hy, cz+hz)
	v6 := dprec.NewVec3(cx+hx, cy+hy, cz+hz)
	v7 := dprec.NewVec3(cx-hx, cy+hy, cz+hz)
	return shape3d.NewMesh([]shape3d.Triangle{
		// Bottom (-Y)
		shape3d.NewTriangle(v0, v5, v4),
		shape3d.NewTriangle(v0, v1, v5),
		// Top (+Y)
		shape3d.NewTriangle(v3, v6, v2),
		shape3d.NewTriangle(v3, v7, v6),
		// Front (+Z)
		shape3d.NewTriangle(v4, v5, v6),
		shape3d.NewTriangle(v4, v6, v7),
		// Back (-Z)
		shape3d.NewTriangle(v1, v0, v3),
		shape3d.NewTriangle(v1, v3, v2),
		// Right (+X)
		shape3d.NewTriangle(v1, v6, v5),
		shape3d.NewTriangle(v1, v2, v6),
		// Left (-X)
		shape3d.NewTriangle(v0, v7, v3),
		shape3d.NewTriangle(v0, v4, v7),
	})
}

func (c *playScreenComponent) createCamera(scene *graphics.Scene) *graphics.Camera {
	result := scene.CreateCamera()
	result.SetFoVMode(graphics.FoVModeHorizontalPlus)
	result.SetFoV(sprec.Degrees(30))
	result.SetAutoExposure(false)
	result.SetExposure(1.0)
	result.SetAutoFocus(false)
	result.SetAutoExposureSpeed(0.1)
	result.SetCascadeDistances([]float32{32.0})
	return result
}
