package data

// Stage identifies one selectable course. The play data
// loader reads the stage's packed model asset; everything
// else about a run (spawn, physics, vehicle) is shared
// between stages.
type Stage struct {
	// ID is the stable identifier of the stage.
	ID string
	// Name is the display name for menus.
	Name string
	// Asset is the packed model resource to load.
	Asset string
}

// The selectable stages, in menu order.
var (
	StageTouge = Stage{ID: "touge", Name: "Touge", Asset: "course-touge.dat"}
	StageSSS   = Stage{ID: "sss", Name: "SSS Gravel", Asset: "course-sss.dat"}
)

// Stages lists every selectable stage in menu order.
var Stages = []Stage{StageTouge, StageSSS}

// DefaultStage is the stage selected until the player
// chooses another one.
var DefaultStage = StageSSS
