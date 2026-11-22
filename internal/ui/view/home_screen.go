package view

import (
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

	"example.com/nobo/vehicle-demo/internal/game/car"
	"example.com/nobo/vehicle-demo/internal/game/data"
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

	// Menu navigation (keyboard arrows / gamepad D-pad and
	// sticks move the selection, Enter / the gamepad action
	// binding confirms it). The action binding is resolved from
	// input.json, like on the play screen.
	nav          menuNavigator
	actionIndex  int
	actionButton ui.GamepadButton
}

var _ ui.ElementKeyboardHandler = (*homeScreenComponent)(nil)
var _ ui.ElementGamepadHandler = (*homeScreenComponent)(nil)

func (c *homeScreenComponent) OnCreate() {
	globalState := co.TypedValue[global.State](c.Scope())
	c.engine = globalState.Engine
	c.resourceSet = globalState.ResourceSet

	componentData := co.GetData[HomeScreenData](c.Properties())
	c.appModel = componentData.AppModel
	c.errorModel = componentData.ErrorModel
	c.loadingModel = componentData.LoadingModel
	c.homeModel = componentData.HomeModel
	c.playModel = componentData.PlayModel

	c.nav = newMenuNavigator(3)
	inputParams, _ := car.LoadInputParamsOrDefault()
	c.actionIndex, c.actionButton = car.GamepadActionButton(inputParams.Gamepad.Layout)

	homeScene := c.homeModel.Scene()
	if homeScene == nil {
		homeScene = c.createScene()
		c.homeModel.SetScene(homeScene)
	}
	c.engine.SetActiveScene(homeScene.Scene)
	c.engine.ResetDeltaTime()
}

func (c *homeScreenComponent) OnDelete() {
	c.engine.SetActiveScene(nil)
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

				co.WithChild("licenses-button", co.New(widget.Button, func() {
					co.WithData(widget.ButtonData{
						Text:     "Licenses",
						Selected: c.nav.Selected() == 1,
					})
					co.WithCallbackData(widget.ButtonCallbackData{
						OnClick: c.onLicensesClicked,
					})
				}))

				co.WithChild("exit-button", co.New(widget.Button, func() {
					co.WithData(widget.ButtonData{
						Text:     "Exit",
						Selected: c.nav.Selected() == 2,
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

	return &model.HomeScene{
		Scene: scene,
	}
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
		c.onLicensesClicked()
	case 2:
		c.onExitClicked()
	}
}

func (c *homeScreenComponent) OnKeyboardEvent(element *ui.Element, event ui.KeyboardEvent) bool {
	delta, action, handled := c.nav.HandleKey(event)
	if !handled {
		return false
	}
	if action {
		c.activateMenuItem()
	} else if c.nav.ApplyMove(delta) {
		c.Invalidate()
	}
	return true
}

func (c *homeScreenComponent) OnGamepadEvent(element *ui.Element, event ui.GamepadEvent) bool {
	if delta, handled := c.nav.HandleStick(event); handled {
		if c.nav.ApplyMove(delta) {
			c.Invalidate()
		}
		return true
	}
	if event.Action == ui.GamepadActionButtonDown &&
		c.actionButton != ui.GamepadButtonNone && event.Button == c.actionButton &&
		(c.actionIndex < 0 || c.actionIndex == event.Index) {
		c.activateMenuItem()
		return true
	}
	if delta, handled := c.nav.HandleButton(event); handled {
		if c.nav.ApplyMove(delta) {
			c.Invalidate()
		}
		return true
	}
	return false
}

func (c *homeScreenComponent) onPlayClicked() {
	promise := model.NewLoadingPromise(
		co.Window(c.Scope()),
		data.LoadPlayData(c.engine, c.resourceSet),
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
