package render

import (
	"fmt"
	"math"
	"strings"

	"collago/internal/canvas"
	"collago/internal/config"

	"gopkg.in/gographics/imagick.v3/imagick"
)

const defaultTextPointSize = 120

type textEffectSpec struct {
	color   string
	opacity float64
	blur    float64
	x       int
	y       int
}

type textSpec struct {
	text             string
	mode             string
	font             string
	fill             string
	strokeColor      string
	strokeWidth      float64
	pointSize        float64
	kerning          float64
	interlineSpacing float64
	opacity          float64
	gravity          string
	width            int
	height           int
	rotate           float64
	x                int
	y                int
	shadow           textEffectSpec
	glow             textEffectSpec
}

type textMeasurer struct {
	scratch *imagick.MagickWand
	widths  map[string]float64
}

// BuildTextLayer renders a scene text layer to a transparent wand.
func BuildTextLayer(spec canvas.Spec, tl config.TextLayer) (*imagick.MagickWand, error) {
	ts, err := resolveTextSpec(spec, tl)
	if err != nil {
		return nil, err
	}

	dw, err := newTextDrawingWand(ts)
	if err != nil {
		return nil, err
	}
	defer dw.Destroy()

	measurer, err := newTextMeasurer()
	if err != nil {
		return nil, err
	}
	defer measurer.Destroy()

	text := ts.text
	if ts.mode == "caption" {
		text = wrapCaptionText(measurer, dw, text, ts.width)
	}

	metrics, err := measurer.Measure(dw, text)
	if err != nil {
		return nil, err
	}

	baseW := maxInt(1, int(math.Ceil(metrics.TextWidth)))
	baseH := maxInt(1, int(math.Ceil(metrics.TextHeight)))
	if (ts.mode == "caption" || ts.mode == "pre") && ts.width > 0 {
		baseW = ts.width
	}
	if ts.height > 0 {
		baseH = maxInt(baseH, ts.height)
	}

	pad := effectPadding(ts)
	canvasW := baseW + pad*2
	canvasH := baseH + pad*2

	base := imagick.NewMagickWand()
	bg := imagick.NewPixelWand()
	bg.SetColor("none")
	if err := base.NewImage(uint(canvasW), uint(canvasH), bg); err != nil {
		bg.Destroy()
		base.Destroy()
		return nil, fmt.Errorf("text canvas: %w", err)
	}
	bg.Destroy()

	x, y := textOrigin(ts.gravity, baseW, baseH, metrics)
	x += float64(pad)
	y += float64(pad)
	if err := base.AnnotateImage(dw, x, y, 0, text); err != nil {
		base.Destroy()
		return nil, fmt.Errorf("text annotate: %w", err)
	}

	if ts.rotate != 0 {
		rotated, err := rotateTransparent(base, ts.rotate)
		base.Destroy()
		if err != nil {
			return nil, err
		}
		base = rotated
	}

	result, err := compositeTextEffects(base, ts)
	base.Destroy()
	if err != nil {
		return nil, err
	}

	if ts.opacity < 1 {
		if err := result.SetImageAlphaChannel(imagick.ALPHA_CHANNEL_SET); err != nil {
			result.Destroy()
			return nil, fmt.Errorf("text alpha channel: %w", err)
		}
		if err := evalAlpha(result, imagick.EVAL_OP_MULTIPLY, ts.opacity); err != nil {
			result.Destroy()
			return nil, fmt.Errorf("text opacity: %w", err)
		}
	}

	return result, nil
}

