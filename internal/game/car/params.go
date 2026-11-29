// Vehicle parameters, loaded from params/ next to the executable
// (falling back to the working directory). The tuning is split over
// three files, each hot-reloaded while the game is running (see the
// play screen's reload check):
//
//   - vehicle.json: the car itself (chassis, wheels, hubs, axes,
//     engine, gearbox)
//   - camera.json: the chase camera
//   - input.json: the input devices; the keyboard response speeds
//     and the steering assists (recover, speed-sensitive steering
//     cap) live under the "keyboard" key
//
// Hot-reloadable (applied live): masses, inertias, suspension
// frequency/damping/relaxed length, spring length, suspension length,
// per-axis steering/braking, anti-roll bar stiffness, ABS strength,
// the engine and gearbox, input response speeds and the
// recover/speed-limit toggles, and the camera. Everything else (node names, axis position
// and width, collision shapes, center of mass) is baked in when the
// car is built and needs a restart; NeedsRestart reports exactly
// those.
package car

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/mokiat/gomath/dprec"
)

const (
	vehicleParamsFile = "vehicle.json"
	cameraParamsFile  = "camera.json"
	inputParamsFile   = "input.json"
)

// VehicleParams is the whole content of params/vehicle.json.
//
// ABSStrength is the anti-lock braking strength, 0 to 1. 0 disables
// ABS entirely (the original behaviour: hard braking can lock the
// wheels). 1.0 intervenes as soon as a wheel's slip ratio passes
// 10%; lower strengths allow more slip before intervening. It
// applies live, no restart needed.
type VehicleParams struct {
	Chassis     ChassisParams `json:"chassis"`
	Wheels      WheelParams   `json:"wheels"`
	Hubs        HubParams     `json:"hubs"`
	Axes        []AxisParams  `json:"axes"`
	Engine      EngineParams  `json:"engine"`
	Gearbox     GearboxParams `json:"gearbox"`
	ABSStrength float64       `json:"absStrength"`
	Sound       SoundParams   `json:"sound"`
	Skid        SkidParams    `json:"skid"`
}

// SoundParams controls the procedural sounds. Enabled turns the
// engine sound on or off entirely and Volume is its master
// level; SlipEnabled and SlipVolume do the same for the tire
// slip sound. Levels are 0 to 1. All apply live, no restart
// needed.
type SoundParams struct {
	Enabled     bool    `json:"enabled"`
	Volume      float64 `json:"volume"`
	SlipEnabled bool    `json:"slipEnabled"`
	SlipVolume  float64 `json:"slipVolume"`
}

// Skid mark rendering modes (SkidParams.Mode).
const (
	SkidModeFlat = "flat" // plain dark quads, as originally built
	SkidModeBump = "bump" // normal-mapped quads that shade like grooves
)

// SkidParams selects how tire skid marks are rendered. Mode is
// "flat" (plain dark quads) or "bump" (the same quads with a
// groove normal map, so the marks shade as if the tire dug in).
// Changing it applies live: the mark pool is rebuilt from the
// other template and marks laid so far are cleared.
type SkidParams struct {
	Mode string `json:"mode"`
}

// ChassisParams describes the car body. CollisionBoxCenter and
// CollisionBoxHalfExtents are in chassis-local space (creation-time).
// CenterOfMass is the center of mass in chassis-local space,
// relative to the chassis node origin; (0, 0, 0) is the original
// behaviour. The body origin IS the center of mass, so moving it
// moves the body (and its visual) relative to the wheels: a negative
// Y lowers the car. Creation-time: changing it needs a restart.
// DriverOrigin is the driver's eye position in chassis-local space
// (the driver camera view sits here); it applies live, no restart
// needed.
type ChassisParams struct {
	NodeName                string     `json:"nodeName"`
	HeadLightNodes          []string   `json:"headLightNodes"`
	TailLightNodes          []string   `json:"tailLightNodes"`
	BeamLightNodes          []string   `json:"beamLightNodes"`
	StopLightNodes          []string   `json:"stopLightNodes"`
	Mass                    float64    `json:"mass"`
	Inertia                 float64    `json:"inertia"`
	CenterOfMass            [3]float64 `json:"centerOfMass"`
	DriverOrigin            [3]float64 `json:"driverOrigin"`
	CollisionBoxCenter      [3]float64 `json:"collisionBoxCenter"`
	CollisionBoxHalfExtents [3]float64 `json:"collisionBoxHalfExtents"`
	Friction                float64    `json:"friction"`
	Restitution             float64    `json:"restitution"`
}

