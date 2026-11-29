package view

import (
	"time"

	"github.com/mokiat/gog/opt"
	"github.com/mokiat/gomath/sprec"
	"github.com/mokiat/lacking/game"
	"github.com/mokiat/lacking/game/animation"
	"github.com/mokiat/lacking/game/graphics"
	"github.com/mokiat/lacking/game/hierarchy"
	"github.com/mokiat/lacking/ui"
	co "github.com/mokiat/lacking/ui/component"
	"github.com/mokiat/lacking/ui/layout"
	"github.com/mokiat/lacking/ui/std"

	"example.com/nobo/vehicle-demo/internal/game/data"
	"example.com/nobo/vehicle-demo/internal/game/input"
	"example.com/nobo/vehicle-demo/internal/ui/global"
	"example.com/nobo/vehicle-demo/internal/ui/model"
	"example.com/nobo/vehicle-demo/internal/ui/widget"
)

var HomeScreen = co.Define[*homeScreenComponent]()

type HomeScreenData struct {
	AppModel     *model.ApplicationModel
	ErrorModel   *model.ErrorModel
	LoadingModel *model.LoadingModel
	HomeModel    *model.HomeModel
	PlayModel    *model.PlayModel
}

type homeScreenComponent struct {
	co.BaseComponent

	engine      *game.Engine
	resourceSet *game.ResourceSet

	appModel     *model.ApplicationModel
	errorModel   *model.ErrorModel
	loadingModel *model.LoadingModel
	homeModel    *model.HomeModel
	playModel    *model.PlayModel

	// Menu navigation: the application operations (up /
	// down / confirm) are polled from the inputkit
	// provider in OnFixedUpdate, whatever device they are
	// bound to in uimapping.json.
	nav menuNavigator

	// stageIndex is the menu's currently selected stage
	// (an index into data.Stages), mirrored to the home
	// model so the choice survives re-entry.
	stageIndex int

	// input is the game's inputkit provider (global state).
	input *input.Provider
}

var _ model.HomeSession = (*homeScreenComponent)(nil)

func (c *homeScreenComponent) OnCreate() {
	globalState := co.TypedValue[global.State](c.Scope())
	c.engine = globalState.Engine
	c.resourceSet = globalState.ResourceSet
	c.input = globalState.Input

	componentData := co.GetData[HomeScreenData](c.Properties())
	c.appModel = componentData.AppModel
	c.errorModel = componentData.ErrorModel
	c.loadingModel = componentData.LoadingModel
	c.homeModel = componentData.HomeModel
	c.playModel = componentData.PlayModel

	c.nav = newMenuNavigator(4)
	c.stageIndex = stageIndexOf(c.homeModel.Stage())

	homeScene := c.homeModel.Scene()
	if homeScene == nil {
		homeScene = c.createScene()
		c.homeModel.SetScene(homeScene)
	}
	homeScene.Session = c
	c.engine.SetActiveScene(homeScene.Scene)
	c.engine.ResetDeltaTime()
}

func (c *homeScreenComponent) OnDelete() {
	if homeScene := c.homeModel.Scene(); homeScene != nil {
		homeScene.Session = nil
	}
	c.engine.SetActiveScene(nil)
}

// OnFixedUpdate polls the application operations for menu
// operation: confirm activates the selected item and up /
// down move the selection. While the stage item is
// selected, left / right cycle the stage instead. The
// scene's fixed-update closure has already advanced the
// input provider for this step.
func (c *homeScreenComponent) OnFixedUpdate(elapsedSeconds float64) {
	if c.input == nil {
		return
	}
	if c.input.ActionPressed() {
		c.activateMenuItem()
		return
	}
	delta := 0
	if c.input.NavUpPressed() {
		delta = -1
	}
	if c.input.NavDownPressed() {
		delta = 1
	}
	if delta != 0 && c.nav.ApplyMove(delta) {
		c.Invalidate()
		return
	}
	if c.nav.Selected() == 1 {
		if c.input.LeftPressed() {
			c.cycleStage(-1)
		} else if c.input.RightPressed() {
			c.cycleStage(1)
		}
	}
}

// stageIndexOf returns the index of the stage in
// data.Stages (0 when it is not listed).
func stageIndexOf(stage data.Stage) int {
	for i, candidate := range data.Stages {
		if candidate.ID == stage.ID {
			return i
		}
	}
	return 0
}

// cycleStage moves the stage selection by delta (wrapping
// around) and records it on the home model.
func (c *homeScreenComponent) cycleStage(delta int) {
	count := len(data.Stages)
	c.stageIndex = ((c.stageIndex+delta)%count + count) % count
	c.homeModel.SetStage(data.Stages[c.stageIndex])
	c.Invalidate()
}

