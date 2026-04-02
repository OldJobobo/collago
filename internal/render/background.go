package render

import (
	"fmt"
	"path/filepath"

	"collago/internal/canvas"
	"collago/internal/config"

	"gopkg.in/gographics/imagick.v3/imagick"
)

const backgroundDitherOpacity = 0.035

// BuildBackground creates the background layer: a gradient, optionally with a
// bg_image blended over it. Derived backgrounds are cached for repeated scenes.
// The returned wand is owned by the caller and must be Destroy()ed.
func BuildBackground(cache *renderCache, spec canvas.Spec, style, colorA, colorB string, brightness, saturation float64,
	bgImage *config.BgImage, srcDir string,
) (*imagick.MagickWand, error) {
	bgKey := backgroundCacheKey(spec, style, colorA, colorB, brightness, saturation, bgImage, srcDir)
	if cache != nil {
		if bg, ok := cache.CloneBackground(bgKey); ok {
			return bg, nil
		}
		if err := cache.Once(bgKey, func() error {
			if cached, ok := cache.CloneBackground(bgKey); ok {
				cached.Destroy()
				return nil
			}
			bg, err := buildBackgroundUncached(cache, spec, style, colorA, colorB, brightness, saturation, bgImage, srcDir)
			if err != nil {
				return err
			}
			cache.StoreBackground(bgKey, bg)
			bg.Destroy()
			return nil
		}); err != nil {
			return nil, err
		}
		if bg, ok := cache.CloneBackground(bgKey); ok {
			return bg, nil
		}
		return nil, fmt.Errorf("background missing from cache: %s", bgKey)
	}
	return buildBackgroundUncached(cache, spec, style, colorA, colorB, brightness, saturation, bgImage, srcDir)
}

func buildBackgroundUncached(cache *renderCache, spec canvas.Spec, style, colorA, colorB string, brightness, saturation float64,
	bgImage *config.BgImage, srcDir string,
) (*imagick.MagickWand, error) {
	gradient, err := buildGradient(cache, spec, style, colorA, colorB, brightness, saturation)
	if err != nil {
		return nil, err
	}

	if bgImage == nil {
		if err := applyBackgroundDither(gradient); err != nil {
			gradient.Destroy()
			return nil, err
		}
		return gradient, nil
	}

	// Early-exit: wash_blend=over at opacity 1.0 → gradient fully covers image.
	if (bgImage.WashBlend == "" || bgImage.WashBlend == "over") && bgImage.WashOpacity >= 1.0 {
		if err := applyBackgroundDither(gradient); err != nil {
			gradient.Destroy()
			return nil, err
		}
		return gradient, nil
	}

	// Load and process bg image.
	imgPath := filepath.Join(srcDir, bgImage.Source)
	bgImg, err := buildBgImage(cache, spec, bgImage, imgPath)
	if err != nil {
		gradient.Destroy()
		return nil, err
	}

	// If wash_opacity is 0, return bg image as-is (no gradient blend).
	if bgImage.WashOpacity <= 0 {
		gradient.Destroy()
		if err := applyBackgroundDither(bgImg); err != nil {
			bgImg.Destroy()
			return nil, err
		}
		return bgImg, nil
	}

	// Blend gradient over/into bg image.
	if err := blendGradient(bgImg, gradient, bgImage); err != nil {
		bgImg.Destroy()
		gradient.Destroy()
		return nil, err
	}
	gradient.Destroy()
	if err := applyBackgroundDither(bgImg); err != nil {
		bgImg.Destroy()
		return nil, err
	}
	return bgImg, nil
}

