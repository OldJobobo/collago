package validate

import (
	"fmt"
	"strings"

	"collago/internal/canvas"
	"collago/internal/config"
	"collago/internal/log"
)

// Settings validates all CLI configuration values before any rendering begins.
func Settings(cfg *config.CLIConfig, sf *config.SceneFile) error {
	switch cfg.BgMode {
	case "default", "random":
	default:
		return fmt.Errorf("invalid --bg-mode: %s", cfg.BgMode)
	}

	switch cfg.BgStyle {
	case "default", "solid", "vertical", "diagonal", "radial", "random":
	default:
		return fmt.Errorf("invalid --bg-style: %s", cfg.BgStyle)
	}

	switch cfg.ShadowStyle {
	case "soft", "hard":
	default:
		return fmt.Errorf("invalid --shadow-style: %s", cfg.ShadowStyle)
	}

	switch cfg.Verbosity {
	case "verbose", "brief", "silent":
	default:
		return fmt.Errorf("invalid verbosity: %s", cfg.Verbosity)
	}

	if err := outputResolution(cfg.OutputResolution, "--output-resolution"); err != nil {
		return err
	}
	if cfg.RenderWorkers < 0 {
		return fmt.Errorf("invalid --render-workers: %d", cfg.RenderWorkers)
	}
	if sf.OutputResolution != "" {
		if err := outputResolution(sf.OutputResolution, "scene file output_resolution"); err != nil {
			return err
		}
	}

	if err := nonnegFloat(cfg.BgImageBlur, "--bg-image-blur"); err != nil {
		return err
	}
	if err := nonnegFloat(cfg.BgImageBrightness, "--bg-image-brightness"); err != nil {
		return err
	}
	if err := nonnegFloat(cfg.BgImageSaturation, "--bg-image-saturation"); err != nil {
		return err
	}
	if err := floatRange(cfg.BgImageVignette, 0, 1, "--bg-image-vignette"); err != nil {
		return err
	}
	if err := washBlend(cfg.BgImageWashBlend, "--bg-image-wash-blend"); err != nil {
		return err
	}
	if err := floatRange(cfg.BgImageWashOpacity, 0, 1, "--bg-image-wash-opacity"); err != nil {
		return err
	}

	// Per-scene bg_image validation.
	for i := range sf.Scenes {
		sc := &sf.Scenes[i]
		if sc.BgImage == nil {
			continue
		}
		bg := sc.BgImage
		name := sc.Name
		if bg.Source == "" {
			return fmt.Errorf("bg_image.source is required when bg_image is set for %s", name)
		}
		if bg.Fit != "" {
			switch bg.Fit {
			case "fill", "fit", "stretch":
			default:
				return fmt.Errorf("invalid bg_image.fit for %s: %s", name, bg.Fit)
			}
		}
		if bg.Blur != 0 {
			if err := nonnegFloat(bg.Blur, fmt.Sprintf("bg_image.blur for %s", name)); err != nil {
				return err
			}
		}
		if bg.Brightness != nil {
			if err := nonnegFloat(*bg.Brightness, fmt.Sprintf("bg_image.brightness for %s", name)); err != nil {
				return err
			}
		}
		if bg.Saturation != nil {
			if err := nonnegFloat(*bg.Saturation, fmt.Sprintf("bg_image.saturation for %s", name)); err != nil {
				return err
			}
		}
		if bg.ColorizeAmount != nil {
			if err := floatRange(*bg.ColorizeAmount, 0, 100, fmt.Sprintf("bg_image.colorize_amount for %s", name)); err != nil {
				return err
			}
		}
		if bg.Vignette != 0 {
			if err := floatRange(bg.Vignette, 0, 1, fmt.Sprintf("bg_image.vignette for %s", name)); err != nil {
				return err
			}
		}
		if bg.WashBlend != "" {
			if err := washBlend(bg.WashBlend, fmt.Sprintf("bg_image.wash_blend for %s", name)); err != nil {
				return err
			}
		}
		if bg.WashOpacity != 0 {
			if err := floatRange(bg.WashOpacity, 0, 1, fmt.Sprintf("bg_image.wash_opacity for %s", name)); err != nil {
				return err
			}
		}
	}

	return nil
}