// WheelParams describes one wheel (all four share it).
type WheelParams struct {
	Mass        float64 `json:"mass"`
	Inertia     float64 `json:"inertia"`
	Radius      float64 `json:"radius"`
	Friction    float64 `json:"friction"`
	Restitution float64 `json:"restitution"`
	// RoadLoadStiffness is the longitudinal tire stiffness of
	// the road-load reaction, in N per (m/s) of slip speed at
	// full (static) load: the road's force on the tire, whose
	// reaction torque pulls the wheel's spin toward rolling
	// speed and which itself pushes the car. 0 disables the
	// reaction.
	RoadLoadStiffness float64 `json:"roadLoadStiffness"`
}

// HubParams describes one hub (all four share it).
type HubParams struct {
	Mass    float64 `json:"mass"`
	Inertia float64 `json:"inertia"`
}

// AxisParams describes one axle (front or rear). Position is the axle
// centre in chassis-local space; the wheels sit at +/- Width/2 on X.
// MaxSteeringAngle is in degrees. AntiRollBarStiffness is the
// anti-roll bar rate in N/m: the bar pushes the more-compressed
// wheel down and pulls the less-compressed wheel up, in proportion
// to the left/right suspension deflection difference. 0 disables
// the bar (the original behaviour). CorneringStiffness is the
// tire's lateral stiffness in N per radian of slip angle: the wheel
// generates a lateral force proportional to its slip angle, up to
// the friction limit, so a slide is caught and the car returns to
// grip. 0 disables the tire model (the original behaviour).
// MaxAcceleration and ReverseRatio are leftovers of the original
// direct drive: the drive torque now comes from the engine and
// gearbox (see EngineParams and GearboxParams), so they no longer
// affect driving. They stay in the file format so older params
// files keep loading.
type AxisParams struct {
	Position              [3]float64 `json:"position"`
	Width                 float64    `json:"width"`
	SuspensionLength      float64    `json:"suspensionLength"`
	SpringLength          float64    `json:"springLength"`
	SpringFrequency       float64    `json:"springFrequency"`
	SpringDamping         float64    `json:"springDamping"`
	CoiloverRelaxedLength float64    `json:"coiloverRelaxedLength"`
	AntiRollBarStiffness  float64    `json:"antiRollBarStiffness"`
	CorneringStiffness    float64    `json:"corneringStiffness"`
	// CasterAngle is the steering axis's caster angle in
	// degrees. It sets the mechanical trail behind the
	// steering axis, which turns the front tires' lateral
	// force into the self-aligning torque the steering
	// wheel's force feedback reproduces. Only the steered
	// axle's value is used.
	CasterAngle float64 `json:"casterAngle"`
	// DiveTorqueGain scales the steered axle's
	// self-aligning torque with its suspension load: the
	// torque is multiplied by 1 + gain x (loadFactor - 1),
	// where the load factor is 1.0 at rest, up to 1.5 at
	// full compression and 0 at full droop. Braking dive
	// and cornering load make the steering heavier, and
	// the wheel goes light as the front unloads. Zero
	// disables the effect. Only the steered axle's value
	// is used.
	DiveTorqueGain   float64 `json:"diveTorqueGain"`
	MaxSteeringAngle float64 `json:"maxSteeringAngle"`
	MaxAcceleration  float64 `json:"maxAcceleration"`
	MaxBraking       float64 `json:"maxBraking"`
	ReverseRatio     float64 `json:"reverseRatio"`
	LeftWheelNode    string  `json:"leftWheelNode"`
	RightWheelNode   string  `json:"rightWheelNode"`
	LeftHubNode      string  `json:"leftHubNode"`
	RightHubNode     string  `json:"rightHubNode"`
}

// EngineParams describes the engine (see Drivetrain). TorqueCurve
// is the full-throttle torque curve as [rpm, Nm] points in
// ascending rpm order; the torque between points is linearly
// interpolated and clamped to the end points outside the range.
// EngineBraking is the braking torque in Nm at MaxRPM with the
// throttle closed; it scales down linearly towards IdleRPM.
// Inertia is the engine's rotational inertia in kg·m²: it sets
// how fast the revs rise and fall while the engine is
// disconnected (neutral, shifting), and it reflects through the
// gear ratio into the inertia the drive torque works against at
// the wheels. All values apply live, no restart needed.
type EngineParams struct {
	IdleRPM       float64      `json:"idleRPM"`
	MaxRPM        float64      `json:"maxRPM"`
	TorqueCurve   [][2]float64 `json:"torqueCurve"`
	EngineBraking float64      `json:"engineBraking"`
	Inertia       float64      `json:"inertia"`
}

// GearboxParams describes the gearbox (see Drivetrain). GearRatios
// lists the forward gear ratios, first gear first; every gear's
// torque is additionally multiplied by FinalDriveRatio.
// ReverseRatio is the reverse gear's ratio (before the final
// drive). ShiftTime is how long a gear change cuts the drive
// torque, in seconds. All values apply live, no restart needed.
type GearboxParams struct {
	GearRatios      []float64 `json:"gearRatios"`
	FinalDriveRatio float64   `json:"finalDriveRatio"`
	ReverseRatio    float64   `json:"reverseRatio"`
	ShiftTime       float64   `json:"shiftTime"`
}

