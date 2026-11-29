package view

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"example.com/nobo/vehicle-demo/internal/game/car"
	"example.com/nobo/vehicle-demo/internal/game/input"
	"example.com/nobo/vehicle-demo/internal/ui/global"
	"example.com/nobo/vehicle-demo/internal/ui/model"
	"example.com/nobo/vehicle-demo/internal/ui/widget"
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
	playScene *model.PlayScene

	carSystem        *car.CarSystem
	engineSound      *car.EngineSound
	slipSound        *car.SlipSound
	car              *car.Car
	cameraController *car.CameraController
	skidMarkSystem   *car.SkidMarkSystem
	smokeSystem      *car.SmokeSystem

	// input is the game's inputkit provider (global state):
	// the scene's fixed-update closure advances it, and this
	// component reads the gamepad's screen buttons from it
	// (menu / action / camera / menu navigation).
	input *input.Provider

	// Menu navigation state for the escape menu: the
	// application operations polled from the input provider
	// (up / down / confirm) move and confirm the selection.
	menuNav menuNavigator

	// Escape menu: while open, the scene is frozen (time stands
	// still) and the menu offers Resume, Restart and Home.
	menuOpen bool

	// Play-start pose, for Restart.
	vehicleStartPosition dprec.Vec3
	vehicleStartRotation dprec.Quat

	// TEMP DEBUG: suspension displacement log for the two-wheel
	// diagnosis, one line every 0.1 s in suspension-log.txt next
	// to the executable.
	suspensionLog      *os.File
	fxLogAccum         float64 // TEMP DEBUG: skid/smoke pool counters
	suspensionLogAccum float64
	suspensionLogTime  float64

	// TEMP DEBUG: wheel spin / slip log for the road-load
	// reaction diagnosis, one line every 0.05 s in spin-log.txt
	// next to the executable.
	spinLog      *os.File
	spinLogAccum float64
	spinLogTime  float64

	// Input log: whether a gamepad is attached (idx 0, or -1
	// when none is), with the raw trigger readings and the
	// resolved throttle/brake values, one line every 0.2 s in
	// input-log.txt next to the executable.
	inputLog      *os.File
	inputLogAccum float64
	inputLogTime  float64
	inputLogIdx   int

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
	c.input = globalState.Input

	componentData := co.GetData[PlayScreenData](c.Properties())
	c.appModel = componentData.AppModel
	c.playModel = componentData.PlayModel

	playScene := c.playModel.Scene()
	cached := playScene != nil
	if cached && c.playModel.Data() != nil && playScene.Stage != c.playModel.Data().Stage {
		// The player picked a different stage: the cached
		// scene still holds the old course, so drop it and
		// build a fresh one from the new data below.
		cached = false
		playScene = nil
	}
	if !cached {
		playScene = c.createScene()
		c.playModel.SetScene(playScene)
	}
	c.playScene = playScene
	c.bindPlayScene()
	if cached {
		// Coming back from Home starts a fresh run, exactly like
		// Restart: the car is back on the start line.
		c.restart()
	}
	// The scene is always live on entry (it may have been left
	// frozen by the menu, e.g. when going Home from the menu).
	playScene.Scene.Unfreeze()
	c.engine.SetActiveScene(playScene.Scene)
	c.engine.ResetDeltaTime()
	if c.engineSound != nil {
		c.engineSound.Start()
	}
	if c.slipSound != nil {
		c.slipSound.Start()
	}
}

func (c *playScreenComponent) OnDelete() {
	global.SetFrameHook(nil)
	if c.engineSound != nil {
		c.engineSound.Stop()
	}
	if c.slipSound != nil {
		c.slipSound.Stop()
	}
	if c.input != nil {
		c.input.StopSlipRumble()
		c.input.StopWheelForce()
	}
	if c.playScene != nil {
		c.playScene.Session = nil
	}
	if c.suspensionLog != nil {
		c.suspensionLog.Close()
	}
	if c.spinLog != nil {
		c.spinLog.Close()
	}
	if c.inputLog != nil {
		c.inputLog.Close()
	}
	c.engine.SetActiveScene(nil)
}