// buildGradient creates a gradient canvas and applies bg brightness/saturation.
func buildGradient(cache *renderCache, spec canvas.Spec, style, colorA, colorB string, brightness, saturation float64) (*imagick.MagickWand, error) {
	gradientKey := imageKey("gradient", spec.W, spec.H, style, colorA, colorB,
		fmt.Sprintf("%.4f", brightness), fmt.Sprintf("%.4f", saturation))
	if cache != nil {
		if gradient, ok := cache.CloneGradient(gradientKey); ok {
			return gradient, nil
		}
		if err := cache.Once(gradientKey, func() error {
			if cached, ok := cache.CloneGradient(gradientKey); ok {
				cached.Destroy()
				return nil
			}
			gradient, err := buildGradientUncached(spec, style, colorA, colorB, brightness, saturation)
			if err != nil {
				return err
			}
			cache.StoreGradient(gradientKey, gradient)
			gradient.Destroy()
			return nil
		}); err != nil {
			return nil, err
		}
		if gradient, ok := cache.CloneGradient(gradientKey); ok {
			return gradient, nil
		}
		return nil, fmt.Errorf("gradient missing from cache: %s", gradientKey)
	}
	return buildGradientUncached(spec, style, colorA, colorB, brightness, saturation)
}

func buildGradientUncached(spec canvas.Spec, style, colorA, colorB string, brightness, saturation float64) (*imagick.MagickWand, error) {
	mw := imagick.NewMagickWand()

	switch style {
	case "solid":
		if err := buildSolid(mw, spec, colorA); err != nil {
			mw.Destroy()
			return nil, err
		}
	case "vertical":
		if err := buildSparseGradient(mw, spec, 0, 0, colorA, 0, float64(spec.H), colorB); err != nil {
			mw.Destroy()
			return nil, err
		}
	case "diagonal":
		if err := buildSparseGradient(mw, spec, 0, 0, colorA, float64(spec.W), float64(spec.H), colorB); err != nil {
			mw.Destroy()
			return nil, err
		}
	case "radial":
		if err := mw.SetSize(uint(spec.W), uint(spec.H)); err != nil {
			mw.Destroy()
			return nil, fmt.Errorf("radial SetSize: %w", err)
		}
		if err := mw.ReadImage(fmt.Sprintf("radial-gradient:%s-%s", colorA, colorB)); err != nil {
			mw.Destroy()
			return nil, fmt.Errorf("radial ReadImage: %w", err)
		}
	default:
		mw.Destroy()
		return nil, fmt.Errorf("unknown background style: %s", style)
	}

	if err := evalRGB(mw, imagick.EVAL_OP_MULTIPLY, brightness); err != nil {
		mw.Destroy()
		return nil, fmt.Errorf("gradient brightness: %w", err)
	}
	if err := mw.ModulateImage(100, saturation, 100); err != nil {
		mw.Destroy()
		return nil, fmt.Errorf("gradient saturation: %w", err)
	}
	return mw, nil
}