// InputParams is the whole content of params/input.json. Everything
// keyboard-related lives under the "keyboard" key, everything
// gamepad-related under the "gamepad" key, so other input devices
// can get their own section later.
type InputParams struct {
	Keyboard KeyboardParams   `json:"keyboard"`
	Gamepad  GamepadParams    `json:"gamepad"`
	Wheel    WheelInputParams `json:"wheel"`
}

// KeyboardParams are the keyboard response speeds (per second) and
// the steering assists. RecoverEnabled turns on the automatic
// counter-steer (recover): when the car slides sideways, the
// steering is trimmed back towards the direction of travel.
// SteeringSpeedLimitEnabled turns the speed-sensitive steering cap
// back on: the steering input is limited to 1.0 / (1.0 + 0.05*speed),
// so full lock shrinks as speed rises. Both apply live, no restart
// needed.
type KeyboardParams struct {
	AccelerationChangeSpeed   float64 `json:"accelerationChangeSpeed"`
	DecelerationChangeSpeed   float64 `json:"decelerationChangeSpeed"`
	SteeringChangeSpeed       float64 `json:"steeringChangeSpeed"`
	SteeringRestoreSpeed      float64 `json:"steeringRestoreSpeed"`
	RecoverEnabled            bool    `json:"recoverEnabled"`
	SteeringSpeedLimitEnabled bool    `json:"steeringSpeedLimitEnabled"`
}

// GamepadParams is the gamepad setup. Enabled turns gamepad input
// on (a connected standard-layout gamepad then drives alongside
// the keyboard); Deadzone is the left-stick deadzone, the stick
// deflection around centre that is ignored (0..0.5). The bindings
// themselves are fixed in the input layer (internal/game/input),
// which is built on inputkit: left stick steers, the triggers are
// the pedals, LB / RB shift, Y recovers, the right stick press
// cycles the camera, Start opens the menu and B confirms it.
type GamepadParams struct {
	Enabled  bool    `json:"enabled"`
	Deadzone float64 `json:"deadzone"`
	// SlipRumble is the strength (0..1) of the gamepad
	// rumble driven by the tire-slip level while the pad
	// is the active device; 0 turns the effect off.
	SlipRumble float64 `json:"slipRumble"`
}

// CameraViewKind selects how a camera view is positioned.
type CameraViewKind string

const (
	// CameraViewKindDriver puts the camera at the driver's eye
	// (vehicle.json chassis.driverOrigin) and looks forward along
	// the car.
	CameraViewKindDriver CameraViewKind = "driver"
	// CameraViewKindHood puts the camera on the bonnet at the
	// configured chassis-local position and looks forward along
	// the car.
	CameraViewKindHood CameraViewKind = "hood"
	// CameraViewKindChase is the rear follow camera: it trails the
	// car from a fixed world direction at cameraDistance, looking
	// at a point anchorDistance ahead of the car.
	CameraViewKindChase CameraViewKind = "chase"
)

// CameraViewParams is one entry of CameraParams.Views. Only the
// fields its kind uses matter: driver uses FoV (its position comes
// from vehicle.json), hood uses FoV and Position, chase uses FoV,
// AnchorDistance, CameraDistance and Pitch.
type CameraViewParams struct {
	Name           string         `json:"name"`
	Kind           CameraViewKind `json:"kind"`
	FoV            float64        `json:"fov"`
	Position       [3]float64     `json:"position"`
	AnchorDistance float64        `json:"anchorDistance"`
	CameraDistance float64        `json:"cameraDistance"`
	Pitch          float64        `json:"pitch"`
}

// CameraParams is the whole content of params/camera.json. Views are
// cycled with the C key in the order listed here; ActiveView names
// the view used at startup.
type CameraParams struct {
	ActiveView string             `json:"activeView"`
	Views      []CameraViewParams `json:"views"`
}

