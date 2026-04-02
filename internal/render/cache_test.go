package render

import (
	"testing"

	"collago/internal/canvas"
	"collago/internal/config"
)

func TestImageKeySeparatesParts(t *testing.T) {
	t.Parallel()

	got := imageKey("panel", "/tmp/source.jpg", "hero", 800, 600, "1.0000")
	want := "panel|/tmp/source.jpg|hero|800|600|1.0000"
	if got != want {
		t.Fatalf("imageKey() = %q, want %q", got, want)
	}
}

func TestBackgroundCacheKeyChangesWithBgImageSettings(t *testing.T) {
	t.Parallel()

	spec := canvas.Spec{W: 1920, H: 1080}
	base := backgroundCacheKey(spec, "diagonal", "#111111", "#222222", 0.82, 75, nil, "sources")

	saturation := 85.0
	bgImage := &config.BgImage{
		Source:      "example.jpg",
		Fit:         "fill",
		Blur:        12,
		Saturation:  &saturation,
		WashBlend:   "overlay",
		WashOpacity: 0.4,
	}
	withImage := backgroundCacheKey(spec, "diagonal", "#111111", "#222222", 0.82, 75, bgImage, "sources")
	if base == withImage {
		t.Fatal("backgroundCacheKey should include bg image parameters")
	}
}
