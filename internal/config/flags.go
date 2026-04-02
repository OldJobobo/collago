package config

import (
	"os"
	"strconv"

	pflag "github.com/spf13/pflag"
)

// CLIConfig holds all resolved configuration from CLI flags and environment variables.
// After ParseFlags, apply ApplySceneFileOverrides to fold in YAML-level values.
type CLIConfig struct {
	SrcDir              string
	OutDir              string
	ScenesFile          string
	OutputResolution    string
	RenderWorkers       int
	BgMode              string
	BgStyle             string
	BgBrightness        float64
	BgSaturation        float64
	BgImageBlur         float64
	BgImageBrightness   float64
	BgImageSaturation   float64
	BgImageVignette     float64
	BgImageWashBlend    string
	BgImageWashOpacity  float64
	MidBrightness       float64
	MidSaturation       float64
	FgBrightness        float64
	FgSaturation        float64
	ShadowStyle         string
	Verbosity           string // verbose | brief | silent
	ValidateOnly        bool
	ProbeRender         bool
	PreviewContactSheet bool

	// Track which path/resolution flags were explicitly set via CLI.
	// Used by ApplySceneFileOverrides to honour CLI > YAML precedence.
	CLISrcDirSet           bool
	CLIOutDirSet           bool
	CLIOutputResolutionSet bool
}