// Scenes validates all scene definitions: names, layouts, backgrounds,
// treatment keys, slot counts, and per-slot/text-layer fields.
func Scenes(sf *config.SceneFile) error {
	if len(sf.Scenes) == 0 {
		return fmt.Errorf("no scenes defined")
	}

	seen := make(map[string]bool, len(sf.Scenes))
	for i := range sf.Scenes {
		sc := &sf.Scenes[i]

		if sc.Name == "" {
			return fmt.Errorf("scene at index %d is missing name", i)
		}
		if seen[sc.Name] {
			return fmt.Errorf("duplicate scene name: %s", sc.Name)
		}
		seen[sc.Name] = true

		if sc.Layout == "" {
			return fmt.Errorf("scene %s is missing layout", sc.Name)
		}

		switch sc.Background.Style {
		case "solid", "vertical", "diagonal", "radial":
		default:
			return fmt.Errorf("invalid background style for %s: %s", sc.Name, sc.Background.Style)
		}
		if sc.Background.ColorA == "" || sc.Background.ColorB == "" {
			return fmt.Errorf("scene %s must define both background colors", sc.Name)
		}

		switch sc.Shadow {
		case "", "soft", "hard":
		default:
			return fmt.Errorf("invalid shadow style for %s: %s", sc.Name, sc.Shadow)
		}

		if sf.Treatments != nil {
			if sc.Treatment != nil {
				if err := treatmentKey(sf.Treatments, sc.Treatment.BG, sc.Name+" treatment.bg"); err != nil {
					return err
				}
				if err := treatmentKey(sf.Treatments, sc.Treatment.Mid, sc.Name+" treatment.mid"); err != nil {
					return err
				}
				if err := treatmentKey(sf.Treatments, sc.Treatment.FG, sc.Name+" treatment.fg"); err != nil {
					return err
				}
			}
		}

		if len(sc.HeroSlots) == 0 {
			return fmt.Errorf("scene %s must define at least one hero slot", sc.Name)
		}
		if len(sc.MidSlots) == 0 {
			return fmt.Errorf("scene %s must define at least one mid slot", sc.Name)
		}

		if err := slotBlock(sf.Treatments, sc.HeroSlots, sc.Name, "hero"); err != nil {
			return err
		}
		if err := slotBlock(sf.Treatments, sc.MidSlots, sc.Name, "mid"); err != nil {
			return err
		}
		if err := textLayerBlock(sc.TextLayers, sc.Name); err != nil {
			return err
		}
	}
	return nil
}