// DefaultVehicleParams returns the rally-mka values the car was
// originally built with.
func DefaultVehicleParams() VehicleParams {
	return VehicleParams{
		Chassis: ChassisParams{
			NodeName:       "Chassis",
			HeadLightNodes: []string{"FLLight", "FRLight"},
			TailLightNodes: []string{"BLLight", "BRLight"},
			BeamLightNodes: []string{"FLBeamLight", "FRBeamLight"},
			StopLightNodes: []string{"BLStopLight", "BRStopLight"},
			Mass:           260.0,
			Inertia:        208.0,
			CenterOfMass:   [3]float64{0.0, 0.0, 0.0},
			DriverOrigin:   [3]float64{0.0, 0.7, 0.0},
			// rally-mka's box is 1.6 x 1.18 x 3.64 in full size;
			// lacking v0.25 takes half extents.
			CollisionBoxCenter:      [3]float64{0.0, 0.34, -0.3},
			CollisionBoxHalfExtents: [3]float64{0.8, 0.59, 1.82},
			Friction:                0.5,
			Restitution:             0.0,
		},
		Wheels: WheelParams{
			Mass:              20.0,
			Inertia:           0.9,
			Radius:            0.25,
			Friction:          1.0,
			Restitution:       0.0,
			RoadLoadStiffness: 500.0,
		},
		Hubs: HubParams{
			Mass:    1.0,
			Inertia: 0.01,
		},
		Axes: []AxisParams{
			{
				Position:              [3]float64{0.0, -0.18, 0.96},
				Width:                 1.7,
				SuspensionLength:      0.16,
				SpringLength:          0.25,
				SpringFrequency:       2.9,
				SpringDamping:         0.8,
				CoiloverRelaxedLength: 0.0,
				AntiRollBarStiffness:  0.0,
				CorneringStiffness:    5000.0,
				CasterAngle:           6.0,
				DiveTorqueGain:        0.6,
				MaxSteeringAngle:      45.0,
				MaxAcceleration:       145 * 1.4,
				MaxBraking:            250 * 1.5,
				ReverseRatio:          0.5,
				LeftWheelNode:         "FLWheel",
				RightWheelNode:        "FRWheel",
				LeftHubNode:           "FLHub",
				RightHubNode:          "FRHub",
			},
			{
				Position:              [3]float64{0.0, -0.18, -1.37},
				Width:                 1.7,
				SuspensionLength:      0.16,
				SpringLength:          0.25,
				SpringFrequency:       2.7,
				SpringDamping:         0.8,
				CoiloverRelaxedLength: 0.0,
				AntiRollBarStiffness:  0.0,
				CorneringStiffness:    5000.0,
				MaxSteeringAngle:      0.0,
				MaxAcceleration:       145 * 1.4,
				MaxBraking:            180 * 3.0,
				ReverseRatio:          0.5,
				LeftWheelNode:         "BLWheel",
				RightWheelNode:        "BRWheel",
				LeftHubNode:           "BLHub",
				RightHubNode:          "BRHub",
			},
		},
		Engine: EngineParams{
			IdleRPM: 900.0,
			MaxRPM:  6500.0,
			TorqueCurve: [][2]float64{
				{900.0, 140.0},
				{1500.0, 185.0},
				{2500.0, 192.0},
				{3500.0, 198.0},
				{4500.0, 205.0},
				{5500.0, 192.0},
				{6500.0, 168.0},
			},
			EngineBraking: 50.0,
			Inertia:       0.15,
		},
		Gearbox: GearboxParams{
			GearRatios:      []float64{4.0, 2.4, 1.8, 1.4, 1.1, 0.85, 0.65},
			FinalDriveRatio: 3.9,
			ReverseRatio:    3.3,
			ShiftTime:       0.15,
		},
		ABSStrength: 0.0,
		Sound: SoundParams{
			Enabled:     true,
			Volume:      0.8,
			SlipEnabled: true,
			SlipVolume:  0.5,
		},
		Skid: SkidParams{
			Mode: SkidModeBump,
		},
	}
}

// DefaultCameraParams returns the three camera views the game
// originally shipped with (chase first at startup).
func DefaultCameraParams() CameraParams {
	return CameraParams{
		ActiveView: "chase",
		Views: []CameraViewParams{
			{
				Name: "driver",
				Kind: CameraViewKindDriver,
				FoV:  70.0,
			},
			{
				Name:     "hood",
				Kind:     CameraViewKindHood,
				FoV:      66.0,
				Position: [3]float64{0.0, 0.65, 1.3},
			},
			{
				Name:           "chase",
				Kind:           CameraViewKindChase,
				FoV:            66.0,
				AnchorDistance: 6.0,
				CameraDistance: 15.0,
				Pitch:          -35.0,
			},
		},
	}
}

// DefaultInputParams returns the keyboard response speeds the game
// originally shipped with, with the automatic counter-steer on and
// the speed-sensitive steering cap off (the cap was removed
// 2026-11-20 at the user's request).
func DefaultInputParams() InputParams {
	return InputParams{
		Keyboard: KeyboardParams{
			AccelerationChangeSpeed:   2.0,
			DecelerationChangeSpeed:   4.0,
			SteeringChangeSpeed:       3.0,
			SteeringRestoreSpeed:      6.0,
			RecoverEnabled:            true,
			SteeringSpeedLimitEnabled: false,
		},
		Gamepad: GamepadParams{
			Enabled:    true,
			Deadzone:   0.08,
			SlipRumble: 0.8,
		},
		Wheel: WheelInputParams{
			FFBStrength:  0.1,
			FFBMaxTorque: 45,
		},
	}
}

