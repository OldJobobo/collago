package render

import (
	"fmt"
	"math"

	"gopkg.in/gographics/imagick.v3/imagick"
)

const (
	midBorderPx  = 12
	heroBorderPx = 18
)

// BuildPanel resizes, frames, rotates, and colour-grades a single source image.
// Hero panels always fit within the slot preserving aspect ratio. Mid panels
// prefer a cover crop, but fall back to fit-resize when the source and slot
// orientations conflict to avoid excessive cropping of portrait artwork.
// For soft shadow the shadow is baked in here; hard shadow is applied at
// composite time by ComposeScene.
// The returned wand is owned by the caller and must be Destroy()ed.
func BuildPanel(cache *renderCache, layer, shadowStyle, sourcePath string, maxW, maxH int,
	rotate, brightness, saturation float64,
) (*imagick.MagickWand, error) {
	panelKey := imageKey("panel", sourcePath, layer, shadowStyle, maxW, maxH,
		fmt.Sprintf("%.4f", rotate), fmt.Sprintf("%.4f", brightness), fmt.Sprintf("%.4f", saturation))
	if cache != nil {
		if panel, ok := cache.ClonePanel(panelKey); ok {
			return panel, nil
		}
		if err := cache.Once(panelKey, func() error {
			if cached, ok := cache.ClonePanel(panelKey); ok {
				cached.Destroy()
				return nil
			}
			panel, err := buildPanelUncached(cache, layer, shadowStyle, sourcePath, maxW, maxH, rotate, brightness, saturation)
			if err != nil {
				return err
			}
			cache.StorePanel(panelKey, panel)
			panel.Destroy()
			return nil
		}); err != nil {
			return nil, err
		}
		if panel, ok := cache.ClonePanel(panelKey); ok {
			return panel, nil
		}
		return nil, fmt.Errorf("panel missing from cache: %s", sourcePath)
	}
	return buildPanelUncached(cache, layer, shadowStyle, sourcePath, maxW, maxH, rotate, brightness, saturation)
}

func buildPanelUncached(cache *renderCache, layer, shadowStyle, sourcePath string, maxW, maxH int,
	rotate, brightness, saturation float64,
) (*imagick.MagickWand, error) {
	mw, err := loadSourceImage(cache, sourcePath)
	if err != nil {
		return nil, err
	}
	mw.SetFirstIterator()

	srcW := int(mw.GetImageWidth())
	srcH := int(mw.GetImageHeight())

	switch layer {
	case "mid":
		// Mid slots are usually authored for cover-style crops, but portrait
		// inputs placed into wide slots get over-cropped. In that mismatch case,
		// match hero behaviour and fit within the slot instead.
		resize := fillResize
		if shouldFitMid(srcW, srcH, maxW, maxH) {
			resize = fitResize
		}
		if err := resize(mw, srcW, srcH, maxW, maxH); err != nil {
			mw.Destroy()
			return nil, err
		}
		if err := addBorder(mw, midBorderPx); err != nil {
			mw.Destroy()
			return nil, err
		}
	default: // "hero"
		// Matches bash: -resize WxH  (fit, preserve aspect ratio)
		if err := fitResize(mw, srcW, srcH, maxW, maxH); err != nil {
			mw.Destroy()
			return nil, err
		}
		if err := addBorder(mw, heroBorderPx); err != nil {
			mw.Destroy()
			return nil, err
		}
	}

	// Soft shadow: baked into the panel before rotation.
	// Matches bash: \( +clone -background black -shadow OxS+DX+DY \) +swap -layers merge
	if shadowStyle == "soft" {
		var opacity, sigma float64
		var dx, dy int
		if layer == "mid" {
			opacity, sigma, dx, dy = 28, 6, 0, 5
		} else {
			opacity, sigma, dx, dy = 72, 16, 0, 10
		}
		// Shadow background colour matches bash's mid_shadow / hero_shadow constants:
		// mid="#00000096"  hero="#000000c4"
		shadowBgColor := "#00000096"
		if layer != "mid" {
			shadowBgColor = "#000000c4"
		}
		shadow := mw.Clone()
		pw := imagick.NewPixelWand()
		pw.SetColor(shadowBgColor)
		shadow.SetImageBackgroundColor(pw)
		pw.Destroy()
		if err := shadow.ShadowImage(opacity, sigma, dx, dy); err != nil {
			shadow.Destroy()
			mw.Destroy()
			return nil, fmt.Errorf("ShadowImage: %w", err)
		}
		// After ShadowImage the shadow canvas is expanded by ~sigma px on each side
		// plus the drop offset. GetImagePage gives the page offset of the shadow
		// within that expanded canvas; negate it to find where the panel sits.
		_, _, pageX, pageY, _ := shadow.GetImagePage()
		if err := shadow.CompositeImage(mw, imagick.COMPOSITE_OP_OVER, true, -pageX, -pageY); err != nil {
			shadow.Destroy()
			mw.Destroy()
			return nil, fmt.Errorf("soft shadow composite: %w", err)
		}
		shadow.ResetImagePage("")
		mw.Destroy()
		mw = shadow
	}

	// Matches bash: -background none -rotate degrees
	if rotate != 0 {
		none := imagick.NewPixelWand()
		none.SetColor("none")
		err := mw.RotateImage(none, rotate)
		none.Destroy()
		if err != nil {
			mw.Destroy()
			return nil, fmt.Errorf("RotateImage: %w", err)
		}
	}

	// Matches bash: -channel RGB -evaluate multiply brightness +channel
	if err := evalRGB(mw, imagick.EVAL_OP_MULTIPLY, brightness); err != nil {
		mw.Destroy()
		return nil, fmt.Errorf("brightness evaluate: %w", err)
	}

	// Matches bash: -modulate 100,saturation,100
	if err := mw.ModulateImage(100, saturation, 100); err != nil {
		mw.Destroy()
		return nil, fmt.Errorf("saturation modulate: %w", err)
	}

	return mw, nil
}