func slotBlock(treatments map[string]config.Treatment, slots []config.Slot, sceneName, layer string) error {
	label := sceneName + " " + layer + "_slots"
	for i, sl := range slots {
		if sl.W <= 0 {
			return fmt.Errorf("invalid %s[%d] width: %d", label, i, sl.W)
		}
		if sl.H <= 0 {
			return fmt.Errorf("invalid %s[%d] height: %d", label, i, sl.H)
		}
		// rotate, x, y are signed numbers; no range constraint.
		if sl.TreatmentKey != "" {
			if err := treatmentKey(treatments, sl.TreatmentKey, fmt.Sprintf("%s[%d]", label, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

func textLayerBlock(layers []config.TextLayer, sceneName string) error {
	label := sceneName + " text_layers"
	for i, tl := range layers {
		ref := fmt.Sprintf("%s[%d]", label, i)
		if tl.Text == "" && tl.TextFile == "" {
			return fmt.Errorf("%s must define non-empty text or text_file", ref)
		}
		if tl.Text != "" && tl.TextFile != "" {
			return fmt.Errorf("%s cannot define both text and text_file", ref)
		}
		if tl.TextFile != "" {
			if strings.TrimSpace(tl.TextFile) == "" {
				return fmt.Errorf("%s.text_file must be non-empty", ref)
			}
		}
		if tl.Text != "" && strings.TrimSpace(tl.Text) == "" {
			return fmt.Errorf("%s must define non-empty text", ref)
		}
		switch tl.Mode {
		case "", "label", "caption", "pre":
		default:
			return fmt.Errorf("invalid %s.mode: %s", ref, tl.Mode)
		}
		switch strings.ToLower(tl.Gravity) {
		case "", "northwest", "north", "northeast", "west", "center",
			"east", "southwest", "south", "southeast":
		default:
			return fmt.Errorf("invalid %s.gravity: %s", ref, tl.Gravity)
		}
		if tl.StrokeWidth < 0 {
			return fmt.Errorf("invalid %s.stroke_width: %g", ref, tl.StrokeWidth)
		}
		if tl.PointSize < 0 {
			return fmt.Errorf("invalid %s.point_size: %d", ref, tl.PointSize)
		}
		if tl.Opacity != 0 {
			if err := floatRange(tl.Opacity, 0, 1, ref+".opacity"); err != nil {
				return err
			}
		}
		if tl.ShadowOpacity != 0 {
			if err := floatRange(tl.ShadowOpacity, 0, 1, ref+".shadow_opacity"); err != nil {
				return err
			}
		}
		if tl.GlowOpacity != 0 {
			if err := floatRange(tl.GlowOpacity, 0, 1, ref+".glow_opacity"); err != nil {
				return err
			}
		}
		if tl.ShadowBlur < 0 {
			return fmt.Errorf("invalid %s.shadow_blur: %g", ref, tl.ShadowBlur)
		}
		if tl.GlowBlur < 0 {
			return fmt.Errorf("invalid %s.glow_blur: %g", ref, tl.GlowBlur)
		}
		if tl.Width < 0 {
			return fmt.Errorf("invalid %s.width: %d", ref, tl.Width)
		}
		if tl.Height < 0 {
			return fmt.Errorf("invalid %s.height: %d", ref, tl.Height)
		}
		if (tl.Mode == "caption" || tl.Mode == "pre") && tl.Width == 0 {
			return fmt.Errorf("%s.width is required when mode=caption", ref)
		}
	}
	return nil
}

// DeclaredImages validates declared hero/mid images against the known source pool.
func DeclaredImages(sf *config.SceneFile, sources map[string]bool) error {
	for i := range sf.Scenes {
		sc := &sf.Scenes[i]
		heroSlots := len(sc.HeroSlots)
		midSlots := len(sc.MidSlots)

		if len(sc.HeroImages) > heroSlots {
			return fmt.Errorf("declared hero_images exceed hero slots for %s", sc.Name)
		}
		if len(sc.MidImages) > midSlots {
			return fmt.Errorf("declared mid_images exceed mid slots for %s", sc.Name)
		}

		seenHero := make(map[string]bool)
		for _, img := range sc.HeroImages {
			if !sources[img] {
				return fmt.Errorf("declared hero image not found for %s: %s", sc.Name, img)
			}
			if seenHero[img] {
				return fmt.Errorf("duplicate declared hero image in %s: %s", sc.Name, img)
			}
			seenHero[img] = true
		}

		seenMid := make(map[string]bool)
		for _, img := range sc.MidImages {
			if !sources[img] {
				return fmt.Errorf("declared mid image not found for %s: %s", sc.Name, img)
			}
			if seenMid[img] {
				return fmt.Errorf("duplicate declared mid image in %s: %s", sc.Name, img)
			}
			seenMid[img] = true
		}

		for _, img := range sc.HeroImages {
			if seenMid[img] {
				return fmt.Errorf("declared mid_images overlap declared hero_images in %s: %s", sc.Name, img)
			}
		}

		if sc.BgImage != nil && sc.BgImage.Source != "" {
			if !sources[sc.BgImage.Source] {
				return fmt.Errorf("declared bg_image source not found for %s: %s", sc.Name, sc.BgImage.Source)
			}
		}
	}
	return nil
}

// Assignments validates that every scene has the correct number of assigned
// sources, that hero sets are unique across scenes, and that there is no
// hero/mid overlap within a scene.
func Assignments(sf *config.SceneFile, heroAssigned, midAssigned [][]string) error {
	seenSig := make(map[string]string)

	for i := range sf.Scenes {
		sc := &sf.Scenes[i]
		heroes := heroAssigned[i]
		mids := midAssigned[i]

		if len(heroes) != len(sc.HeroSlots) {
			return fmt.Errorf("expected %d heroes for %s, found %d", len(sc.HeroSlots), sc.Name, len(heroes))
		}
		if len(mids) != len(sc.MidSlots) {
			return fmt.Errorf("expected %d midgrounds for %s, found %d", len(sc.MidSlots), sc.Name, len(mids))
		}

		sig := strings.Join(heroes, "|")
		if other, ok := seenSig[sig]; ok {
			return fmt.Errorf("duplicate hero set between %s and %s", sc.Name, other)
		}
		seenSig[sig] = sc.Name

		midSet := make(map[string]bool, len(mids))
		for _, m := range mids {
			midSet[m] = true
		}
		for _, h := range heroes {
			if midSet[h] {
				return fmt.Errorf("midground uses hero source %s in %s", h, sc.Name)
			}
		}
	}
	return nil
}

// CheckGeometries verifies that slot positions and sizes fit within the canvas.
// Issues are warnings, not errors. Returns the number of warnings emitted.
func CheckGeometries(sf *config.SceneFile, spec canvas.Spec, l *log.Logger) int {
	margin := spec.Margin()
	count := 0

	for i := range sf.Scenes {
		sc := &sf.Scenes[i]
		count += checkSlotGeometries(sc.HeroSlots, sc.Name, "hero", spec, margin, l)
		count += checkSlotGeometries(sc.MidSlots, sc.Name, "mid", spec, margin, l)
	}
	return count
}

func checkSlotGeometries(slots []config.Slot, sceneName, layer string, spec canvas.Spec, margin int, l *log.Logger) int {
	label := layer + "_slots"
	count := 0
	for i, sl := range slots {
		sw := spec.ScaleSize(sl.W)
		sh := spec.ScaleSize(sl.H)
		sx := spec.ScalePos(sl.X, 'x')
		sy := spec.ScalePos(sl.Y, 'y')

		if sx < 0 || sy < 0 || sx+sw > spec.W || sy+sh > spec.H {
			l.LogWarn(fmt.Sprintf("scene %s %s[%d] extends beyond the canvas before clamping: x=%d y=%d w=%d h=%d",
				sceneName, label, i, sx, sy, sw, sh))
			count++
		}
		if sw < margin*2 || sh < margin*2 {
			l.LogWarn(fmt.Sprintf("scene %s %s[%d] is very small at target resolution: %dx%d",
				sceneName, label, i, sw, sh))
			count++
		}
	}
	return count
}

// --- helpers ---

func outputResolution(value, label string) error {
	switch value {
	case "hd", "qhd", "4k", "6k", "uwqhd", "uw4k":
		return nil
	}
	return fmt.Errorf("invalid %s: %s", label, value)
}

func nonnegFloat(value float64, label string) error {
	if value < 0 {
		return fmt.Errorf("invalid %s: %g (must be >= 0)", label, value)
	}
	return nil
}

func floatRange(value, min, max float64, label string) error {
	if value < min || value > max {
		return fmt.Errorf("invalid %s: %g (must be %g–%g)", label, value, min, max)
	}
	return nil
}

func washBlend(value, label string) error {
	switch value {
	case "over", "multiply", "overlay", "soft-light", "screen", "hard-light":
		return nil
	}
	return fmt.Errorf("invalid %s: %s", label, value)
}

func treatmentKey(treatments map[string]config.Treatment, key, label string) error {
	if key == "" {
		return nil
	}
	if _, ok := treatments[key]; !ok {
		return fmt.Errorf("unknown treatment key for %s: %s", label, key)
	}
	return nil
}