// Validate rejects values the physics setup cannot use.
func (p VehicleParams) Validate() error {
	if p.Chassis.Mass <= 0 {
		return fmt.Errorf("chassis.mass must be positive, got %v", p.Chassis.Mass)
	}
	if p.Chassis.Inertia <= 0 {
		return fmt.Errorf("chassis.inertia must be positive, got %v", p.Chassis.Inertia)
	}
	for i, v := range p.Chassis.CenterOfMass {
		if v < -1.0 || v > 1.0 {
			return fmt.Errorf("chassis.centerOfMass[%d] must be between -1 and 1, got %v", i, v)
		}
	}
	for i, v := range p.Chassis.DriverOrigin {
		if v < -2.0 || v > 2.0 {
			return fmt.Errorf("chassis.driverOrigin[%d] must be between -2 and 2, got %v", i, v)
		}
	}
	if p.Wheels.Mass <= 0 {
		return fmt.Errorf("wheels.mass must be positive, got %v", p.Wheels.Mass)
	}
	if p.Wheels.Inertia <= 0 {
		return fmt.Errorf("wheels.inertia must be positive, got %v", p.Wheels.Inertia)
	}
	if p.Wheels.Radius <= 0 {
		return fmt.Errorf("wheels.radius must be positive, got %v", p.Wheels.Radius)
	}
	if p.Hubs.Mass <= 0 {
		return fmt.Errorf("hubs.mass must be positive, got %v", p.Hubs.Mass)
	}
	if p.Hubs.Inertia <= 0 {
		return fmt.Errorf("hubs.inertia must be positive, got %v", p.Hubs.Inertia)
	}
	if p.ABSStrength < 0 || p.ABSStrength > 1 {
		return fmt.Errorf("absStrength must be between 0 and 1, got %v", p.ABSStrength)
	}
	if p.Sound.Volume < 0 || p.Sound.Volume > 1 {
		return fmt.Errorf("sound.volume must be between 0 and 1, got %v", p.Sound.Volume)
	}
	if p.Sound.SlipVolume < 0 || p.Sound.SlipVolume > 1 {
		return fmt.Errorf("sound.slipVolume must be between 0 and 1, got %v", p.Sound.SlipVolume)
	}
	if p.Skid.Mode != SkidModeFlat && p.Skid.Mode != SkidModeBump {
		return fmt.Errorf("skid.mode must be %q or %q, got %q", SkidModeFlat, SkidModeBump, p.Skid.Mode)
	}
	if p.Engine.IdleRPM < 0 {
		return fmt.Errorf("engine.idleRPM must not be negative, got %v", p.Engine.IdleRPM)
	}
	if p.Engine.MaxRPM <= p.Engine.IdleRPM {
		return fmt.Errorf("engine.maxRPM must be greater than engine.idleRPM, got %v <= %v", p.Engine.MaxRPM, p.Engine.IdleRPM)
	}
	if len(p.Engine.TorqueCurve) == 0 {
		return fmt.Errorf("engine.torqueCurve must have at least 1 point")
	}
	for i, point := range p.Engine.TorqueCurve {
		if point[1] < 0 {
			return fmt.Errorf("engine.torqueCurve[%d] torque must not be negative, got %v", i, point[1])
		}
		if i > 0 && point[0] <= p.Engine.TorqueCurve[i-1][0] {
			return fmt.Errorf("engine.torqueCurve must be in ascending rpm order, got %v after %v", point[0], p.Engine.TorqueCurve[i-1][0])
		}
	}
	if p.Engine.EngineBraking < 0 {
		return fmt.Errorf("engine.engineBraking must not be negative, got %v", p.Engine.EngineBraking)
	}
	if p.Engine.Inertia <= 0 {
		return fmt.Errorf("engine.inertia must be positive, got %v", p.Engine.Inertia)
	}
	if len(p.Gearbox.GearRatios) == 0 {
		return fmt.Errorf("gearbox.gearRatios must have at least 1 gear")
	}
	for i, ratio := range p.Gearbox.GearRatios {
		if ratio <= 0 {
			return fmt.Errorf("gearbox.gearRatios[%d] must be positive, got %v", i, ratio)
		}
	}
	if p.Gearbox.FinalDriveRatio <= 0 {
		return fmt.Errorf("gearbox.finalDriveRatio must be positive, got %v", p.Gearbox.FinalDriveRatio)
	}
	if p.Gearbox.ReverseRatio <= 0 {
		return fmt.Errorf("gearbox.reverseRatio must be positive, got %v", p.Gearbox.ReverseRatio)
	}
	if p.Gearbox.ShiftTime < 0 || p.Gearbox.ShiftTime > 2 {
		return fmt.Errorf("gearbox.shiftTime must be between 0 and 2, got %v", p.Gearbox.ShiftTime)
	}
	if len(p.Axes) != 2 {
		return fmt.Errorf("axes must have exactly 2 entries (front, rear), got %d", len(p.Axes))
	}
	for i, axis := range p.Axes {
		if axis.Width <= 0 {
			return fmt.Errorf("axes[%d].width must be positive, got %v", i, axis.Width)
		}
		if axis.SuspensionLength < 0 {
			return fmt.Errorf("axes[%d].suspensionLength must not be negative, got %v", i, axis.SuspensionLength)
		}
		if axis.SpringLength < 0 {
			return fmt.Errorf("axes[%d].springLength must not be negative, got %v", i, axis.SpringLength)
		}
		if axis.SpringFrequency <= 0 {
			return fmt.Errorf("axes[%d].springFrequency must be positive, got %v", i, axis.SpringFrequency)
		}
		if axis.SpringDamping < 0 {
			return fmt.Errorf("axes[%d].springDamping must not be negative, got %v", i, axis.SpringDamping)
		}
		if axis.AntiRollBarStiffness < 0 {
			return fmt.Errorf("axes[%d].antiRollBarStiffness must not be negative, got %v", i, axis.AntiRollBarStiffness)
		}
		if axis.CorneringStiffness < 0 {
			return fmt.Errorf("axes[%d].corneringStiffness must not be negative, got %v", i, axis.CorneringStiffness)
		}
		if axis.CasterAngle < 0 || axis.CasterAngle > 20 {
			return fmt.Errorf("axes[%d].casterAngle must be in [0, 20], got %v", i, axis.CasterAngle)
		}
		if axis.DiveTorqueGain < 0 || axis.DiveTorqueGain > 2 {
			return fmt.Errorf("axes[%d].diveTorqueGain must be in [0, 2], got %v", i, axis.DiveTorqueGain)
		}
		if axis.MaxAcceleration < 0 {
			return fmt.Errorf("axes[%d].maxAcceleration must not be negative, got %v", i, axis.MaxAcceleration)
		}
		if axis.MaxBraking < 0 {
			return fmt.Errorf("axes[%d].maxBraking must not be negative, got %v", i, axis.MaxBraking)
		}
		if axis.ReverseRatio < 0 || axis.ReverseRatio > 1 {
			return fmt.Errorf("axes[%d].reverseRatio must be between 0 and 1, got %v", i, axis.ReverseRatio)
		}
	}
	return nil
}

