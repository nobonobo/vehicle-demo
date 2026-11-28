package input

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	inputkit "github.com/nobonobo/inputkit"
)

// The bindings live in params/mapping.json, read once at
// startup. When the file is missing, the built-in defaults
// are written out so it can be edited; when it is invalid,
// the defaults are used and the file is left alone so it
// can be fixed. Unlike input.json the mapping is not
// hot-reloaded: restart the game to apply an edit.
//
// The file holds the wiring (which device field drives
// which value) and any static shaping. Two shapings stay
// dynamic and are applied over the file's bindings on
// every rebuild: the keyboard ramp times (from the
// input.json response speeds) and the gamepad stick
// deadzone (from input.json's gamepad section).
const mappingFileName = "mapping.json"

// mappingFile is the on-disk form of the bindings.
type mappingFile struct {
	Comment  string        `json:"comment"`
	Bindings []bindingJSON `json:"bindings"`
}

// bindingJSON is one binding in mapping.json.
type bindingJSON struct {
	Value      string  `json:"value"`
	Source     string  `json:"source"`
	Deadzone   float32 `json:"deadzone,omitempty"`
	Saturation float32 `json:"saturation,omitempty"`
	Gamma      float32 `json:"gamma,omitempty"`
	Attack     float32 `json:"attack,omitempty"`
	Release    float32 `json:"release,omitempty"`
	Scale      float32 `json:"scale,omitempty"`
}

func (b bindingJSON) toBinding() inputkit.Binding {
	return inputkit.Binding{
		Value:      b.Value,
		Source:     b.Source,
		Deadzone:   b.Deadzone,
		Saturation: b.Saturation,
		Gamma:      b.Gamma,
		Attack:     b.Attack,
		Release:    b.Release,
		Scale:      b.Scale,
	}
}

func bindingToJSON(b inputkit.Binding) bindingJSON {
	return bindingJSON{
		Value:      b.Value,
		Source:     b.Source,
		Deadzone:   b.Deadzone,
		Saturation: b.Saturation,
		Gamma:      b.Gamma,
		Attack:     b.Attack,
		Release:    b.Release,
		Scale:      b.Scale,
	}
}

const mappingComment = "Input bindings for the inputkit layer: which device field (source) drives which value. " +
	"Sources are \"<device>:<kind>/<index>\" — keyboard:key/<HID usage>, and axis/button/value on the devices. " +
	"The keyboard ramp times and the gamepad left-stick deadzone are NOT here: they come from input.json and are applied over these bindings at runtime. " +
	"Read once at startup; restart the game to apply edits."

// defaultWiring returns the built-in bindings (the layout
// the game ships with), using the current attach names.
// The dynamic shapings are not part of it: applyMapping
// adds the keyboard ramps and the pad deadzone.
func (p *Provider) defaultWiring() []inputkit.Binding {
	kb := "keyboard"
	pad := p.padName
	return []inputkit.Binding{
		// Arrow keys drive; D / X shift, R recovers. The
		// steering keys feed the one steering value, the
		// left key through a -1 scale.
		{Value: valueSteering, Source: kb + ":key/80", Scale: -1}, // Left
		{Value: valueSteering, Source: kb + ":key/79"},            // Right
		{Value: valueThrottle, Source: kb + ":key/82"},            // Up
		{Value: valueBrake, Source: kb + ":key/81"},               // Down
		{Value: valueShiftUp, Source: kb + ":key/7"},              // D
		{Value: valueShiftDown, Source: kb + ":key/27"},           // X
		{Value: valueRecover, Source: kb + ":key/21"},             // R

		// Gamepad: left stick steers, triggers are the
		// pedals, LB / RB shift, Y recovers, the right
		// stick press cycles the camera, and B is the
		// handbrake (a plain on/off into the float
		// value — full brake while held). The menu
		// operations are not here: they are their own
		// definition with uimapping.json (see ui.go).
		{Value: valueSteering, Source: pad + ":axis/0"},
		{Value: valueThrottle, Source: pad + ":value/7"},
		{Value: valueBrake, Source: pad + ":value/6"},
		{Value: valueShiftUp, Source: pad + ":button/5"},
		{Value: valueShiftDown, Source: pad + ":button/4"},
		{Value: valueRecover, Source: pad + ":button/3"},
		{Value: valueCamera, Source: pad + ":button/11"},
		{Value: valueHandbrake, Source: pad + ":button/1"},

		// DIY steering wheel: its steering axis feeds
		// the same steering value, with no deadzone
		// (the user's preference: the wheel's centre is
		// exact, and any offset is theirs to feel).
		{Value: valueSteering, Source: p.wheelName + ":axis/0"},

		// Leonardo stick: the pedal axes are in report
		// order — 0 is the clutch, 1 the throttle, 2 the
		// brake, 3 the side brake (the adapter decodes
		// them to 0..1; see stick.go for the measured
		// layout); buttons 0..6 select gears 1..7 and
		// button 7 is reverse. Its throttle / brake feed
		// the same values as the other devices (largest
		// wins). The pedal pots rest above zero (measured:
		// side brake 4%, throttle 0%, brake 5.5%, clutch
		// 12%), so each pedal binding's deadzone sits just
		// above its rest to cancel the offset — device
		// adjustments live here in the mapping, not in
		// the adapter. The pots also read low at full
		// press (measured maxima: throttle 0.92, brake
		// 0.88, clutch 0.97), so each binding's
		// saturation sits 10-20% below full travel and
		// the pedal tops out a little early. The side
		// brake is a lever whose pot only sweeps about
		// half its range (max ~0.5), so its saturation
		// sits just under that. (Axis identity verified
		// by single-control captures 2026-11-28: report
		// order is Rz = side brake, Ry = throttle,
		// Rx = brake, Z = clutch.)
		{Value: valueHandbrake, Source: p.stickName + ":axis/0", Deadzone: 0.05, Saturation: 0.48},
		{Value: valueThrottle, Source: p.stickName + ":axis/1", Deadzone: 0.02, Saturation: 0.85},
		{Value: valueBrake, Source: p.stickName + ":axis/2", Deadzone: 0.07, Saturation: 0.82},
		{Value: valueClutch, Source: p.stickName + ":axis/3", Deadzone: 0.13, Saturation: 0.87},
		{Value: gearValue(1), Source: p.stickName + ":button/0"},
		{Value: gearValue(2), Source: p.stickName + ":button/1"},
		{Value: gearValue(3), Source: p.stickName + ":button/2"},
		{Value: gearValue(4), Source: p.stickName + ":button/3"},
		{Value: gearValue(5), Source: p.stickName + ":button/4"},
		{Value: gearValue(6), Source: p.stickName + ":button/5"},
		{Value: gearValue(7), Source: p.stickName + ":button/6"},
		{Value: valueGearReverse, Source: p.stickName + ":button/7"},
	}
}

