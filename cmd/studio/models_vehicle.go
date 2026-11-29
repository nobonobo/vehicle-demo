package main

import (
	"github.com/mokiat/lacking/game/asset/dsl"
)

// Original vehicle model taken from github.com/mokiat/rally-mka
// (Apache-2.0), resources/models/vehicle.glb (stored in that repo
// with Git LFS). The generated variants below share the same node
// skeleton (Chassis / wheels / hubs / lights), dimensions and
// wheel positions, so they are drop-in replacements; switch by
// pointing OpenGLTFModel at another file and re-running pack:
//   - vehicle.glb          rally-mka (original)
//   - vehicle-buggy.glb    low-poly open buggy (gen_buggy.py)
//   - vehicle-impreza.glb  low-poly Impreza-style sedan (gen_impreza.py)
var _ = dsl.Save("vehicle.dat",
	dsl.OpenGLTFModel("resources/raw/models/vehicle-impreza.glb"),
)