// Validate rejects camera values the views cannot use.
func (p CameraParams) Validate() error {
	if len(p.Views) == 0 {
		return fmt.Errorf("views must have at least 1 entry")
	}
	seen := make(map[string]struct{})
	for i, view := range p.Views {
		if view.Name == "" {
			return fmt.Errorf("views[%d].name must not be empty", i)
		}
		if _, ok := seen[view.Name]; ok {
			return fmt.Errorf("views[%d].name %q is duplicated", i, view.Name)
		}
		seen[view.Name] = struct{}{}
		if view.FoV <= 0 || view.FoV >= 180 {
			return fmt.Errorf("views[%d].fov must be between 0 and 180, got %v", i, view.FoV)
		}
		switch view.Kind {
		case CameraViewKindDriver:
		case CameraViewKindHood:
			for j, v := range view.Position {
				if v < -2.0 || v > 2.0 {
					return fmt.Errorf("views[%d].position[%d] must be between -2 and 2, got %v", i, j, v)
				}
			}
		case CameraViewKindChase:
			if view.AnchorDistance <= 0 {
				return fmt.Errorf("views[%d].anchorDistance must be positive, got %v", i, view.AnchorDistance)
			}
			if view.CameraDistance <= 0 {
				return fmt.Errorf("views[%d].cameraDistance must be positive, got %v", i, view.CameraDistance)
			}
		default:
			return fmt.Errorf("views[%d].kind must be driver, hood or chase, got %q", i, view.Kind)
		}
	}
	if p.ActiveView != "" {
		if _, ok := seen[p.ActiveView]; !ok {
			return fmt.Errorf("activeView %q does not match any view name", p.ActiveView)
		}
	}
	return nil
}

// Validate rejects input values the keyboard handling cannot use.
func (p InputParams) Validate() error {
	if err := p.Keyboard.Validate(); err != nil {
		return err
	}
	if err := p.Gamepad.Validate(); err != nil {
		return err
	}
	return p.Wheel.Validate()
}