// buildBgImage loads, resizes, blurs, grades, colorizes, and vignettes the bg image.
// Matches bash's append_bg_fit_ops + blur/brightness/saturation/colorize/vignette pipeline.
func buildBgImage(cache *renderCache, spec canvas.Spec, bi *config.BgImage, imgPath string) (*imagick.MagickWand, error) {
	mw, err := loadSourceImage(cache, imgPath)
	if err != nil {
		return nil, err
	}
	mw.SetFirstIterator()

	srcW := int(mw.GetImageWidth())
	srcH := int(mw.GetImageHeight())

	// Fit.
	fit := bi.Fit
	if fit == "" {
		fit = "fill"
	}
	switch fit {
	case "fill":
		// -resize WxH^ -gravity center -extent WxH
		if err := fillResize(mw, srcW, srcH, spec.W, spec.H); err != nil {
			mw.Destroy()
			return nil, fmt.Errorf("bg fill: %w", err)
		}
	case "fit":
		// -resize WxH  then center on black canvas
		if err := fitResize(mw, srcW, srcH, spec.W, spec.H); err != nil {
			mw.Destroy()
			return nil, fmt.Errorf("bg fitResize: %w", err)
		}
		resW := int(mw.GetImageWidth())
		resH := int(mw.GetImageHeight())
		if resW != spec.W || resH != spec.H {
			// Center on a black canvas.
			pw := imagick.NewPixelWand()
			pw.SetColor("black")
			canvas := imagick.NewMagickWand()
			canvas.NewImage(uint(spec.W), uint(spec.H), pw)
			pw.Destroy()
			offsetX := (spec.W - resW) / 2
			offsetY := (spec.H - resH) / 2
			if err := canvas.CompositeImage(mw, imagick.COMPOSITE_OP_OVER, true, offsetX, offsetY); err != nil {
				canvas.Destroy()
				mw.Destroy()
				return nil, fmt.Errorf("bg fit center: %w", err)
			}
			mw.Destroy()
			mw = canvas
		}
	case "stretch":
		// -resize WxH!
		if err := mw.ResizeImage(uint(spec.W), uint(spec.H), imagick.FILTER_LANCZOS); err != nil {
			mw.Destroy()
			return nil, fmt.Errorf("bg stretch: %w", err)
		}
	default:
		mw.Destroy()
		return nil, fmt.Errorf("unknown bg_image fit: %s", fit)
	}

	// Gaussian blur: -gaussian-blur 0x<blur>
	if bi.Blur > 0 {
		if err := mw.GaussianBlurImage(0, bi.Blur); err != nil {
			mw.Destroy()
			return nil, fmt.Errorf("bg blur: %w", err)
		}
	}

	// Brightness: -channel RGB -evaluate multiply <v> +channel
	imgBrightness := 1.0
	if bi.Brightness != nil {
		imgBrightness = *bi.Brightness
	}
	if err := evalRGB(mw, imagick.EVAL_OP_MULTIPLY, imgBrightness); err != nil {
		mw.Destroy()
		return nil, fmt.Errorf("bg brightness: %w", err)
	}

	// Saturation: -modulate 100,<sat>,100
	imgSaturation := 100.0
	if bi.Saturation != nil {
		imgSaturation = *bi.Saturation
	}
	if err := mw.ModulateImage(100, imgSaturation, 100); err != nil {
		mw.Destroy()
		return nil, fmt.Errorf("bg saturation: %w", err)
	}

	// Colorize: -fill <color> -colorize <amount>
	if bi.Colorize != "" {
		amount := 30.0
		if bi.ColorizeAmount != nil {
			amount = *bi.ColorizeAmount
		}
		if amount > 0 {
			pw := imagick.NewPixelWand()
			pw.SetColor(bi.Colorize)
			blend := imagick.NewPixelWand()
			pct := amount / 100.0
			blend.SetRed(pct)
			blend.SetGreen(pct)
			blend.SetBlue(pct)
			blend.SetAlpha(pct)
			err := mw.ColorizeImage(pw, blend)
			pw.Destroy()
			blend.Destroy()
			if err != nil {
				mw.Destroy()
				return nil, fmt.Errorf("bg colorize: %w", err)
			}
		}
	}

	// Vignette: radial-gradient:none-black mask → Multiply composite.
	// Matches bash: -size WxH radial-gradient:none-black -channel A -evaluate multiply <v> +channel -compose multiply -composite
	if bi.Vignette > 0 {
		vig, err := buildVignette(cache, spec, bi.Vignette)
		if err != nil {
			mw.Destroy()
			return nil, err
		}
		err = mw.CompositeImage(vig, imagick.COMPOSITE_OP_MULTIPLY, true, 0, 0)
		vig.Destroy()
		if err != nil {
			mw.Destroy()
			return nil, fmt.Errorf("vignette composite: %w", err)
		}
	}

	return mw, nil
}

func buildVignette(cache *renderCache, spec canvas.Spec, strength float64) (*imagick.MagickWand, error) {
	key := imageKey("vignette", spec.W, spec.H, fmt.Sprintf("%.4f", strength))
	if cache != nil {
		if vig, ok := cache.CloneVignette(key); ok {
			return vig, nil
		}
		if err := cache.Once(key, func() error {
			if cached, ok := cache.CloneVignette(key); ok {
				cached.Destroy()
				return nil
			}
			vig, err := buildVignetteUncached(spec, strength)
			if err != nil {
				return err
			}
			cache.StoreVignette(key, vig)
			vig.Destroy()
			return nil
		}); err != nil {
			return nil, err
		}
		if vig, ok := cache.CloneVignette(key); ok {
			return vig, nil
		}
		return nil, fmt.Errorf("vignette missing from cache: %s", key)
	}
	return buildVignetteUncached(spec, strength)
}