// bindPlayScene attaches this component to the (possibly cached)
// play scene. The driving objects are shared across entries, while
// the suspension log and the params file states are per entry: the
// previous entry closed the log, and the file states must start
// from the files' current modification times so re-entering the
// view does not trigger a spurious reload.
func (c *playScreenComponent) bindPlayScene() {
	scene := c.playScene
	c.carSystem = scene.CarSystem
	c.engineSound = scene.EngineSound
	c.slipSound = scene.SlipSound
	c.car = scene.Car
	c.cameraController = scene.CameraController
	c.skidMarkSystem = scene.SkidMarkSystem
	c.smokeSystem = scene.SmokeSystem
	c.vehicleStartPosition = scene.StartPosition
	c.vehicleStartRotation = scene.StartRotation
	scene.Session = c

	// A skid mode edit made outside the play view (the params
	// hot-reload only runs while playing) takes effect on entry.
	if params, err := car.LoadVehicleParams(scene.VehicleParamsPath); err == nil {
		c.applySkidMode(params.Skid.Mode)
	}

	// TEMP DEBUG: reopen the suspension log for this entry.
	suspensionLog, suspensionLogPath := openSuspensionLog()
	c.suspensionLog = suspensionLog
	if c.suspensionLog != nil {
		fmt.Fprintln(c.suspensionLog, "# t[s] speed[m/s] roll[deg] chassisY[m] chassisContact(1/0) | per wheel: disp[m] contact(1/0) | range=[-0.34,-0.18] rest~-0.29, roll>0 = leaning left")
		slog.Info("suspension log started", "path", suspensionLogPath)
	}

	// TEMP DEBUG: reopen the spin log for this entry.
	spinLog, spinLogPath := openSpinLog()
	c.spinLog = spinLog
	if c.spinLog != nil {
		fmt.Fprintln(c.spinLog, "# t[s] speed[m/s] | per wheel FL FR BL BR: spin[rad/s] surf[m/s] vfwd[m/s] slip[m/s] contact(1/0) disp[m]")
		slog.Info("spin log started", "path", spinLogPath)
	}

	// Reopen the input log for this entry.
	inputLog, inputLogPath := openInputLog()
	c.inputLog = inputLog
	c.inputLogIdx = -2 // force a "# gamepad idx" line on the first row
	if c.inputLog != nil {
		fmt.Fprintln(c.inputLog, "# t[s] idx lt rt thr brk accel decel speed | idx=gamepad attached (0, -1=none), lt/rt=raw triggers, thr/brk=gamepad throttle/brake values, accel/decel=car inputs")
		slog.Info("input log started", "path", inputLogPath)
	}

	c.vehicleParamsFile = newParamsFileState(scene.VehicleParamsPath)
	c.cameraParamsFile = newParamsFileState(scene.CameraParamsPath)
	c.inputParamsFile = newParamsFileState(scene.InputParamsPath)
}

var _ model.PlaySession = (*playScreenComponent)(nil)

