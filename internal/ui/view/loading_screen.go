package view

import (
	"github.com/mokiat/gog/opt"
	"github.com/mokiat/lacking/ui"
	co "github.com/mokiat/lacking/ui/component"
	"github.com/mokiat/lacking/ui/layout"
	"github.com/mokiat/lacking/ui/std"

	"example.com/nobo/vehicle-demo/internal/ui/model"
	"example.com/nobo/vehicle-demo/internal/ui/widget"
)

var LoadingScreen = co.Define[*loadingScreenComponent]()

type LoadingScreenData struct {
	AppModel     *model.ApplicationModel
	LoadingModel *model.LoadingModel
}

type loadingScreenComponent struct {
	co.BaseComponent
}

func (c *loadingScreenComponent) OnCreate() {
	componentData := co.GetData[LoadingScreenData](c.Properties())
	appModel := componentData.AppModel
	loadingModel := componentData.LoadingModel

	state := loadingModel.State()
	state.Promise.OnSuccess(func() {
		appModel.SetActiveView(state.SuccessViewName)
	})
	state.Promise.OnError(func() {
		appModel.SetActiveView(state.ErrorViewName)
	})
}

func (c *loadingScreenComponent) Render() co.Instance {
	return co.New(std.Container, func() {
		co.WithData(std.ContainerData{
			BackgroundColor: opt.V(ui.Black()),
			Layout:          layout.Anchor(),
		})

		co.WithChild("loading", co.New(widget.Loading, func() {
			co.WithLayoutData(layout.Data{
				HorizontalCenter: opt.V(0),
				VerticalCenter:   opt.V(0),
			})
		}))
	})
}
