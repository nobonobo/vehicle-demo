package ui

import (
	"github.com/mokiat/lacking/app"

	"example.com/nobo/vehicle-demo/internal/ui/global"
)

// NewFrameHookController returns an application controller
// layer that runs the registered frame hook (see the
// global package) once per rendered frame. Placed between
// the game and UI layers, it runs after the game layer has
// updated and rendered and before the UI layer renders, so
// a state change made by the hook is drawn in the same
// frame. With no hook registered it costs a nil check per
// frame; it never consumes an event.
func NewFrameHookController() app.Controller {
	return frameHookController{}
}

type frameHookController struct {
	app.NopController
}

func (frameHookController) OnRender(window app.Window) {
	if fn := global.FrameHook(); fn != nil {
		fn()
	}
}