// WheelInputParams is the steering wheel's force
// feedback setup. FFBStrength scales the force (0..1,
// 0 turns the effect off); FFBMaxTorque is the steering
// aligning torque in N·m (at the road wheels, see
// Car.SteeringAlignTorque) that maps to full force.
type WheelInputParams struct {
	FFBStrength  float64 `json:"ffbStrength"`
	FFBMaxTorque float64 `json:"ffbMaxTorque"`
}

// Validate rejects wheel values the force feedback
// handling cannot use.
func (p WheelInputParams) Validate() error {
	if p.FFBStrength < 0 || p.FFBStrength > 1 {
		return fmt.Errorf("wheel ffbStrength must be in [0, 1], got %v", p.FFBStrength)
	}
	if p.FFBMaxTorque <= 0 || p.FFBMaxTorque > 500 {
		return fmt.Errorf("wheel ffbMaxTorque must be in (0, 500], got %v", p.FFBMaxTorque)
	}
	return nil
}

// Validate rejects gamepad values the gamepad handling cannot use.
func (p GamepadParams) Validate() error {
	if p.Deadzone < 0 || p.Deadzone >= 0.5 {
		return fmt.Errorf("gamepad deadzone must be in [0, 0.5), got %v", p.Deadzone)
	}
	if p.SlipRumble < 0 || p.SlipRumble > 1 {
		return fmt.Errorf("gamepad slipRumble must be in [0, 1], got %v", p.SlipRumble)
	}
	return nil
}

// Validate rejects keyboard values the keyboard handling cannot use.
func (p KeyboardParams) Validate() error {
	if p.AccelerationChangeSpeed < 0 {
		return fmt.Errorf("accelerationChangeSpeed must not be negative, got %v", p.AccelerationChangeSpeed)
	}
	if p.DecelerationChangeSpeed < 0 {
		return fmt.Errorf("decelerationChangeSpeed must not be negative, got %v", p.DecelerationChangeSpeed)
	}
	if p.SteeringChangeSpeed < 0 {
		return fmt.Errorf("steeringChangeSpeed must not be negative, got %v", p.SteeringChangeSpeed)
	}
	if p.SteeringRestoreSpeed < 0 {
		return fmt.Errorf("steeringRestoreSpeed must not be negative, got %v", p.SteeringRestoreSpeed)
	}
	return nil
}

// NeedsRestart compares against the params the car was built with and
// lists the creation-time values that changed (live values are not
// listed: they apply on reload).
func (p VehicleParams) NeedsRestart(built VehicleParams) []string {
	var notes []string
	if p.Chassis.NodeName != built.Chassis.NodeName {
		notes = append(notes, "chassis.nodeName")
	}
	if !equalStrings(p.Chassis.HeadLightNodes, built.Chassis.HeadLightNodes) ||
		!equalStrings(p.Chassis.TailLightNodes, built.Chassis.TailLightNodes) ||
		!equalStrings(p.Chassis.BeamLightNodes, built.Chassis.BeamLightNodes) ||
		!equalStrings(p.Chassis.StopLightNodes, built.Chassis.StopLightNodes) {
		notes = append(notes, "chassis light node names")
	}
	if p.Chassis.CenterOfMass != built.Chassis.CenterOfMass {
		notes = append(notes, "chassis.centerOfMass")
	}
	if p.Chassis.CollisionBoxCenter != built.Chassis.CollisionBoxCenter {
		notes = append(notes, "chassis.collisionBoxCenter")
	}
	if p.Chassis.CollisionBoxHalfExtents != built.Chassis.CollisionBoxHalfExtents {
		notes = append(notes, "chassis.collisionBoxHalfExtents")
	}
	if p.Chassis.Friction != built.Chassis.Friction {
		notes = append(notes, "chassis.friction")
	}
	if p.Chassis.Restitution != built.Chassis.Restitution {
		notes = append(notes, "chassis.restitution")
	}
	if p.Wheels.Radius != built.Wheels.Radius {
		notes = append(notes, "wheels.radius")
	}
	if p.Wheels.Friction != built.Wheels.Friction {
		notes = append(notes, "wheels.friction")
	}
	if p.Wheels.Restitution != built.Wheels.Restitution {
		notes = append(notes, "wheels.restitution")
	}
	for i := range p.Axes {
		if i >= len(built.Axes) {
			break
		}
		if p.Axes[i].Position != built.Axes[i].Position {
			notes = append(notes, fmt.Sprintf("axes[%d].position", i))
		}
		if p.Axes[i].Width != built.Axes[i].Width {
			notes = append(notes, fmt.Sprintf("axes[%d].width", i))
		}
		if p.Axes[i].LeftWheelNode != built.Axes[i].LeftWheelNode ||
			p.Axes[i].RightWheelNode != built.Axes[i].RightWheelNode ||
			p.Axes[i].LeftHubNode != built.Axes[i].LeftHubNode ||
			p.Axes[i].RightHubNode != built.Axes[i].RightHubNode {
			notes = append(notes, fmt.Sprintf("axes[%d] node names", i))
		}
	}
	return notes
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// loadParams reads, unmarshals and validates one params file.
// Missing fields keep the defaults, so a file that predates a new
// option (or one the user deleted a line from) still behaves like
// the defaults for that option.
func loadParams[T any](path string, def T, validate func(T) error) (T, error) {
	params := def
	data, err := os.ReadFile(path)
	if err != nil {
		return params, err
	}
	if err := json.Unmarshal(data, &params); err != nil {
		return params, fmt.Errorf("invalid JSON in %s: %w", path, err)
	}
	if err := validate(params); err != nil {
		return params, fmt.Errorf("invalid params in %s: %w", path, err)
	}
	return params, nil
}

// saveParams writes params as indented JSON, creating the parent
// directory as needed.
func saveParams[T any](path string, params T) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(params, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// LoadVehicleParams reads and validates params/vehicle.json.
func LoadVehicleParams(path string) (VehicleParams, error) {
	return loadParams(path, DefaultVehicleParams(), VehicleParams.Validate)
}

// LoadCameraParams reads and validates params/camera.json.
func LoadCameraParams(path string) (CameraParams, error) {
	return loadParams(path, DefaultCameraParams(), CameraParams.Validate)
}

// LoadInputParams reads and validates params/input.json.
func LoadInputParams(path string) (InputParams, error) {
	return loadParams(path, DefaultInputParams(), InputParams.Validate)
}

// SaveVehicleParams writes params/vehicle.json.
func SaveVehicleParams(path string, params VehicleParams) error {
	return saveParams(path, params)
}

// SaveCameraParams writes params/camera.json.
func SaveCameraParams(path string, params CameraParams) error {
	return saveParams(path, params)
}

// SaveInputParams writes params/input.json.
func SaveInputParams(path string, params InputParams) error {
	return saveParams(path, params)
}

// resolveParamsFile finds params/<name>, first next to the
// executable, then in the working directory.
func resolveParamsFile(name string) (string, bool) {
	if exe, err := os.Executable(); err == nil {
		path := filepath.Join(filepath.Dir(exe), "params", name)
		if _, err := os.Stat(path); err == nil {
			return path, true
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		path := filepath.Join(cwd, "params", name)
		if _, err := os.Stat(path); err == nil {
			return path, true
		}
	}
	return "", false
}

// defaultParamsFile is where a missing params file is created:
// next to the executable.
func defaultParamsFile(name string) string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "params", name)
	}
	return filepath.Join("params", name)
}