func resolveTextSpec(spec canvas.Spec, tl config.TextLayer) (textSpec, error) {
	mode := tl.Mode
	if mode == "" {
		mode = "label"
	}

	gravity := strings.ToLower(tl.Gravity)
	if gravity == "" {
		gravity = "northwest"
	}

	pointSize := scaleFloat(spec, float64(tl.PointSize))
	if tl.PointSize == 0 {
		pointSize = scaleFloat(spec, defaultTextPointSize)
	}
	if pointSize < 1 {
		pointSize = 1
	}

	opacity := tl.Opacity
	if opacity == 0 {
		opacity = 1
	}

	return textSpec{
		text:             tl.Text,
		mode:             mode,
		font:             tl.Font,
		fill:             firstNonEmpty(tl.Fill, frameColor),
		strokeColor:      firstNonEmpty(tl.StrokeColor, "#000000"),
		strokeWidth:      scaleFloat(spec, tl.StrokeWidth),
		pointSize:        pointSize,
		kerning:          scaleSignedFloat(spec, tl.Kerning),
		interlineSpacing: scaleSignedFloat(spec, float64(tl.InterlineSpacing)),
		opacity:          opacity,
		gravity:          gravity,
		width:            spec.ScaleSize(tl.Width),
		height:           spec.ScaleSize(tl.Height),
		rotate:           tl.Rotate,
		x:                spec.ScalePos(tl.X, 'x'),
		y:                spec.ScalePos(tl.Y, 'y'),
		shadow: textEffectSpec{
			color:   firstNonEmpty(tl.ShadowColor, "#000000"),
			opacity: tl.ShadowOpacity,
			blur:    scaleFloat(spec, tl.ShadowBlur),
			x:       spec.ScalePos(tl.ShadowX, 'x') - spec.LayoutOffsetX,
			y:       spec.ScalePos(tl.ShadowY, 'y'),
		},
		glow: textEffectSpec{
			color:   firstNonEmpty(tl.GlowColor, "#ffffff"),
			opacity: tl.GlowOpacity,
			blur:    scaleFloat(spec, tl.GlowBlur),
		},
	}, nil
}

func newTextDrawingWand(ts textSpec) (*imagick.DrawingWand, error) {
	dw := imagick.NewDrawingWand()
	dw.SetTextAntialias(true)
	dw.SetFontSize(ts.pointSize)
	dw.SetGravity(gravityType(ts.gravity))
	dw.SetTextAlignment(textAlign(ts.gravity))
	dw.SetTextKerning(ts.kerning)
	dw.SetTextInterlineSpacing(ts.interlineSpacing)

	fill := imagick.NewPixelWand()
	fill.SetColor(ts.fill)
	dw.SetFillColor(fill)
	fill.Destroy()

	if ts.strokeWidth > 0 {
		stroke := imagick.NewPixelWand()
		stroke.SetColor(ts.strokeColor)
		dw.SetStrokeColor(stroke)
		dw.SetStrokeWidth(ts.strokeWidth)
		stroke.Destroy()
	} else {
		stroke := imagick.NewPixelWand()
		stroke.SetColor("none")
		dw.SetStrokeColor(stroke)
		stroke.Destroy()
	}

	if ts.font != "" {
		if err := dw.SetFont(ts.font); err != nil {
			dw.Destroy()
			return nil, fmt.Errorf("text font %q: %w", ts.font, err)
		}
	}

	return dw, nil
}

func newTextMeasurer() (*textMeasurer, error) {
	scratch := imagick.NewMagickWand()
	bg := imagick.NewPixelWand()
	bg.SetColor("none")
	if err := scratch.NewImage(1, 1, bg); err != nil {
		bg.Destroy()
		scratch.Destroy()
		return nil, fmt.Errorf("text metrics canvas: %w", err)
	}
	bg.Destroy()
	return &textMeasurer{
		scratch: scratch,
		widths:  make(map[string]float64),
	}, nil
}

func (m *textMeasurer) Destroy() {
	if m != nil && m.scratch != nil {
		m.scratch.Destroy()
	}
}

func (m *textMeasurer) Measure(dw *imagick.DrawingWand, text string) (*imagick.FontMetrics, error) {
	metrics := m.scratch.QueryMultilineFontMetrics(dw, text)
	if metrics == nil {
		return nil, fmt.Errorf("text metrics unavailable")
	}
	return metrics, nil
}

func wrapCaptionText(measurer *textMeasurer, dw *imagick.DrawingWand, text string, maxWidth int) string {
	if maxWidth <= 0 {
		return text
	}

	paragraphs := strings.Split(text, "\n")
	lines := make([]string, 0, len(paragraphs))
	for _, paragraph := range paragraphs {
		if paragraph == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, wrapParagraph(measurer, dw, paragraph, maxWidth)...)
	}
	return strings.Join(lines, "\n")
}

func wrapParagraph(measurer *textMeasurer, dw *imagick.DrawingWand, paragraph string, maxWidth int) []string {
	words := strings.Fields(paragraph)
	if len(words) == 0 {
		return []string{""}
	}

	lines := make([]string, 0, len(words))
	current := words[0]
	for _, word := range words[1:] {
		candidate := current + " " + word
		if textWidth(measurer, dw, candidate) <= float64(maxWidth) {
			current = candidate
			continue
		}
		lines = append(lines, current)
		current = word
	}
	lines = append(lines, current)
	return lines
}

