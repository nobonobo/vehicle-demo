package widget

import (
	"fmt"
	"math"
	"time"

	"github.com/mokiat/gog/opt"
	"github.com/mokiat/gomath/sprec"
	"github.com/mokiat/lacking/ui"
	co "github.com/mokiat/lacking/ui/component"
	"github.com/mokiat/lacking/ui/std"
)

// Cluster is the instrument cluster HUD: a single tachometer
// dial with a red needle, the gear indicator in its centre and
// a digital speed readout underneath it.
var Cluster = co.Define[*clusterComponent]()

// ClusterValues is one snapshot of the instruments.
type ClusterValues struct {
	RPM      float64 // engine speed, revolutions per minute
	MaxRPM   float64 // engine redline, revolutions per minute
	Gear     string  // gear label: "R", "N", "1", ...
	SpeedKmh float64 // road speed, km/h (always positive)
}

// ClusterData provides the cluster with its live values. Values
// is called on every draw, so it should read the current state
// (for example from the car system) rather than cache it.
type ClusterData struct {
	Values func() ClusterValues
}

var defaultClusterData = ClusterData{
	Values: func() ClusterValues { return ClusterValues{Gear: "-"} },
}

const (
	clusterWidth  = 208
	clusterHeight = 208
	dialRadius    = 92.0
	// The dial sweeps 270 degrees, from 135 degrees (bottom
	// left) clockwise through the top to 45 degrees (bottom
	// right), leaving a gap at the bottom. Angles are in screen
	// space (y down), so growing angles turn clockwise.
	dialStartAngle = 135.0
	dialSweepAngle = 270.0
)

var needleColor = ui.RGB(0xFF, 0x2E, 0x1F)

type clusterComponent struct {
	co.BaseComponent

	font   *ui.Font
	values func() ClusterValues
}

func (c *clusterComponent) OnCreate() {
	c.font = co.OpenFont(c.Scope(), "ui:///roboto-bold.ttf")
	// The instruments are live: refresh the drawing regularly,
	// like the metrics flame graph does.
	co.Every(c.Scope(), 50*time.Millisecond, func() {
		c.Invalidate()
	})
}

func (c *clusterComponent) OnUpsert() {
	data := co.GetOptionalData(c.Properties(), defaultClusterData)
	c.values = data.Values
	if c.values == nil {
		c.values = defaultClusterData.Values
	}
}

func (c *clusterComponent) Render() co.Instance {
	return co.New(std.Element, func() {
		co.WithLayoutData(c.Properties().LayoutData())
		co.WithData(std.ElementData{
			Essence:   c,
			IdealSize: opt.V(ui.NewSize(clusterWidth, clusterHeight)),
		})
		co.WithChildren(c.Properties().Children())
	})
}

func (c *clusterComponent) OnRender(element *ui.Element, canvas *ui.Canvas) {
	bounds := canvas.DrawBounds(element, true)
	canvas.Push()
	canvas.Translate(bounds.Position)
	c.drawTachometer(canvas, sprec.NewVec2(104, 104), c.values())
	canvas.Pop()
}

// dialPoint returns the point at the given value fraction (0..1)
// and radius on a dial centred at center.
func dialPoint(center sprec.Vec2, fraction, radius float64) sprec.Vec2 {
	angle := (dialStartAngle + dialSweepAngle*fraction) * math.Pi / 180.0
	return sprec.NewVec2(
		center.X+float32(radius*math.Cos(angle)),
		center.Y+float32(radius*math.Sin(angle)),
	)
}

func (c *clusterComponent) drawFace(canvas *ui.Canvas, center sprec.Vec2) {
	canvas.Reset()
	canvas.SetStrokeColor(ui.RGBA(255, 255, 255, 90))
	canvas.SetStrokeSize(2)
	canvas.Circle(center, float32(dialRadius))
	canvas.Fill(ui.Fill{Color: ui.RGBA(0, 0, 0, 150)})
	canvas.Stroke()
}

// drawArc strokes an arc segment of the dial between two value
// fractions at the given radius, approximated with straight
// segments.
func (c *clusterComponent) drawArc(canvas *ui.Canvas, center sprec.Vec2, fromFraction, toFraction, radius float64, color ui.Color, width float32) {
	steps := 24
	canvas.Reset()
	canvas.SetStrokeColor(color)
	canvas.SetStrokeSize(width)
	for i := 0; i <= steps; i++ {
		fraction := fromFraction + (toFraction-fromFraction)*float64(i)/float64(steps)
		point := dialPoint(center, fraction, radius)
		if i == 0 {
			canvas.MoveTo(point)
		} else {
			canvas.LineTo(point)
		}
	}
	canvas.Stroke()
}

