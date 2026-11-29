package model

import (
	"github.com/mokiat/gomath/dprec"
	"github.com/mokiat/lacking/game"

	"example.com/nobo/vehicle-demo/internal/game/car"
	"example.com/nobo/vehicle-demo/internal/game/data"
)

func NewPlayModel() *PlayModel {
	return &PlayModel{}
}

type PlayModel struct {
	sceneData *data.PlayData
	scene     *PlayScene
}

func (m *PlayModel) Data() *data.PlayData {
	return m.sceneData
}

func (m *PlayModel) SetData(data *data.PlayData) {
	m.sceneData = data
}

func (m *PlayModel) Scene() *PlayScene {
	return m.scene
}

func (m *PlayModel) SetScene(scene *PlayScene) {
	m.scene = scene
}

// PlaySession is the per-entry controller for a cached play scene.
// The play screen component sets it on entry and clears it on
// exit; the scene's fixed-update closure calls it. The scene
// itself is cached across Home -> Play re-entries, but the
// component is recreated on every entry, so without this the new
// component's input would never reach the car (the old closure
// would keep driving from the deleted component's stale state,
// and the escape menu could no longer pause the car). While the
// escape menu is open the component's OnFixedUpdate returns
// early, which is what pauses the car.
type PlaySession interface {
	// OnFixedUpdate advances the car, the camera, the params
	// reload and the suspension log for one fixed step.
	OnFixedUpdate(elapsedSeconds float64)
}

type PlayScene struct {
	Scene *game.Scene

	// Stage is the stage this scene was built for. The scene
	// is cached across Home -> Play re-entries; when the
	// player picks a different stage, the play screen drops
	// the cache and builds a fresh scene instead.
	Stage data.Stage

	// Session objects, created with the scene and shared by every
	// entry into the play view.
	CarSystem        *car.CarSystem
	EngineSound      *car.EngineSound
	SlipSound        *car.SlipSound
	Car              *car.Car
	CameraController *car.CameraController
	SkidMarkSystem   *car.SkidMarkSystem
	SmokeSystem      *car.SmokeSystem

	// Skid mark templates for both rendering modes and the mode
	// the current SkidMarkSystem was built with, so a params
	// change can rebuild the pool from the other template.
	SkidMarkFlat  *game.ModelTemplate
	SkidMarkBump  *game.ModelTemplate
	SkidMode      string
	StartPosition dprec.Vec3
	StartRotation dprec.Quat

	// Paths of the hot-reloaded params files, for re-initialising
	// the per-entry file states without a spurious reload.
	VehicleParamsPath string
	CameraParamsPath  string
	InputParamsPath   string

	// Session is the currently active play screen component
	// (nil while the play view is not shown).
	Session PlaySession
}
