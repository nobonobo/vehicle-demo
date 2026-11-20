package view

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"example.com/nobo/vehicle-demo/internal/game/car"
	"example.com/nobo/vehicle-demo/internal/ui/global"
	"example.com/nobo/vehicle-demo/internal/ui/model"
	"github.com/mokiat/gog/opt"
	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/gomath/sprec"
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

	carSystem        *car.CarSystem
	car              *car.Car
	cameraController *car.CameraController

	// TEMP DEBUG: suspension displacement log for the two-wheel
	// diagnosis, one line every 0.1 s in suspension-log.txt next
	// to the executable.
	suspensionLog      *os.File
	suspensionLogAccum float64
	suspensionLogTime  float64

	// Params hot reload: each file is checked every half second
	// and reloaded when its modification time changes.
	vehicleParamsFile paramsFileState
	cameraParamsFile  paramsFileState
	inputParamsFile   paramsFileState
	paramsReloadAccum float64
}

// paramsFileState tracks one hot-reloaded params file.
type paramsFileState struct {
	path          string
	modTime       time.Time
	failedModTime time.Time
}

func newParamsFileState(path string) paramsFileState {
	state := paramsFileState{path: path}
	if info, err := os.Stat(path); err == nil {
		state.modTime = info.ModTime()
		state.failedModTime = info.ModTime()
	}
	return state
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
	if c.suspensionLog != nil {
		c.suspensionLog.Close()
	}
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

	case ui.KeyCodeC:
		if event.Action == ui.KeyboardActionDown && c.cameraController != nil {
			c.cameraController.CycleView()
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

	// Course collision comes from the model itself: the ground and wall
	// meshes in course.glb carry the "collidable" marker, so packing
	// turns their triangles into a physics terrain that the engine
	// creates when the Course model is instantiated above. No
	// hand-built collider is needed here. (Friction 1.0, restitution
	// 0.3 for the generated meshes, per the lacking asset pipeline.)

	physicsScene.GlobalAccelerators().Create(physics.NewGravitySolver())

	// Vehicle (rally-mka model) on the start line of the south straight,
	// facing +X.
	vehiclePosition := dprec.NewVec3(0.0, 0.5, 34.0)
	vehicleRotation := dprec.RotationQuat(dprec.Degrees(90), dprec.BasisYVec3())
	vehicleModel := scene.InstantiateModel(game.ModelInfo{
		Template:  sceneData.Vehicle,
		Name:      opt.V("Vehicle"),
		Position:  opt.V(vehiclePosition),
		Rotation:  opt.V(vehicleRotation),
		IsDynamic: true,
	})
	// Params live in params/ next to the executable (vehicle.json,
	// camera.json, input.json); a missing file is created with the
	// defaults.
	vehicleParams, vehiclePath := car.LoadVehicleParamsOrDefault()
	cameraParams, cameraPath := car.LoadCameraParamsOrDefault()
	inputParams, inputPath := car.LoadInputParamsOrDefault()
	c.vehicleParamsFile = newParamsFileState(vehiclePath)
	c.cameraParamsFile = newParamsFileState(cameraPath)
	c.inputParamsFile = newParamsFileState(inputPath)

	vehicle := car.NewCarDefinitionFromParams(vehicleParams).ApplyToModel(scene, car.CarApplyInfo{
		Model:    vehicleModel,
		Position: vehiclePosition,
		Rotation: vehicleRotation,
	})
	c.carSystem = car.NewCarSystem(vehicle, car.CarKeyboardConfig{
		AccelerateKey:             ui.KeyCodeArrowUp,
		DecelerateKey:             ui.KeyCodeArrowDown,
		TurnLeftKey:               ui.KeyCodeArrowLeft,
		TurnRightKey:              ui.KeyCodeArrowRight,
		ShiftUpKey:                ui.KeyCodeD,
		ShiftDownKey:              ui.KeyCodeX,
		RecoverKey:                ui.KeyCodeR,
		AccelerationChangeSpeed:   inputParams.Keyboard.AccelerationChangeSpeed,
		DecelerationChangeSpeed:   inputParams.Keyboard.DecelerationChangeSpeed,
		SteeringChangeSpeed:       inputParams.Keyboard.SteeringChangeSpeed,
		SteeringRestoreSpeed:      inputParams.Keyboard.SteeringRestoreSpeed,
		RecoverEnabled:            inputParams.Keyboard.RecoverEnabled,
		SteeringSpeedLimitEnabled: inputParams.Keyboard.SteeringSpeedLimitEnabled,
	})
	c.car = vehicle

	// TEMP DEBUG: suspension displacement log for the two-wheel
	// diagnosis. The wheel/terrain contacts are tracked from the
	// solo-collision events.
	suspensionLog, suspensionLogPath := openSuspensionLog()
	c.suspensionLog = suspensionLog
	if c.suspensionLog != nil {
		fmt.Fprintln(c.suspensionLog, "# t[s] speed[m/s] roll[deg] chassisY[m] chassisContact(1/0) | per wheel: disp[m] contact(1/0) | range=[-0.34,-0.18] rest~-0.29, roll>0 = leaning left")
		physicsScene.SubscribeSoloCollision(func(bodyID physics.BodyID, terrainID physics.TerrainID, started bool) {
			vehicle.NoteSoloCollision(bodyID, started)
		})
		slog.Info("suspension log started", "path", suspensionLogPath)
	}

	graphicsCamera := c.createCamera(scene.Graphics())
	scene.Graphics().SetActiveCamera(graphicsCamera)
	c.cameraController = car.NewCameraController(scene, graphicsCamera, vehicle.Chassis().Body())
	c.cameraController.ApplyVehicleParams(vehicleParams)
	c.cameraController.ApplyParams(cameraParams)

	scene.SubscribeFixedUpdate(func(elapsedTime time.Duration) {
		c.carSystem.OnFixedUpdate(elapsedTime.Seconds())
		c.cameraController.Update()
		c.maybeReloadParams(elapsedTime.Seconds())
		c.maybeLogSuspension(elapsedTime.Seconds())
	})

	return &model.PlayScene{
		Scene: scene,
	}
}

// TEMP DEBUG: writes one suspension sample every 0.1 s to
// suspension-log.txt. Runs on the fixed-update thread.
func (c *playScreenComponent) maybeLogSuspension(elapsedSeconds float64) {
	if c.suspensionLog == nil || c.car == nil {
		return
	}
	c.suspensionLogAccum += elapsedSeconds
	if c.suspensionLogAccum < 0.1 {
		return
	}
	c.suspensionLogAccum = 0.0
	c.suspensionLogTime += 0.1
	state := c.car.SuspensionState()
	fmt.Fprintf(c.suspensionLog, "t=%.1f speed=%.1f roll=%.1f chassisY=%.2f chassisContact=%d",
		c.suspensionLogTime, state.Speed, state.RollDegrees, state.ChassisY, boolToInt(state.ChassisContact))
	for _, w := range state.Wheels {
		fmt.Fprintf(c.suspensionLog, " %s disp=%.3f contact=%d", w.Name, w.Displacement, boolToInt(w.Contact))
	}
	fmt.Fprintln(c.suspensionLog)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TEMP DEBUG: suspension log next to the executable, falling back to
// the working directory. Returns the file and its path.
func openSuspensionLog() (*os.File, string) {
	dir := "."
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	path := filepath.Join(dir, "suspension-log.txt")
	file, err := os.Create(path)
	if err != nil {
		slog.Warn("suspension log unavailable", "path", path, "error", err)
		return nil, ""
	}
	return file, path
}

// maybeReloadParams checks the three params files every half second
// and applies each one live when it changed. It runs on the
// fixed-update thread, so the apply cannot race the physics step.
func (c *playScreenComponent) maybeReloadParams(elapsedSeconds float64) {
	c.paramsReloadAccum += elapsedSeconds
	if c.paramsReloadAccum < 0.5 {
		return
	}
	c.paramsReloadAccum = 0.0
	c.reloadParamsFile(&c.vehicleParamsFile, "vehicle params", func(path string) error {
		params, err := car.LoadVehicleParams(path)
		if err != nil {
			return err
		}
		notes := c.carSystem.ApplyParams(params)
		c.cameraController.ApplyVehicleParams(params)
		slog.Info("vehicle params reloaded", "path", path,
			"maxAcceleration", params.Axes[0].MaxAcceleration,
			"springFrequency", params.Axes[0].SpringFrequency,
			"restartRequired", notes)
		return nil
	})
	c.reloadParamsFile(&c.cameraParamsFile, "camera params", func(path string) error {
		params, err := car.LoadCameraParams(path)
		if err != nil {
			return err
		}
		c.cameraController.ApplyParams(params)
		slog.Info("camera params reloaded", "path", path,
			"activeView", params.ActiveView)
		return nil
	})
	c.reloadParamsFile(&c.inputParamsFile, "input params", func(path string) error {
		params, err := car.LoadInputParams(path)
		if err != nil {
			return err
		}
		c.carSystem.ApplyInputParams(params)
		slog.Info("input params reloaded", "path", path,
			"accelerationChangeSpeed", params.Keyboard.AccelerationChangeSpeed,
			"recoverEnabled", params.Keyboard.RecoverEnabled,
			"steeringSpeedLimitEnabled", params.Keyboard.SteeringSpeedLimitEnabled)
		return nil
	})
}

// reloadParamsFile reloads one params file when it changed since the
// last successful load and since the last failed attempt, so a broken
// file is retried after the next edit instead of spamming the log.
func (c *playScreenComponent) reloadParamsFile(state *paramsFileState, label string, load func(path string) error) {
	if state.path == "" {
		return
	}
	info, err := os.Stat(state.path)
	if err != nil {
		return
	}
	if !info.ModTime().After(state.modTime) || !info.ModTime().After(state.failedModTime) {
		return
	}
	if err := load(state.path); err != nil {
		state.failedModTime = info.ModTime()
		slog.Warn(label+" reload failed, keeping previous values", "path", state.path, "error", err)
		return
	}
	state.modTime = info.ModTime()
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
