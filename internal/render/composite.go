package render

import (
	"fmt"
	"path/filepath"

	"collago/internal/config"

	"gopkg.in/gographics/imagick.v3/imagick"
)

const hardShadowOffset = 6

// ComposeScene renders one scene to an output JPEG.
// Phase 2 implements gradient background + panels + hard shadow.
// Soft shadow (baked into panels) is added in Phase 3.
func ComposeScene(rc *RenderConfig, sc *config.Scene, sa SceneAssignment) error {
	shadowStyle := effectiveShadow(sc.Shadow, rc.ShadowStyle)

	var bgSceneKey, midSceneKey, fgSceneKey string
	if sc.Treatment != nil {
		bgSceneKey = sc.Treatment.BG
		midSceneKey = sc.Treatment.Mid
		fgSceneKey = sc.Treatment.FG
	}

	bgBrightness, bgSaturation := treatmentBrightSat(rc.Treatments, "", bgSceneKey, rc.BgBrightness, rc.BgSaturation)

	canvas, err := BuildBackground(rc.Spec, sc.Background.Style, sc.Background.ColorA, sc.Background.ColorB, bgBrightness, bgSaturation, sc.BgImage, rc.SrcDir)
	if err != nil {
		return fmt.Errorf("scene %s BuildBackground: %w", sc.Name, err)
	}
	defer canvas.Destroy()

	// Mid panels (rendered beneath hero panels).
	for i, sl := range sc.MidSlots {
		source := filepath.Join(rc.SrcDir, sa.MidImages[i])
		brightness, saturation := treatmentBrightSat(rc.Treatments, sl.TreatmentKey, midSceneKey, rc.MidBrightness, rc.MidSaturation)
		scaledW := rc.Spec.ScaleSize(sl.W)
		scaledH := rc.Spec.ScaleSize(sl.H)
		scaledX := rc.Spec.ScalePos(sl.X, 'x')
		scaledY := rc.Spec.ScalePos(sl.Y, 'y')

		panel, err := BuildPanel("mid", shadowStyle, source, scaledW, scaledH, sl.Rotate, brightness, saturation)
		if err != nil {
			return fmt.Errorf("scene %s mid[%d]: %w", sc.Name, i, err)
		}
		panelW := int(panel.GetImageWidth())
		panelH := int(panel.GetImageHeight())
		x, y := safeXY(panelW, panelH, scaledX, scaledY, rc.Spec)
		err = compositePanel(canvas, panel, shadowStyle, "mid", x, y)
		panel.Destroy()
		if err != nil {
			return fmt.Errorf("scene %s mid[%d] composite: %w", sc.Name, i, err)
		}
	}

	// Hero panels (rendered on top of mid panels).
	for i, sl := range sc.HeroSlots {
		source := filepath.Join(rc.SrcDir, sa.HeroImages[i])
		brightness, saturation := treatmentBrightSat(rc.Treatments, sl.TreatmentKey, fgSceneKey, rc.FgBrightness, rc.FgSaturation)
		scaledW := rc.Spec.ScaleSize(sl.W)
		scaledH := rc.Spec.ScaleSize(sl.H)
		scaledX := rc.Spec.ScalePos(sl.X, 'x')
		scaledY := rc.Spec.ScalePos(sl.Y, 'y')

		panel, err := BuildPanel("hero", shadowStyle, source, scaledW, scaledH, sl.Rotate, brightness, saturation)
		if err != nil {
			return fmt.Errorf("scene %s hero[%d]: %w", sc.Name, i, err)
		}
		panelW := int(panel.GetImageWidth())
		panelH := int(panel.GetImageHeight())
		x, y := safeXY(panelW, panelH, scaledX, scaledY, rc.Spec)
		err = compositePanel(canvas, panel, shadowStyle, "hero", x, y)
		panel.Destroy()
		if err != nil {
			return fmt.Errorf("scene %s hero[%d] composite: %w", sc.Name, i, err)
		}
	}

	// Write output JPEG.
	outPath := filepath.Join(rc.OutDir, sc.Name+".jpg")
	if err := canvas.SetImageCompressionQuality(uint(rc.Quality)); err != nil {
		return fmt.Errorf("scene %s SetQuality: %w", sc.Name, err)
	}
	if err := canvas.WriteImage(outPath); err != nil {
		return fmt.Errorf("scene %s WriteImage: %w", sc.Name, err)
	}
	return nil
}

// compositePanel composites a panel (and its hard shadow, if applicable) onto canvas.
// Matches bash's hard-shadow composite_args block.
func compositePanel(canvas, panel *imagick.MagickWand, shadowStyle, layer string, x, y int) error {
	if shadowStyle == "hard" {
		shadow := panel.Clone()

		// Turn all RGB to black, preserving alpha:
		// matches bash's -fill "#000000" -colorize 100
		if err := evalRGB(shadow, imagick.EVAL_OP_MULTIPLY, 0); err != nil {
			shadow.Destroy()
			return fmt.Errorf("shadow evalRGB: %w", err)
		}

		// Scale alpha: mid=0.46, hero=0.62
		// matches bash's -channel A -evaluate multiply 0.46/0.62 +channel
		alphaScale := 0.46
		if layer == "hero" {
			alphaScale = 0.62
		}
		if err := evalAlpha(shadow, imagick.EVAL_OP_MULTIPLY, alphaScale); err != nil {
			shadow.Destroy()
			return fmt.Errorf("shadow evalAlpha: %w", err)
		}

		err := canvas.CompositeImage(shadow, imagick.COMPOSITE_OP_OVER, true,
			x+hardShadowOffset, y+hardShadowOffset)
		shadow.Destroy()
		if err != nil {
			return fmt.Errorf("shadow composite: %w", err)
		}
	}

	return canvas.CompositeImage(panel, imagick.COMPOSITE_OP_OVER, true, x, y)
}