// loadWiring reads params/mapping.json into the provider.
func (p *Provider) loadWiring() []inputkit.Binding {
	wiring, fromFile := loadWiringFile(mappingFileName, mappingComment, p.defaultWiring())
	p.wiringFromFile = fromFile
	return wiring
}

// loadWiringFile reads a bindings file (mapping.json and
// uimapping.json share the format). A missing file is
// created with the defaults; an unreadable or empty one
// falls back to the defaults (and is left alone).
func loadWiringFile(fileName, comment string, defaults []inputkit.Binding) (wiring []inputkit.Binding, fromFile bool) {
	path, ok := resolveMappingFile(fileName)
	if !ok {
		dumpPath := defaultMappingFile(fileName)
		if err := writeMappingFile(dumpPath, defaults, comment); err != nil {
			slog.Warn("input: could not write the default mapping", "path", dumpPath, "error", err)
		} else {
			slog.Info("input: default mapping written", "path", dumpPath)
		}
		return defaults, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		slog.Warn("input: mapping unreadable, using defaults", "path", path, "error", err)
		return defaults, false
	}
	var file mappingFile
	if err := json.Unmarshal(data, &file); err != nil {
		slog.Warn("input: mapping invalid, using defaults", "path", path, "error", err)
		return defaults, false
	}
	if len(file.Bindings) == 0 {
		slog.Warn("input: mapping has no bindings, using defaults", "path", path)
		return defaults, false
	}
	wiring = make([]inputkit.Binding, len(file.Bindings))
	for i, b := range file.Bindings {
		wiring[i] = b.toBinding()
	}
	slog.Info("input: mapping loaded", "path", path, "bindings", len(wiring))
	return wiring, true
}

// writeMappingFile dumps bindings to path in the shared
// mapping-file format, headed by the given comment.
func writeMappingFile(path string, wiring []inputkit.Binding, comment string) error {
	file := mappingFile{Comment: comment}
	for _, b := range wiring {
		file.Bindings = append(file.Bindings, bindingToJSON(b))
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// renameSource rewrites the wiring's sources from an old
// attach name to the actual one, when a device attaches
// under a different name than expected (an adapter type
// rename). User edits to the other bindings are kept.
func (p *Provider) renameSource(oldName, newName string) {
	for i := range p.wiring {
		if strings.HasPrefix(p.wiring[i].Source, oldName+":") {
			p.wiring[i].Source = newName + p.wiring[i].Source[len(oldName):]
		}
	}
}

// resolveMappingFile finds a bindings file in params/,
// first next to the executable, then in the working
// directory (the same rule the params files use).
func resolveMappingFile(fileName string) (string, bool) {
	if exe, err := os.Executable(); err == nil {
		path := filepath.Join(filepath.Dir(exe), "params", fileName)
		if _, err := os.Stat(path); err == nil {
			return path, true
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		path := filepath.Join(cwd, "params", fileName)
		if _, err := os.Stat(path); err == nil {
			return path, true
		}
	}
	return "", false
}

// defaultMappingFile is where a missing bindings file is
// created: next to the executable.
func defaultMappingFile(fileName string) string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "params", fileName)
	}
	return filepath.Join("params", fileName)
}