func (c *homeScreenComponent) Render() co.Instance {
	return co.New(std.Element, func() {
		co.WithData(std.ElementData{
			Essence:       c,
			CanAutoFocus:  opt.V(true),
			CreateFocused: true,
			Layout:        layout.Anchor(),
		})

		co.WithChild("pane", co.New(std.Container, func() {
			co.WithLayoutData(layout.Data{
				Top:    opt.V(0),
				Bottom: opt.V(0),
				Left:   opt.V(0),
				Width:  opt.V(320),
			})
			co.WithData(std.ContainerData{
				BackgroundColor: opt.V(ui.RGBA(0, 0, 0, 192)),
				Layout:          layout.Anchor(),
			})

			co.WithChild("holder", co.New(std.Element, func() {
				co.WithLayoutData(layout.Data{
					Left:           opt.V(75),
					VerticalCenter: opt.V(0),
				})
				co.WithData(std.ElementData{
					Layout: layout.Vertical(layout.VerticalSettings{
						ContentAlignment: layout.HorizontalAlignmentLeft,
						ContentSpacing:   15,
					}),
				})

				co.WithChild("play-button", co.New(widget.Button, func() {
					co.WithData(widget.ButtonData{
						Text:     "Play",
						Selected: c.nav.Selected() == 0,
					})
					co.WithCallbackData(widget.ButtonCallbackData{
						OnClick: c.onPlayClicked,
					})
				}))

				co.WithChild("stage-button", co.New(widget.Button, func() {
					co.WithData(widget.ButtonData{
						Text:     "Stage: < " + data.Stages[c.stageIndex].Name + " >",
						Selected: c.nav.Selected() == 1,
					})
					co.WithCallbackData(widget.ButtonCallbackData{
						OnClick: c.onStageClicked,
					})
				}))

				co.WithChild("licenses-button", co.New(widget.Button, func() {
					co.WithData(widget.ButtonData{
						Text:     "Licenses",
						Selected: c.nav.Selected() == 2,
					})
					co.WithCallbackData(widget.ButtonCallbackData{
						OnClick: c.onLicensesClicked,
					})
				}))

				co.WithChild("exit-button", co.New(widget.Button, func() {
					co.WithData(widget.ButtonData{
						Text:     "Exit",
						Selected: c.nav.Selected() == 3,
					})
					co.WithCallbackData(widget.ButtonCallbackData{
						OnClick: c.onExitClicked,
					})
				}))
			}))
		}))
	})
}

func (c *homeScreenComponent) createScene() *model.HomeScene {
	sceneData := c.homeModel.Data()

	scene := c.engine.CreateScene(game.SceneInfo{
		IncludePhysics: opt.V(false),
		IncludeECS:     opt.V(false),
	})

	sceneModel := scene.InstantiateModel(game.ModelInfo{
		Template:  sceneData.Scene,
		Name:      opt.V("Scene"),
		IsDynamic: false,
	})

	camera := c.createCamera(scene.Graphics())
	scene.Graphics().SetActiveCamera(camera)

	if cameraNode := sceneModel.FindNode("Camera"); cameraNode != hierarchy.NilNodeID {
		scene.CameraBindingSet().Bind(cameraNode, camera)
	}

	const animationName = "CameraRotation"
	if recording := sceneModel.FindRecording(animationName); recording != nil {
		playback := animation.NewClipNode(sceneModel.Skeleton(), recording, true)
		sceneModel.BindAnimation(playback)
		scene.PlayAnimation(playback)
	}

	homeScene := &model.HomeScene{
		Scene: scene,
	}
	// The fixed-update closure dispatches to the currently
	// active component through the scene's Session, so a
	// re-entry (which recreates the component but reuses this
	// scene) keeps working. It advances the input provider
	// once per step before dispatching.
	scene.SubscribeFixedUpdate(func(elapsedTime time.Duration) {
		session := homeScene.Session
		if session == nil {
			return
		}
		if c.input != nil {
			c.input.Update()
		}
		session.OnFixedUpdate(elapsedTime.Seconds())
	})
	return homeScene
}

func (c *homeScreenComponent) createCamera(scene *graphics.Scene) *graphics.Camera {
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

// activateMenuItem runs the menu item that is currently selected
// through menu navigation, exactly like clicking it.
func (c *homeScreenComponent) activateMenuItem() {
	switch c.nav.Selected() {
	case 0:
		c.onPlayClicked()
	case 1:
		// Confirming the stage item cycles it forward,
		// like clicking it; left / right cycle it in
		// place (see OnFixedUpdate).
		c.cycleStage(1)
	case 2:
		c.onLicensesClicked()
	case 3:
		c.onExitClicked()
	}
}

// onStageClicked cycles the stage forward, the mouse
// equivalent of pressing right on the stage item.
func (c *homeScreenComponent) onStageClicked() {
	c.cycleStage(1)
}

func (c *homeScreenComponent) onPlayClicked() {
	promise := model.NewLoadingPromise(
		co.Window(c.Scope()),
		data.LoadPlayData(c.engine, c.resourceSet, c.homeModel.Stage()),
		c.playModel.SetData,
		c.errorModel.SetError,
	)
	c.loadingModel.SetState(model.LoadingState{
		Promise:         promise,
		SuccessViewName: model.ViewNamePlay,
		ErrorViewName:   model.ViewNameError,
	})
	c.appModel.SetActiveView(model.ViewNameLoading)
}

func (c *homeScreenComponent) onLicensesClicked() {
	c.appModel.SetActiveView(model.ViewNameLicenses)
}

func (c *homeScreenComponent) onExitClicked() {
	co.Window(c.Scope()).Close()
}