func buildVignetteUncached(spec canvas.Spec, strength float64) (*imagick.MagickWand, error) {
	vig := imagick.NewMagickWand()
	if err := vig.SetSize(uint(spec.W), uint(spec.H)); err != nil {
		vig.Destroy()
		return nil, fmt.Errorf("vignette SetSize: %w", err)
	}
	if err := vig.ReadImage("radial-gradient:none-black"); err != nil {
		vig.Destroy()
		return nil, fmt.Errorf("vignette ReadImage: %w", err)
	}
	if err := evalAlpha(vig, imagick.EVAL_OP_MULTIPLY, strength); err != nil {
		vig.Destroy()
		return nil, fmt.Errorf("vignette evalAlpha: %w", err)
	}
	return vig, nil
}

func backgroundCacheKey(spec canvas.Spec, style, colorA, colorB string, brightness, saturation float64, bgImage *config.BgImage, srcDir string) string {
	if bgImage == nil {
		return imageKey("background", spec.W, spec.H, style, colorA, colorB,
			fmt.Sprintf("%.4f", brightness), fmt.Sprintf("%.4f", saturation), "none")
	}
	return imageKey("background", spec.W, spec.H, style, colorA, colorB,
		fmt.Sprintf("%.4f", brightness), fmt.Sprintf("%.4f", saturation),
		filepath.Join(srcDir, bgImage.Source), bgImage.Fit, fmt.Sprintf("%.4f", bgImage.Blur),
		optionalFloat(bgImage.Brightness), optionalFloat(bgImage.Saturation),
		bgImage.Colorize, optionalFloat(bgImage.ColorizeAmount),
		fmt.Sprintf("%.4f", bgImage.Vignette), bgImage.WashBlend, fmt.Sprintf("%.4f", bgImage.WashOpacity))
}

func optionalFloat(v *float64) string {
	if v == nil {
		return "nil"
	}
	return fmt.Sprintf("%.4f", *v)
}

// blendGradient composites the gradient wash onto bgImg according to wash_blend and wash_opacity.
// Matches bash's build_bg wash-blend logic.
func blendGradient(bgImg, gradient *imagick.MagickWand, bi *config.BgImage) error {
	washBlend := bi.WashBlend
	if washBlend == "" {
		washBlend = "over"
	}

	if washBlend == "over" {
		// Gradient at wash_opacity painted Over the bg image.
		if err := gradient.SetImageAlphaChannel(imagick.ALPHA_CHANNEL_SET); err != nil {
			return fmt.Errorf("gradient SetAlpha: %w", err)
		}
		if err := evalAlpha(gradient, imagick.EVAL_OP_MULTIPLY, bi.WashOpacity); err != nil {
			return fmt.Errorf("gradient wash alpha: %w", err)
		}
		return bgImg.CompositeImage(gradient, imagick.COMPOSITE_OP_OVER, true, 0, 0)
	}

	// Blend modes: multiply / overlay / soft-light / screen / hard-light.
	// Step 1: blend gradient onto bgImg using the compose op.
	composeOp, err := washComposeOp(washBlend)
	if err != nil {
		return err
	}
	blended := bgImg.Clone()
	if err := blended.CompositeImage(gradient, composeOp, true, 0, 0); err != nil {
		blended.Destroy()
		return fmt.Errorf("blend composite: %w", err)
	}

	// Step 2: crossfade bgImg with blended.
	// Manual weighted average: result = bgImg*(1-washOpacity) + blended*washOpacity.
	// This matches bash: -define compose:args="washPct,basePct" -compose Blend -composite
	// but avoids the Blend composite operator which requires alpha channels to work correctly.
	if err := evalRGB(bgImg, imagick.EVAL_OP_MULTIPLY, 1-bi.WashOpacity); err != nil {
		blended.Destroy()
		return fmt.Errorf("crossfade bgImg scale: %w", err)
	}
	if err := evalRGB(blended, imagick.EVAL_OP_MULTIPLY, bi.WashOpacity); err != nil {
		blended.Destroy()
		return fmt.Errorf("crossfade blended scale: %w", err)
	}
	err = bgImg.CompositeImage(blended, imagick.COMPOSITE_OP_PLUS, true, 0, 0)
	blended.Destroy()
	return err
}

