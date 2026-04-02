package render

import (
	"collago/internal/allocate"
	"collago/internal/canvas"
	"collago/internal/config"

	"gopkg.in/gographics/imagick.v3/imagick"
)

// rgbChannels is the channel mask that matches bash's "-channel RGB ... +channel".
const rgbChannels = imagick.CHANNEL_RED | imagick.CHANNEL_GREEN | imagick.CHANNEL_BLUE

// frameColor is the panel border colour, matching bash's frame="#dfc0b0".
const frameColor = "#dfc0b0"

// RenderConfig holds everything needed to render scenes. It is populated
// from the resolved CLIConfig in main and passed to ComposeScene per goroutine.
type RenderConfig struct {
	Spec          canvas.Spec
	Treatments    map[string]config.Treatment
	SrcDir        string
	OutDir        string
	Cache         *renderCache
	ShadowStyle   string // global default: "soft" | "hard"
	BgBrightness  float64
	BgSaturation  float64
	MidBrightness float64
	MidSaturation float64
	FgBrightness  float64
	FgSaturation  float64
}

// NewRenderConfig builds a RenderConfig from a resolved CLIConfig.
func NewRenderConfig(cfg *config.CLIConfig, sf *config.SceneFile, spec canvas.Spec) *RenderConfig {
	return &RenderConfig{
		Spec:          spec,
		Treatments:    sf.Treatments,
		SrcDir:        cfg.SrcDir,
		OutDir:        cfg.OutDir,
		Cache:         newRenderCache(),
		ShadowStyle:   cfg.ShadowStyle,
		BgBrightness:  cfg.BgBrightness,
		BgSaturation:  cfg.BgSaturation,
		MidBrightness: cfg.MidBrightness,
		MidSaturation: cfg.MidSaturation,
		FgBrightness:  cfg.FgBrightness,
		FgSaturation:  cfg.FgSaturation,
	}
}

func (rc *RenderConfig) Destroy() {
	if rc != nil && rc.Cache != nil {
		rc.Cache.Destroy()
	}
}

// SceneAssignment is an alias to keep render imports clean.
type SceneAssignment = allocate.SceneAssignment

// effectiveShadow returns the shadow style for a scene:
// the scene's own setting takes priority over the global default.
func effectiveShadow(sceneShadow, globalShadow string) string {
	if sceneShadow != "" {
		return sceneShadow
	}
	return globalShadow
}

// treatmentBrightSat resolves brightness and saturation for a layer by
// walking the fallback chain: slot key → scene key → global defaults.
// Matches bash's first_nonempty(slot_value, scene_value, global_value).
func treatmentBrightSat(
	treatments map[string]config.Treatment,
	slotKey, sceneKey string,
	globalB, globalS float64,
) (brightness, saturation float64) {
	if slotKey != "" {
		if t, ok := treatments[slotKey]; ok {
			return t.Brightness, t.Saturation
		}
	}
	if sceneKey != "" {
		if t, ok := treatments[sceneKey]; ok {
			return t.Brightness, t.Saturation
		}
	}
	return globalB, globalS
}

// safeXY clamps a desired panel position to keep the panel on-canvas.
// Uses post-rotation panel dimensions, matching bash's safe_xy.
func safeXY(panelW, panelH, wantX, wantY int, spec canvas.Spec) (x, y int) {
	margin := spec.Margin()
	x = clamp(wantX, margin, spec.W-margin-panelW)
	y = clamp(wantY, margin, spec.H-margin-panelH)
	return
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// evalRGB applies EvaluateImage scoped to the RGB channels only.
// Matches bash's "-channel RGB -evaluate <op> <value> +channel".
func evalRGB(mw *imagick.MagickWand, op imagick.EvaluateOperator, value float64) error {
	old := mw.SetImageChannelMask(rgbChannels)
	err := mw.EvaluateImage(op, value)
	mw.SetImageChannelMask(old)
	return err
}

// evalAlpha applies EvaluateImage scoped to the alpha channel only.
// Matches bash's "-channel A -evaluate <op> <value> +channel".
func evalAlpha(mw *imagick.MagickWand, op imagick.EvaluateOperator, value float64) error {
	old := mw.SetImageChannelMask(imagick.CHANNEL_ALPHA)
	err := mw.EvaluateImage(op, value)
	mw.SetImageChannelMask(old)
	return err
}