// drawTicks draws the tachometer's ticks and labels. Major ticks
// are drawn every majorStep up to scaleMax, minor ticks every
// minorStep; labels show the value multiplied by labelScale (so
// 1000 rpm steps are labelled 0, 1, 2, ...).
func (c *clusterComponent) drawTicks(canvas *ui.Canvas, center sprec.Vec2, scaleMax, majorStep, minorStep, labelScale float64) {
	if minorStep > 0 {
		for v := 0.0; v <= scaleMax+1e-9; v += minorStep {
			fraction := v / scaleMax
			canvas.Reset()
			canvas.SetStrokeColor(ui.White())
			canvas.SetStrokeSize(1)
			canvas.MoveTo(dialPoint(center, fraction, dialRadius-8))
			canvas.LineTo(dialPoint(center, fraction, dialRadius-3))
			canvas.Stroke()
		}
	}
	for v := 0.0; v <= scaleMax+1e-9; v += majorStep {
		fraction := v / scaleMax
		canvas.Reset()
		canvas.SetStrokeColor(ui.White())
		canvas.SetStrokeSize(2)
		canvas.MoveTo(dialPoint(center, fraction, dialRadius-15))
		canvas.LineTo(dialPoint(center, fraction, dialRadius-3))
		canvas.Stroke()

		label := fmt.Sprintf("%d", int(math.Round(v*labelScale)))
		c.drawCenteredText(canvas, label, dialPoint(center, fraction, dialRadius-32), 14, ui.White())
	}
}

func (c *clusterComponent) drawNeedle(canvas *ui.Canvas, center sprec.Vec2, fraction float64) {
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}
	canvas.Reset()
	canvas.SetStrokeColor(needleColor)
	canvas.SetStrokeSize(4)
	canvas.MoveTo(dialPoint(center, fraction, -12))
	canvas.LineTo(dialPoint(center, fraction, dialRadius-22))
	canvas.Stroke()

	canvas.Reset()
	canvas.SetStrokeColor(needleColor)
	canvas.SetStrokeSize(2)
	canvas.Circle(center, 7)
	canvas.Fill(ui.Fill{Color: ui.RGBA(0, 0, 0, 255)})
	canvas.Stroke()
}

// drawCenteredText draws one line of text centred at position.
func (c *clusterComponent) drawCenteredText(canvas *ui.Canvas, text string, position sprec.Vec2, size float32, color ui.Color) {
	runes := []rune(text)
	width := c.font.LineWidth(runes, size)
	height := c.font.LineHeight(size)
	canvas.Reset()
	canvas.FillTextLine(runes, sprec.NewVec2(
		position.X-width/2,
		position.Y-height/2,
	), ui.Typography{
		Font:  c.font,
		Size:  size,
		Color: color,
	})
}

func (c *clusterComponent) drawTachometer(canvas *ui.Canvas, center sprec.Vec2, values ClusterValues) {
	maxRPM := values.MaxRPM
	if maxRPM <= 0 {
		maxRPM = 7000
	}
	// The scale runs to the next whole thousand above the
	// redline, with the redline zone drawn in red.
	scaleMax := math.Ceil(maxRPM/1000.0) * 1000.0
	if scaleMax <= maxRPM {
		scaleMax = maxRPM + 1000.0
	}

	c.drawFace(canvas, center)
	c.drawArc(canvas, center, maxRPM/scaleMax, 1.0, dialRadius-5, ui.RGB(0xD8, 0x20, 0x20), 5)
	c.drawTicks(canvas, center, scaleMax, 1000, 500, 0.001)
	c.drawNeedle(canvas, center, values.RPM/scaleMax)

	// Gear in the centre, the digital speed underneath it and
	// the digital revs small at the bottom of the dial.
	c.drawCenteredText(canvas, values.Gear,
		sprec.NewVec2(center.X, center.Y-38), 44, ui.White())
	c.drawCenteredText(canvas, fmt.Sprintf("%.0f", values.SpeedKmh),
		sprec.NewVec2(center.X, center.Y+27), 32, ui.White())
	c.drawCenteredText(canvas, "km/h",
		sprec.NewVec2(center.X, center.Y+49), 11, ui.RGBA(255, 255, 255, 170))
	c.drawCenteredText(canvas, fmt.Sprintf("%.0f rpm", values.RPM),
		sprec.NewVec2(center.X, center.Y+70), 13, ui.RGBA(255, 255, 255, 200))
}
