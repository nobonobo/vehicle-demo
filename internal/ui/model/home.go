package model

import (
	"github.com/mokiat/lacking/game"

	"example.com/nobo/vehicle-demo/internal/game/data"
)

func NewHomeModel() *HomeModel {
	return &HomeModel{}
}

type HomeModel struct {
	sceneData *data.HomeData
	scene     *HomeScene

	// stage is the course chosen on the home screen. It
	// lives on the model (not the screen component, which
	// is recreated per entry) so the choice survives
	// leaving and re-entering the home view.
	stage    data.Stage
	stageSet bool
}

// Stage returns the stage chosen on the home screen, or
// the default stage until one is chosen.
func (m *HomeModel) Stage() data.Stage {
	if !m.stageSet {
		return data.DefaultStage
	}
	return m.stage
}

// SetStage records the stage chosen on the home screen.
func (m *HomeModel) SetStage(stage data.Stage) {
	m.stage = stage
	m.stageSet = true
}

func (m *HomeModel) Data() *data.HomeData {
	return m.sceneData
}

func (m *HomeModel) SetData(data *data.HomeData) {
	m.sceneData = data
}

func (m *HomeModel) Scene() *HomeScene {
	return m.scene
}

func (m *HomeModel) SetScene(scene *HomeScene) {
	m.scene = scene
}

type HomeScene struct {
	Scene *game.Scene

	// Session is the currently active home screen component
	// (nil while the home view is not shown). The scene's
	// fixed-update closure dispatches to it, like the play
	// scene's Session.
	Session HomeSession
}

// HomeSession is the per-entry controller for the home
// scene: the home screen component sets it on entry and
// clears it on exit.
type HomeSession interface {
	// OnFixedUpdate polls the gamepad's menu input (the
	// input provider has already been advanced for the step
	// by the scene's fixed-update closure).
	OnFixedUpdate(elapsedSeconds float64)
}