func textWidth(measurer *textMeasurer, dw *imagick.DrawingWand, text string) float64 {
	if width, ok := measurer.widths[text]; ok {
		return width
	}
	metrics, err := measurer.Measure(dw, text)
	if err != nil || metrics == nil {
		return math.Inf(1)
	}
	measurer.widths[text] = metrics.TextWidth
	return metrics.TextWidth
}

func textOrigin(gravity string, canvasW, canvasH int, metrics *imagick.FontMetrics) (x, y float64) {
	switch textAlign(gravity) {
	case imagick.ALIGN_CENTER:
		x = float64(canvasW) / 2
	case imagick.ALIGN_RIGHT:
		x = float64(canvasW)
	default:
		x = 0
	}

	textHeight := metrics.TextHeight
	asc := metrics.Ascender
	switch verticalAlign(gravity) {
	case "center":
		y = (float64(canvasH)-textHeight)/2 + asc
	case "bottom":
		y = float64(canvasH) - (textHeight - asc)
	default:
		y = asc
	}
	return
}

func compositeText(canvas, text *imagick.MagickWand, gravity string, xOff, yOff int) error {
	textW := int(text.GetImageWidth())
	textH := int(text.GetImageHeight())

	x, y := gravityAnchor(canvas, gravity, textW, textH)
	x += xOff
	y += yOff
	return canvas.CompositeImage(text, imagick.COMPOSITE_OP_OVER, true, x, y)
}

func compositeTextEffects(base *imagick.MagickWand, ts textSpec) (*imagick.MagickWand, error) {
	result := transparentCloneCanvas(base)
	if hasGlow(ts.glow) {
		glow, err := buildGlowLayer(base, ts.glow)
		if err != nil {
			result.Destroy()
			return nil, fmt.Errorf("text glow: %w", err)
		}
		err = result.CompositeImage(glow, imagick.COMPOSITE_OP_OVER, true, 0, 0)
		glow.Destroy()
		if err != nil {
			result.Destroy()
			return nil, fmt.Errorf("text glow composite: %w", err)
		}
	}
	if hasShadow(ts.shadow) {
		shadow, err := buildShadowLayer(base, ts.shadow)
		if err != nil {
			result.Destroy()
			return nil, fmt.Errorf("text shadow: %w", err)
		}
		err = result.CompositeImage(shadow, imagick.COMPOSITE_OP_OVER, true, 0, 0)
		shadow.Destroy()
		if err != nil {
			result.Destroy()
			return nil, fmt.Errorf("text shadow composite: %w", err)
		}
	}
	if err := result.CompositeImage(base, imagick.COMPOSITE_OP_OVER, true, 0, 0); err != nil {
		result.Destroy()
		return nil, fmt.Errorf("text base composite: %w", err)
	}
	return result, nil
}

func buildGlowLayer(base *imagick.MagickWand, effect textEffectSpec) (*imagick.MagickWand, error) {
	glow := base.Clone()
	pw := imagick.NewPixelWand()
	pw.SetColor(effect.color)
	glow.SetImageBackgroundColor(pw)
	pw.Destroy()

	if err := glow.ShadowImage(effect.opacity*100, effect.blur, 0, 0); err != nil {
		glow.Destroy()
		return nil, fmt.Errorf("ShadowImage: %w", err)
	}

	glowCanvas := transparentCloneCanvas(base)
	_, _, pageX, pageY, _ := glow.GetImagePage()
	if err := glowCanvas.CompositeImage(glow, imagick.COMPOSITE_OP_OVER, true, pageX, pageY); err != nil {
		glow.Destroy()
		glowCanvas.Destroy()
		return nil, fmt.Errorf("glow align: %w", err)
	}
	glow.Destroy()
	return glowCanvas, nil
}

