package global

import (
	"github.com/mokiat/lacking/game"

	"example.com/nobo/vehicle-demo/internal/game/input"
)

type State struct {
	Engine      *game.Engine
	ResourceSet *game.ResourceSet

	// Input is the game's inputkit provider, shared by every
	// screen: the keyboard, the gamepad and the steering
	// wheel all arrive through it.
	Input *input.Provider
}