// washComposeOp maps wash_blend string to imagick composite operator.
func washComposeOp(mode string) (imagick.CompositeOperator, error) {
	switch mode {
	case "multiply":
		return imagick.COMPOSITE_OP_MULTIPLY, nil
	case "overlay":
		return imagick.COMPOSITE_OP_OVERLAY, nil
	case "soft-light":
		return imagick.COMPOSITE_OP_SOFT_LIGHT, nil
	case "screen":
		return imagick.COMPOSITE_OP_SCREEN, nil
	case "hard-light":
		return imagick.COMPOSITE_OP_HARD_LIGHT, nil
	default:
		return 0, fmt.Errorf("unknown wash_blend: %s", mode)
	}
}

func buildSolid(mw *imagick.MagickWand, spec canvas.Spec, color string) error {
	pw := imagick.NewPixelWand()
	defer pw.Destroy()
	pw.SetColor(color)
	return mw.NewImage(uint(spec.W), uint(spec.H), pw)
}

// buildSparseGradient creates a transparent canvas then applies bilinear
// sparse-color interpolation between two control points.
func buildSparseGradient(mw *imagick.MagickWand, spec canvas.Spec,
	x1, y1 float64, colorA string,
	x2, y2 float64, colorB string,
) error {
	pw := imagick.NewPixelWand()
	defer pw.Destroy()
	pw.SetColor("none")
	if err := mw.NewImage(uint(spec.W), uint(spec.H), pw); err != nil {
		return err
	}
	r1, g1, b1, a1 := colorFloats(colorA)
	r2, g2, b2, a2 := colorFloats(colorB)
	args := []float64{x1, y1, r1, g1, b1, a1, x2, y2, r2, g2, b2, a2}
	return mw.SparseColorImage(imagick.CHANNEL_ALPHA|rgbChannels, imagick.INTERPOLATE_BILINEAR_COLOR, args)
}

// colorFloats parses any ImageMagick color string via a PixelWand and returns
// normalized [0, 1] float components R, G, B, A.
func colorFloats(color string) (r, g, b, a float64) {
	pw := imagick.NewPixelWand()
	defer pw.Destroy()
	pw.SetColor(color)
	return pw.GetRed(), pw.GetGreen(), pw.GetBlue(), pw.GetAlpha()
}

// applyBackgroundDither adds a subtle noise pass to backgrounds so JPEG output
// bands less aggressively on smooth gradients.
func applyBackgroundDither(mw *imagick.MagickWand) error {
	noisy := mw.Clone()
	if err := noisy.AddNoiseImage(imagick.NOISE_UNIFORM, 0); err != nil {
		noisy.Destroy()
		return fmt.Errorf("background noise: %w", err)
	}

	if err := evalRGB(mw, imagick.EVAL_OP_MULTIPLY, 1-backgroundDitherOpacity); err != nil {
		noisy.Destroy()
		return fmt.Errorf("background dither base scale: %w", err)
	}
	if err := evalRGB(noisy, imagick.EVAL_OP_MULTIPLY, backgroundDitherOpacity); err != nil {
		noisy.Destroy()
		return fmt.Errorf("background dither noisy scale: %w", err)
	}

	err := mw.CompositeImage(noisy, imagick.COMPOSITE_OP_PLUS, true, 0, 0)
	noisy.Destroy()
	if err != nil {
		return fmt.Errorf("background dither composite: %w", err)
	}
	return nil
}