// OnFixedUpdate advances the car, the camera, the params reload
// and the suspension log for one fixed step. It is called by the
// scene's fixed-update closure through the play scene's Session,
// so it always runs on the currently active component. The
// closure has already advanced the input provider for this step.
//
// The application operations are polled first (see
// pollMenuInput): the menu operation toggles the escape menu,
// confirm activates the selected item and up / down navigate
// it, from any device bound in uimapping.json. While the menu
// is open the step returns right after that poll — but note
// the scene is frozen then, so this step stops running
// altogether and pollFrozenMenu takes over the polling from
// the render loop until the menu closes.
func (c *playScreenComponent) OnFixedUpdate(elapsedSeconds float64) {
	c.pollMenuInput()
	if c.menuOpen {
		return
	}
	if c.input != nil && c.input.CameraPressed() && c.cameraController != nil {
		c.cameraController.CycleView()
	}
	c.carSystem.OnFixedUpdate(elapsedSeconds)
	if c.engineSound != nil {
		c.engineSound.Update(elapsedSeconds, c.carSystem.EngineRPM(), c.carSystem.Throttle())
	}
	if c.slipSound != nil {
		c.slipSound.Update(elapsedSeconds, c.carSystem.SlipSoundLevel())
	}
	if c.input != nil {
		c.input.SlipRumble(elapsedSeconds, c.carSystem.SlipSoundLevel())
		c.input.WheelForce(c.carSystem.SteeringTorque())
	}
	c.cameraController.Update()
	if c.skidMarkSystem != nil {
		c.skidMarkSystem.Update(elapsedSeconds)
	}
	if c.smokeSystem != nil {
		c.smokeSystem.Update(elapsedSeconds)
	}
	// TEMP DEBUG: skid/smoke pool counters every 2 s, to tell
	// emission stops from rendering stops.
	c.fxLogAccum += elapsedSeconds
	if c.fxLogAccum >= 2.0 {
		c.fxLogAccum = 0
		if c.skidMarkSystem != nil && c.smokeSystem != nil {
			slog.Info("fx counters",
				"skidPlaced", c.skidMarkSystem.PlacedTotal(),
				"skidActive", c.skidMarkSystem.ActiveCount(),
				"smokeSpawned", c.smokeSystem.SpawnedTotal(),
				"smokeActive", c.smokeSystem.ActiveCount())
		}
	}
	c.maybeReloadParams(elapsedSeconds)
	c.maybeLogSuspension(elapsedSeconds)
	c.maybeLogSpin(elapsedSeconds)
	c.maybeLogInput(elapsedSeconds)
}

// restart returns the car to its play-start state: back on the
// start line, at a standstill, with the camera behind it.
func (c *playScreenComponent) restart() {
	if c.car == nil {
		return
	}
	c.car.Reset(c.vehicleStartPosition, c.vehicleStartRotation)
	c.carSystem.Reset()
	c.cameraController.Reset()
	if c.skidMarkSystem != nil {
		c.skidMarkSystem.Reset()
	}
	if c.smokeSystem != nil {
		c.smokeSystem.Reset()
	}
	c.suspensionLogAccum = 0
	c.suspensionLogTime = 0
	if c.suspensionLog != nil {
		fmt.Fprintln(c.suspensionLog, "# restart")
	}
}

// activateMenuItem runs the escape menu item that is currently
// selected through menu navigation, exactly like clicking it.
func (c *playScreenComponent) activateMenuItem() {
	switch c.menuNav.Selected() {
	case 0:
		c.onResumeClicked()
	case 1:
		c.onRestartClicked()
	case 2:
		c.onHomeClicked()
	}
}

func (c *playScreenComponent) onResumeClicked() {
	c.setMenuOpen(false)
}

func (c *playScreenComponent) onRestartClicked() {
	c.restart()
	c.setMenuOpen(false)
}

func (c *playScreenComponent) onHomeClicked() {
	// The scene stays frozen while on Home; OnCreate unfreezes
	// it when Play is entered again.
	c.menuOpen = false
	global.SetFrameHook(nil)
	c.appModel.SetActiveView(model.ViewNameHome)
}

// pollMenuInput polls the application operations once, after
// the input provider has been advanced for this step or
// frame: the menu operation toggles the escape menu, and
// while it is open, confirm activates the selected item and
// up / down move the selection. Every device bound in
// uimapping.json drives this — keyboard, gamepad and stick
// alike.
func (c *playScreenComponent) pollMenuInput() {
	if c.input == nil {
		return
	}
	if c.input.MenuPressed() {
		c.setMenuOpen(!c.menuOpen)
	}
	if !c.menuOpen {
		return
	}
	if c.input.ActionPressed() {
		c.activateMenuItem()
	}
	delta := 0
	if c.input.NavUpPressed() {
		delta = -1
	}
	if c.input.NavDownPressed() {
		delta = 1
	}
	if delta != 0 && c.menuNav.ApplyMove(delta) {
		c.Invalidate()
	}
}