// ParseFlags parses args and applies environment variable fallbacks.
// Precedence for most flags: CLI > env > default.
// For src-dir, out-dir, output-resolution: CLI > YAML > env > default
// (the YAML layer is applied later by ApplySceneFileOverrides).
func ParseFlags(args []string) (*CLIConfig, error) {
	fs := pflag.NewFlagSet("build-collages", pflag.ContinueOnError)

	srcDir := fs.String("src-dir", "", "source image directory")
	outDir := fs.String("out-dir", "", "output directory")
	scenesFile := fs.String("scenes-file", "", "scene definition YAML file")
	outputRes := fs.String("output-resolution", "", "output size preset: hd, qhd, 4k, 6k, uwqhd, uw4k")
	renderWorkers := fs.Int("render-workers", 0, "number of scenes to render concurrently (0 = auto)")
	bgMode := fs.String("bg-mode", "", "background mode: default or random")
	bgStyle := fs.String("bg-style", "", "background style override: default, solid, vertical, diagonal, radial, random")
	bgBrightness := fs.Float64("bg-brightness", 0, "background brightness multiplier")
	bgSaturation := fs.Float64("bg-saturation", 0, "background saturation percentage")
	bgImageBlur := fs.Float64("bg-image-blur", 0, "background image blur sigma")
	bgImageBrightness := fs.Float64("bg-image-brightness", 0, "background image brightness multiplier")
	bgImageSaturation := fs.Float64("bg-image-saturation", 0, "background image saturation percentage")
	bgImageVignette := fs.Float64("bg-image-vignette", 0, "background image vignette strength (0-1)")
	bgImageWashBlend := fs.String("bg-image-wash-blend", "", "background wash blend mode")
	bgImageWashOpacity := fs.Float64("bg-image-wash-opacity", 0, "background wash opacity (0-1)")
	midBrightness := fs.Float64("mid-brightness", 0, "midground brightness multiplier")
	midSaturation := fs.Float64("mid-saturation", 0, "midground saturation percentage")
	fgBrightness := fs.Float64("fg-brightness", 0, "foreground brightness multiplier")
	fgSaturation := fs.Float64("fg-saturation", 0, "foreground saturation percentage")
	shadowStyle := fs.String("shadow-style", "", "panel drop shadow style: soft or hard")
	brief := fs.Bool("brief", false, "brief status output")
	silent := fs.Bool("silent", false, "no status output")
	validateOnly := fs.Bool("validate-only", false, "parse, validate, assign without rendering")
	probeRender := fs.Bool("probe-render", false, "render low-res preview pass")
	previewSheet := fs.Bool("preview-contact-sheet", false, "write thumbnail contact sheet")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	cfg := &CLIConfig{
		ValidateOnly:           *validateOnly,
		ProbeRender:            *probeRender,
		PreviewContactSheet:    *previewSheet,
		CLISrcDirSet:           fs.Changed("src-dir"),
		CLIOutDirSet:           fs.Changed("out-dir"),
		CLIOutputResolutionSet: fs.Changed("output-resolution"),
	}

	// --silent takes precedence over --brief.
	switch {
	case *silent:
		cfg.Verbosity = "silent"
	case *brief:
		cfg.Verbosity = "brief"
	default:
		cfg.Verbosity = envStr("VERBOSITY", "verbose")
	}

	applyStr(&cfg.SrcDir, *srcDir, fs.Changed("src-dir"), "SRC_DIR", "")
	applyStr(&cfg.OutDir, *outDir, fs.Changed("out-dir"), "OUT_DIR", "")
	applyStr(&cfg.ScenesFile, *scenesFile, fs.Changed("scenes-file"), "SCENES_FILE", "")
	applyStr(&cfg.OutputResolution, *outputRes, fs.Changed("output-resolution"), "OUTPUT_RESOLUTION", "4k")
	applyStr(&cfg.BgMode, *bgMode, fs.Changed("bg-mode"), "BG_MODE", "default")
	applyStr(&cfg.BgStyle, *bgStyle, fs.Changed("bg-style"), "BG_STYLE", "default")
	applyStr(&cfg.BgImageWashBlend, *bgImageWashBlend, fs.Changed("bg-image-wash-blend"), "BG_IMAGE_WASH_BLEND", "over")
	applyStr(&cfg.ShadowStyle, *shadowStyle, fs.Changed("shadow-style"), "SHADOW_STYLE", "soft")

	applyF64(&cfg.BgBrightness, *bgBrightness, fs.Changed("bg-brightness"), "BG_BRIGHTNESS", 0.82)
	applyF64(&cfg.BgSaturation, *bgSaturation, fs.Changed("bg-saturation"), "BG_SATURATION", 75)
	applyF64(&cfg.BgImageBlur, *bgImageBlur, fs.Changed("bg-image-blur"), "BG_IMAGE_BLUR", 0)
	applyF64(&cfg.BgImageBrightness, *bgImageBrightness, fs.Changed("bg-image-brightness"), "BG_IMAGE_BRIGHTNESS", 1.0)
	applyF64(&cfg.BgImageSaturation, *bgImageSaturation, fs.Changed("bg-image-saturation"), "BG_IMAGE_SATURATION", 100)
	applyF64(&cfg.BgImageVignette, *bgImageVignette, fs.Changed("bg-image-vignette"), "BG_IMAGE_VIGNETTE", 0)
	applyF64(&cfg.BgImageWashOpacity, *bgImageWashOpacity, fs.Changed("bg-image-wash-opacity"), "BG_IMAGE_WASH_OPACITY", 0)
	applyF64(&cfg.MidBrightness, *midBrightness, fs.Changed("mid-brightness"), "MID_BRIGHTNESS", 0.82)
	applyF64(&cfg.MidSaturation, *midSaturation, fs.Changed("mid-saturation"), "MID_SATURATION", 75)
	applyF64(&cfg.FgBrightness, *fgBrightness, fs.Changed("fg-brightness"), "FG_BRIGHTNESS", 1.0)
	applyF64(&cfg.FgSaturation, *fgSaturation, fs.Changed("fg-saturation"), "FG_SATURATION", 100)
	applyInt(&cfg.RenderWorkers, *renderWorkers, fs.Changed("render-workers"), "RENDER_WORKERS", 0)

	return cfg, nil
}

func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func applyStr(dst *string, cliVal string, cliSet bool, envKey, defaultVal string) {
	if cliSet {
		*dst = cliVal
		return
	}
	if v := os.Getenv(envKey); v != "" {
		*dst = v
		return
	}
	*dst = defaultVal
}

func applyF64(dst *float64, cliVal float64, cliSet bool, envKey string, defaultVal float64) {
	if cliSet {
		*dst = cliVal
		return
	}
	if v := os.Getenv(envKey); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			*dst = f
			return
		}
	}
	*dst = defaultVal
}

func applyInt(dst *int, cliVal int, cliSet bool, envKey string, defaultVal int) {
	if cliSet {
		*dst = cliVal
		return
	}
	if v := os.Getenv(envKey); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			*dst = n
			return
		}
	}
	*dst = defaultVal
}
