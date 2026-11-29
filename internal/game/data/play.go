package data

import (
	"github.com/mokiat/lacking/game"
	"github.com/mokiat/lacking/util/async"
)

func LoadPlayData(engine *game.Engine, resourceSet *game.ResourceSet, stage Stage) async.Promise[*PlayData] {
	data := PlayData{Stage: stage}
	return async.InjectionPromise(async.JoinOperations(
		resourceSet.FetchResource("play-screen.dat", &data.Scene),
		resourceSet.FetchResource("board.dat", &data.Board),
		resourceSet.FetchResource(stage.Asset, &data.Course),
		resourceSet.FetchResource("vehicle.dat", &data.Vehicle),
		resourceSet.FetchResource("skidmark.dat", &data.SkidMark),
		resourceSet.FetchResource("skidmark-bump.dat", &data.SkidMarkBump),
		resourceSet.FetchResource("smoke.dat", &data.Smoke),
	), &data)
}

type PlayData struct {
	// Stage is the stage this data was loaded for. The play
	// scene is cached across entries, so the play screen
	// compares it with the cached scene's stage to notice a
	// stage switch.
	Stage        Stage
	Scene        *game.ModelTemplate
	Board        *game.ModelTemplate
	Course       *game.ModelTemplate
	Vehicle      *game.ModelTemplate
	SkidMark     *game.ModelTemplate
	SkidMarkBump *game.ModelTemplate
	Smoke        *game.ModelTemplate
}