func buildShadowLayer(base *imagick.MagickWand, effect textEffectSpec) (*imagick.MagickWand, error) {
	shadow := base.Clone()
	pw := imagick.NewPixelWand()
	pw.SetColor(effect.color)
	shadow.SetImageBackgroundColor(pw)
	pw.Destroy()

	if err := shadow.ShadowImage(effect.opacity*100, effect.blur, effect.x, effect.y); err != nil {
		shadow.Destroy()
		return nil, fmt.Errorf("ShadowImage: %w", err)
	}

	shadowCanvas := transparentCloneCanvas(base)
	_, _, pageX, pageY, _ := shadow.GetImagePage()
	if err := shadowCanvas.CompositeImage(shadow, imagick.COMPOSITE_OP_OVER, true, pageX, pageY); err != nil {
		shadow.Destroy()
		shadowCanvas.Destroy()
		return nil, fmt.Errorf("shadow align: %w", err)
	}
	shadow.Destroy()
	return shadowCanvas, nil
}

func rotateTransparent(mw *imagick.MagickWand, degrees float64) (*imagick.MagickWand, error) {
	rotated := mw.Clone()
	none := imagick.NewPixelWand()
	none.SetColor("none")
	err := rotated.RotateImage(none, degrees)
	none.Destroy()
	if err != nil {
		rotated.Destroy()
		return nil, fmt.Errorf("text rotate: %w", err)
	}
	return rotated, nil
}

func transparentCloneCanvas(mw *imagick.MagickWand) *imagick.MagickWand {
	canvas := imagick.NewMagickWand()
	bg := imagick.NewPixelWand()
	bg.SetColor("none")
	_ = canvas.NewImage(mw.GetImageWidth(), mw.GetImageHeight(), bg)
	bg.Destroy()
	return canvas
}

func effectPadding(ts textSpec) int {
	pad := 2
	pad = maxInt(pad, effectPad(ts.glow))
	pad = maxInt(pad, effectPad(ts.shadow))
	return pad
}

func effectPad(effect textEffectSpec) int {
	blurPad := int(math.Ceil(effect.blur * 3))
	return blurPad + maxInt(absInt(effect.x), absInt(effect.y)) + 2
}

func hasShadow(effect textEffectSpec) bool {
	return effect.opacity > 0 && (effect.blur > 0 || effect.x != 0 || effect.y != 0)
}

func hasGlow(effect textEffectSpec) bool {
	return effect.opacity > 0 && effect.blur > 0
}

func gravityAnchor(canvas *imagick.MagickWand, gravity string, objW, objH int) (x, y int) {
	canvasW := int(canvas.GetImageWidth())
	canvasH := int(canvas.GetImageHeight())

	switch strings.ToLower(gravity) {
	case "north":
		return (canvasW - objW) / 2, 0
	case "northeast":
		return canvasW - objW, 0
	case "west":
		return 0, (canvasH - objH) / 2
	case "center":
		return (canvasW - objW) / 2, (canvasH - objH) / 2
	case "east":
		return canvasW - objW, (canvasH - objH) / 2
	case "southwest":
		return 0, canvasH - objH
	case "south":
		return (canvasW - objW) / 2, canvasH - objH
	case "southeast":
		return canvasW - objW, canvasH - objH
	default:
		return 0, 0
	}
}

func gravityType(gravity string) imagick.GravityType {
	switch strings.ToLower(gravity) {
	case "north":
		return imagick.GRAVITY_NORTH
	case "northeast":
		return imagick.GRAVITY_NORTH_EAST
	case "west":
		return imagick.GRAVITY_WEST
	case "center":
		return imagick.GRAVITY_CENTER
	case "east":
		return imagick.GRAVITY_EAST
	case "southwest":
		return imagick.GRAVITY_SOUTH_WEST
	case "south":
		return imagick.GRAVITY_SOUTH
	case "southeast":
		return imagick.GRAVITY_SOUTH_EAST
	default:
		return imagick.GRAVITY_NORTH_WEST
	}
}

func textAlign(gravity string) imagick.AlignType {
	switch strings.ToLower(gravity) {
	case "north", "center", "south":
		return imagick.ALIGN_CENTER
	case "northeast", "east", "southeast":
		return imagick.ALIGN_RIGHT
	default:
		return imagick.ALIGN_LEFT
	}
}

func verticalAlign(gravity string) string {
	switch strings.ToLower(gravity) {
	case "west", "center", "east":
		return "center"
	case "southwest", "south", "southeast":
		return "bottom"
	default:
		return "top"
	}
}

func scaleFloat(spec canvas.Spec, v float64) float64 {
	return v * float64(spec.H) / float64(canvas.BaseH)
}

func scaleSignedFloat(spec canvas.Spec, v float64) float64 {
	if v < 0 {
		return -scaleFloat(spec, -v)
	}
	return scaleFloat(spec, v)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