// fillResize implements -resize WxH^ -gravity center -extent WxH:
// scale to cover (fill), then centre-crop to exact dimensions.
func fillResize(mw *imagick.MagickWand, srcW, srcH, dstW, dstH int) error {
	scaleX := float64(dstW) / float64(srcW)
	scaleY := float64(dstH) / float64(srcH)
	scale := math.Max(scaleX, scaleY)
	newW := int(math.Round(float64(srcW) * scale))
	newH := int(math.Round(float64(srcH) * scale))
	if err := mw.ResizeImage(uint(newW), uint(newH), imagick.FILTER_LANCZOS); err != nil {
		return fmt.Errorf("fillResize ResizeImage: %w", err)
	}
	// Centre-crop: matches bash's -gravity center -extent WxH.
	// CropImage(w, h, x, y) where x,y is the top-left of the crop region.
	cropX := (newW - dstW) / 2
	cropY := (newH - dstH) / 2
	if err := mw.CropImage(uint(dstW), uint(dstH), cropX, cropY); err != nil {
		return fmt.Errorf("fillResize CropImage: %w", err)
	}
	mw.ResetImagePage("")
	return nil
}

// fitResize implements -resize WxH (fit within, preserve aspect ratio, allow upscale).
func fitResize(mw *imagick.MagickWand, srcW, srcH, dstW, dstH int) error {
	scaleX := float64(dstW) / float64(srcW)
	scaleY := float64(dstH) / float64(srcH)
	scale := math.Min(scaleX, scaleY)
	newW := int(math.Round(float64(srcW) * scale))
	newH := int(math.Round(float64(srcH) * scale))
	if err := mw.ResizeImage(uint(newW), uint(newH), imagick.FILTER_LANCZOS); err != nil {
		return fmt.Errorf("fitResize ResizeImage: %w", err)
	}
	return nil
}

func shouldFitMid(srcW, srcH, dstW, dstH int) bool {
	srcLandscape := srcW > srcH
	srcPortrait := srcH > srcW
	dstLandscape := dstW > dstH
	dstPortrait := dstH > dstW

	return (srcLandscape && dstPortrait) || (srcPortrait && dstLandscape)
}

// addBorder implements -bordercolor frameColor -border px.
func addBorder(mw *imagick.MagickWand, px int) error {
	pw := imagick.NewPixelWand()
	defer pw.Destroy()
	pw.SetColor(frameColor)
	return mw.BorderImage(pw, uint(px), uint(px), imagick.COMPOSITE_OP_OVER)
}