// loadParamsOrDefault loads a params file when it exists and is
// valid. A missing file is created next to the executable with the
// default values; an invalid file falls back to the defaults (the
// file is left alone so the user can fix it) and keeps its path so a
// later fix is picked up by the hot reload.
func loadParamsOrDefault[T any](name string, def T, load func(string) (T, error), save func(string, T) error, label string) (T, string) {
	if path, ok := resolveParamsFile(name); ok {
		params, err := load(path)
		if err == nil {
			slog.Info(label+" loaded", "path", path)
			return params, path
		}
		slog.Warn(label+" invalid, using defaults", "path", path, "error", err)
		return def, path
	}
	path := defaultParamsFile(name)
	if err := save(path, def); err == nil {
		slog.Info(label+" file created with defaults", "path", path)
		return def, path
	} else {
		slog.Warn("could not write default "+label, "path", path, "error", err)
	}
	if cwd, err := os.Getwd(); err == nil {
		alt := filepath.Join(cwd, "params", name)
		if err := save(alt, def); err == nil {
			return def, alt
		}
	}
	return def, path
}

// LoadVehicleParamsOrDefault loads params/vehicle.json, creating it
// with the defaults when it is missing.
func LoadVehicleParamsOrDefault() (VehicleParams, string) {
	return loadParamsOrDefault(vehicleParamsFile, DefaultVehicleParams(), LoadVehicleParams, SaveVehicleParams, "vehicle params")
}

// LoadCameraParamsOrDefault loads params/camera.json, creating it
// with the defaults when it is missing.
func LoadCameraParamsOrDefault() (CameraParams, string) {
	return loadParamsOrDefault(cameraParamsFile, DefaultCameraParams(), LoadCameraParams, SaveCameraParams, "camera params")
}

// LoadInputParamsOrDefault loads params/input.json, creating it with
// the defaults when it is missing.
func LoadInputParamsOrDefault() (InputParams, string) {
	return loadParamsOrDefault(inputParamsFile, DefaultInputParams(), LoadInputParams, SaveInputParams, "input params")
}

func vec3(v [3]float64) dprec.Vec3 {
	return dprec.NewVec3(v[0], v[1], v[2])
}