// pollFrozenMenu is the frame hook registered while the
// escape menu is open. Freezing the scene stops its fixed
// updates, which are what normally advance the input
// provider, so the menu would otherwise hear nothing from
// the keyboard or the gamepad (only the mouse, whose clicks
// are UI events, kept working). The hook runs once per
// rendered frame on the UI thread and advances the provider
// itself, so the uimapping operations stay live while the
// world stands still.
func (c *playScreenComponent) pollFrozenMenu() {
	if !c.menuOpen || c.input == nil {
		return
	}
	c.input.Update()
	c.pollMenuInput()
}

// setMenuOpen opens or closes the escape menu. While the menu is
// open the scene is frozen, so time stands still: the physics,
// the camera, the params reload and the log all stop, and resume
// exactly where they left off when the menu closes. The menu
// itself still renders and its buttons still work while frozen,
// and the frame hook (pollFrozenMenu) keeps the application
// operations polling despite the freeze.
func (c *playScreenComponent) setMenuOpen(open bool) {
	c.menuOpen = open
	if open {
		// Every menu opening starts on the first item (Resume).
		c.menuNav = newMenuNavigator(3)
	}
	if open {
		global.SetFrameHook(c.pollFrozenMenu)
	} else {
		global.SetFrameHook(nil)
	}
	if c.playScene != nil && c.playScene.Scene != nil {
		if open {
			c.playScene.Scene.Freeze()
		} else {
			c.playScene.Scene.Unfreeze()
		}
	}
	if c.engineSound != nil {
		if open {
			c.engineSound.Pause()
		} else {
			c.engineSound.Resume()
		}
	}
	if c.slipSound != nil {
		if open {
			c.slipSound.Pause()
		} else {
			c.slipSound.Resume()
		}
	}
	if open && c.input != nil {
		c.input.StopSlipRumble()
		c.input.StopWheelForce()
	}
	c.Invalidate()
}

