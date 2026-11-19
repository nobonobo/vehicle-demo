package main

import (
	"github.com/mokiat/lacking/game/asset/dsl"
)

// Vehicle model taken from github.com/mokiat/rally-mka (Apache-2.0),
// resources/models/vehicle.glb (stored in that repo with Git LFS).
var _ = dsl.Save("vehicle.dat",
	dsl.OpenGLTFModel("resources/raw/models/vehicle.glb"),
)