func (c *playScreenComponent) OnKeyboardEvent(element *ui.Element, event ui.KeyboardEvent) bool {
	// Only the screen's own keys are handled here: Tab
	// (debug overlay) and C (camera). Everything else —
	// the driving keys and the menu operations alike — is
	// polled by the inputkit provider (see
	// internal/game/input): Escape opens and closes the
	// menu as the provider's menu operation, so a key
	// held when the menu opens cannot stick either — the
	// provider reads the live state every step.
	switch event.Code {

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

		co.WithChild("hud-cluster", co.New(widget.Cluster, func() {
			co.WithLayoutData(layout.Data{
				Right:  opt.V(16),
				Bottom: opt.V(16),
				Width:  opt.V(208),
				Height: opt.V(208),
			})
			co.WithData(widget.ClusterData{
				Values: func() widget.ClusterValues {
					values := widget.ClusterValues{Gear: "-"}
					if c.carSystem != nil {
						values.RPM = c.carSystem.EngineRPM()
						values.MaxRPM = c.carSystem.MaxEngineRPM()
						values.Gear = c.carSystem.GearLabel()
					}
					if c.car != nil {
						// Road speed along the car's forward
						// direction, like the spin log: sideways
						// sliding does not count as speed.
						body := c.car.Chassis().Body()
						forward := dprec.QuatVec3Rotation(body.Rotation(), dprec.NewVec3(0, 0, 1))
						speed := dprec.Vec3Dot(body.Velocity(), forward) * 3.6
						if speed < 0 {
							speed = -speed
						}
						values.SpeedKmh = speed
					}
					return values
				},
			})
		}))

		if c.menuOpen {
			co.WithChild("pause-menu", co.New(std.Container, func() {
				co.WithLayoutData(layout.Data{
					Top:    opt.V(0),
					Bottom: opt.V(0),
					Left:   opt.V(0),
					Right:  opt.V(0),
				})
				co.WithData(std.ContainerData{
					BackgroundColor: opt.V(ui.RGBA(0, 0, 0, 128)),
					Layout:          layout.Anchor(),
				})

				co.WithChild("panel", co.New(std.Container, func() {
					co.WithLayoutData(layout.Data{
						Width:            opt.V(320),
						HorizontalCenter: opt.V(0),
						VerticalCenter:   opt.V(0),
					})
					co.WithData(std.ContainerData{
						BackgroundColor: opt.V(ui.RGBA(0, 0, 0, 192)),
						Layout: layout.Vertical(layout.VerticalSettings{
							ContentAlignment: layout.HorizontalAlignmentCenter,
							ContentSpacing:   15,
						}),
					})

					co.WithChild("resume-button", co.New(widget.Button, func() {
						co.WithData(widget.ButtonData{
							Text:     "Resume",
							Selected: c.menuNav.Selected() == 0,
						})
						co.WithCallbackData(widget.ButtonCallbackData{
							OnClick: c.onResumeClicked,
						})
					}))

					co.WithChild("restart-button", co.New(widget.Button, func() {
						co.WithData(widget.ButtonData{
							Text:     "Restart",
							Selected: c.menuNav.Selected() == 1,
						})
						co.WithCallbackData(widget.ButtonCallbackData{
							OnClick: c.onRestartClicked,
						})
					}))

					co.WithChild("home-button", co.New(widget.Button, func() {
						co.WithData(widget.ButtonData{
							Text:     "Home",
							Selected: c.menuNav.Selected() == 2,
						})
						co.WithCallbackData(widget.ButtonCallbackData{
							OnClick: c.onHomeClicked,
						})
					}))
				}))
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

	// Vehicle (rally-mka model) on the start line of the
	// generated course (see cmd/coursegen: the spawn it
	// reports for the generated course), facing +X. The start pad
	// is flat (road surface y~0 at x=12) and the chassis
	// rests at ~0.51, so spawn a little above rest height
	// and let the car settle onto its suspension.
	vehiclePosition := dprec.NewVec3(12.0, 0.65, 0.0)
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

	vehicle := car.NewCarDefinitionFromParams(vehicleParams).ApplyToModel(scene, car.CarApplyInfo{
		Model:    vehicleModel,
		Position: vehiclePosition,
		Rotation: vehicleRotation,
	})
	carSystem := car.NewCarSystem(vehicle, car.CarInputConfig{
		RecoverEnabled:            inputParams.Keyboard.RecoverEnabled,
		SteeringSpeedLimitEnabled: inputParams.Keyboard.SteeringSpeedLimitEnabled,
	})
	// The car is driven by the game's inputkit provider: it is
	// shared by every screen (global state), and the fixed
	// update closure below advances it once per step. The
	// input params tune it (response speeds, gamepad enabled /
	// deadzone) as well as the car system's assists.
	carSystem.SetInput(c.input)
	applyInputParams(c.input, inputParams)
	// Engine sound: a synthesized loop whose rate follows the
	// revs. Created with the scene, like the skid marks and the
	// smoke, so it survives Home -> Play re-entries; the
	// component starts and stops it per entry.
	engineSound := car.NewEngineSound(c.engine.Audio(), vehicleParams.Engine, vehicleParams.Sound)

	// Slip sound: a synthesized noise loop whose gain follows
	// how hard the tires scrub. Created with the scene, like the
	// engine sound.
	slipSound := car.NewSlipSound(c.engine.Audio(), vehicleParams.Sound)

	carSystem.ApplyInputParams(inputParams)

	// TEMP DEBUG: the wheel/terrain contacts are tracked from the
	// solo-collision events for the suspension log (opened per
	// entry in bindPlayScene).
	physicsScene.SubscribeSoloCollision(func(bodyID physics.BodyID, terrainID physics.TerrainID, started bool) {
		vehicle.NoteSoloCollision(bodyID, started)
	})

	graphicsCamera := c.createCamera(scene.Graphics())
	scene.Graphics().SetActiveCamera(graphicsCamera)
	cameraController := car.NewCameraController(scene, graphicsCamera, vehicle.Chassis().Body())
	cameraController.ApplyVehicleParams(vehicleParams)
	cameraController.ApplyParams(cameraParams)

	// Skid marks: a pool of dark quads, laid where the wheels
	// slip. Created with the scene so the mark nodes survive
	// Home -> Play re-entries. The template follows the skid
	// rendering mode from the vehicle params: flat quads, or
	// normal-mapped quads that shade like grooves.
	skidMode := vehicleParams.Skid.Mode
	skidTemplate := sceneData.SkidMark
	if skidMode == car.SkidModeBump && sceneData.SkidMarkBump != nil {
		skidTemplate = sceneData.SkidMarkBump
	}
	var skidMarkSystem *car.SkidMarkSystem
	if skidTemplate != nil {
		skidMarkSystem = car.NewSkidMarkSystem(scene, skidTemplate, vehicle)
	}
	slog.Info("skid marks", "mode", skidMode)

	// Tire smoke: a pool of translucent puffs, emitted where the
	// wheels slip. Created with the scene, like the skid marks,
	// so the puff nodes survive Home -> Play re-entries.
	var smokeSystem *car.SmokeSystem
	if sceneData.Smoke != nil {
		smokeSystem = car.NewSmokeSystem(scene, sceneData.Smoke, vehicle)
	}

	playScene := &model.PlayScene{
		Scene:             scene,
		Stage:             sceneData.Stage,
		CarSystem:         carSystem,
		EngineSound:       engineSound,
		SlipSound:         slipSound,
		Car:               vehicle,
		CameraController:  cameraController,
		SkidMarkSystem:    skidMarkSystem,
		SkidMarkFlat:      sceneData.SkidMark,
		SkidMarkBump:      sceneData.SkidMarkBump,
		SkidMode:          skidMode,
		SmokeSystem:       smokeSystem,
		StartPosition:     vehiclePosition,
		StartRotation:     vehicleRotation,
		VehicleParamsPath: vehiclePath,
		CameraParamsPath:  cameraPath,
		InputParamsPath:   inputPath,
	}
	// The closure dispatches to the currently active component
	// through the scene's Session, so a Home -> Play re-entry
	// (which recreates the component but reuses this scene) keeps
	// working: the new component's input reaches the car, and the
	// escape menu still pauses it.
	scene.SubscribeFixedUpdate(func(elapsedTime time.Duration) {
		session := playScene.Session
		if session == nil {
			return
		}
		// While the escape menu is open the scene is frozen
		// and this closure does not run at all; the frame
		// hook (pollFrozenMenu) advances the provider and
		// polls the menu in that state instead.
		if c.input != nil {
			c.input.Update()
		}
		session.OnFixedUpdate(elapsedTime.Seconds())
	})

	return playScene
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

// TEMP DEBUG: writes one wheel-spin sample every 0.05 s to
// spin-log.txt: chassis forward speed and, per wheel, the spin,
// the tire surface speed (spin * radius), the wheel's forward
// speed, the slip velocity (surface - forward), the ground
// contact flag and the suspension displacement. Runs on the
// fixed-update thread.
func (c *playScreenComponent) maybeLogSpin(elapsedSeconds float64) {
	if c.spinLog == nil || c.car == nil {
		return
	}
	c.spinLogAccum += elapsedSeconds
	if c.spinLogAccum < 0.05 {
		return
	}
	c.spinLogAccum = 0.0
	c.spinLogTime += 0.05
	state := c.car.SuspensionState()
	chassisBody := c.car.Chassis().Body()
	forward := dprec.QuatVec3Rotation(chassisBody.Rotation(), dprec.NewVec3(0, 0, 1))
	speed := dprec.Vec3Dot(chassisBody.Velocity(), forward)
	radius := c.car.WheelRadius()
	gearLabel := "-"
	engineRPM := 0.0
	var dbgThr, dbgClu, dbgTrq float64
	if c.carSystem != nil {
		gearLabel = c.carSystem.GearLabel()
		engineRPM = c.carSystem.EngineRPM()
		dbgThr, dbgClu, dbgTrq = c.carSystem.DebugDrive()
	}
	fmt.Fprintf(c.spinLog, "t=%.2f speed=%.2f gear=%s rpm=%.0f thr=%.2f clu=%.2f trq=%.0f", c.spinLogTime, speed, gearLabel, engineRPM, dbgThr, dbgClu, dbgTrq)
	i := 0
	for _, axis := range c.car.Axes() {
		for _, wheel := range []*car.Wheel{axis.LeftWheel(), axis.RightWheel()} {
			spin := wheel.Velocity()
			surf := spin * radius
			vfwd := dprec.Vec3Dot(wheel.Body().Velocity(), forward)
			contact := false
			disp := 0.0
			if i < len(state.Wheels) {
				contact = state.Wheels[i].Contact
				disp = state.Wheels[i].Displacement
			}
			fmt.Fprintf(c.spinLog, " | spin=%.1f surf=%.2f vfwd=%.2f slip=%.2f contact=%d disp=%.3f",
				spin, surf, vfwd, surf-vfwd, boolToInt(contact), disp)
			i++
		}
	}
	fmt.Fprintln(c.spinLog)
}

// TEMP DEBUG: spin log next to the executable, falling back to
// the working directory. Returns the file and its path.
func openSpinLog() (*os.File, string) {
	dir := "."
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	path := filepath.Join(dir, "spin-log.txt")
	file, err := os.Create(path)
	if err != nil {
		slog.Warn("spin log unavailable", "path", path, "error", err)
		return nil, ""
	}
	return file, path
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// applyInputParams tunes the inputkit provider from input
// params: the keyboard response speeds become the bindings'
// ramp times, and the gamepad section sets its enabled flag,
// the stick deadzone and the slip-rumble strength.
func applyInputParams(provider *input.Provider, params car.InputParams) {
	if provider == nil {
		return
	}
	provider.ApplyParams(input.Speeds{
		Acceleration:    params.Keyboard.AccelerationChangeSpeed,
		Deceleration:    params.Keyboard.DecelerationChangeSpeed,
		Steering:        params.Keyboard.SteeringChangeSpeed,
		SteeringRestore: params.Keyboard.SteeringRestoreSpeed,
	}, params.Gamepad.Enabled, params.Gamepad.Deadzone, params.Gamepad.SlipRumble,
		params.Wheel.FFBStrength, params.Wheel.FFBMaxTorque)
}

// maybeLogInput writes one input sample every 0.2 s to
// input-log.txt: whether a gamepad is attached, its raw
// trigger readings and its resolved throttle/brake values,
// and the blended inputs the car is using. When the gamepad
// attach state changes a "# gamepad ..." line marks it, so
// the log always shows where the input came from.
// Runs on the fixed-update thread.
func (c *playScreenComponent) maybeLogInput(elapsedSeconds float64) {
	if c.inputLog == nil || c.carSystem == nil {
		return
	}
	c.inputLogAccum += elapsedSeconds
	if c.inputLogAccum < 0.2 {
		return
	}
	c.inputLogAccum = 0.0
	c.inputLogTime += 0.2
	idx := -1
	var lt, rt, thr, brk float64
	if c.input != nil && c.input.PadAttached() {
		idx = 0
		lt, rt = c.input.PadTriggers()
		thr = rt
		brk = lt
	}
	accel := c.carSystem.Throttle()
	decel := c.carSystem.Brake()
	if idx != c.inputLogIdx {
		c.inputLogIdx = idx
		if idx < 0 {
			fmt.Fprintln(c.inputLog, "# gamepad disconnected (no usable pad)")
		} else {
			fmt.Fprintf(c.inputLog, "# gamepad idx %d active\n", idx)
		}
	}
	speed := 0.0
	if c.car != nil {
		speed = c.car.SuspensionState().Speed
	}
	rec, kbR, padY := 0, 0, 0
	if c.input != nil {
		r, k, y := c.input.RecoverDebug()
		rec, kbR, padY = boolToInt(r), boolToInt(k), boolToInt(y)
	}
	ffbA, ffbTq, ffbSent, ffbErr := 0, 0.0, 0.0, ""
	if c.input != nil {
		a, tq, sn, e := c.input.FFBDebug()
		ffbA, ffbTq, ffbSent, ffbErr = boolToInt(a), tq, sn, e
	}
	str, yaw, slF, slR, stL, stR, fcL, fcR := 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
	ffbD := 1.0
	if c.carSystem != nil {
		str, yaw, slF, slR, stL, stR, fcL, fcR = c.carSystem.DebugSlip()
		ffbD = c.carSystem.SteeringDiveFactor()
	}
	fmt.Fprintf(c.inputLog, "t=%.1f idx=%d lt=%.3f rt=%.3f thr=%.3f brk=%.3f accel=%.3f decel=%.3f speed=%.1f rec=%d kbR=%d padY=%d ffbA=%d ffbTq=%.2f ffbD=%.2f ffbSent=%.3f ffbErr=%q str=%.2f yaw=%.2f slF=%.2f slR=%.2f stL=%.1f stR=%.1f fcL=%.0f fcR=%.0f\n",
		c.inputLogTime, idx, lt, rt, thr, brk, accel, decel, speed, rec, kbR, padY, ffbA, ffbTq, ffbD, ffbSent, ffbErr, str, yaw, slF, slR, stL, stR, fcL, fcR)
}

// Input log next to the executable, falling back to the working
// directory. Returns the file and its path.
func openInputLog() (*os.File, string) {
	dir := "."
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	path := filepath.Join(dir, "input-log.txt")
	file, err := os.Create(path)
	if err != nil {
		slog.Warn("input log unavailable", "path", path, "error", err)
		return nil, ""
	}
	return file, path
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

// applySkidMode switches the skid mark rendering between the
// flat and bump templates when the vehicle params ask for the
// other mode: the current pool is cleared and hidden, and a new
// pool is built from the other template. Marks laid so far are
// lost on a switch. Called on params reload and on scene entry.
func (c *playScreenComponent) applySkidMode(mode string) {
	ps := c.playScene
	if ps == nil || mode == ps.SkidMode {
		return
	}
	template := ps.SkidMarkFlat
	if mode == car.SkidModeBump {
		template = ps.SkidMarkBump
	}
	if template == nil {
		slog.Warn("skid mode template missing, keeping current marks", "mode", mode)
		return
	}
	if c.skidMarkSystem != nil {
		c.skidMarkSystem.Reset()
	}
	c.skidMarkSystem = car.NewSkidMarkSystem(ps.Scene, template, c.car)
	ps.SkidMarkSystem = c.skidMarkSystem
	ps.SkidMode = mode
	slog.Info("skid marks switched", "mode", mode)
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
		if c.engineSound != nil {
			c.engineSound.ApplyParams(params.Sound)
			// Re-enabling while the play view is active starts
			// the sound; disabling already stopped it inside
			// ApplyParams.
			c.engineSound.Start()
		}
		if c.slipSound != nil {
			c.slipSound.ApplyParams(params.Sound)
			c.slipSound.Start()
		}
		c.applySkidMode(params.Skid.Mode)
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
		applyInputParams(c.input, params)
		slog.Info("input params reloaded", "path", path,
			"accelerationChangeSpeed", params.Keyboard.AccelerationChangeSpeed,
			"recoverEnabled", params.Keyboard.RecoverEnabled,
			"steeringSpeedLimitEnabled", params.Keyboard.SteeringSpeedLimitEnabled,
			"gamepadEnabled", params.Gamepad.Enabled,
			"gamepadDeadzone", params.Gamepad.Deadzone)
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
