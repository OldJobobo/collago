package canvas

import "fmt"

const (
	BaseW      = 3840
	BaseH      = 2160
	BaseMargin = 84
)

// Spec holds the resolved canvas dimensions and ultrawide centering offset.
// All slot coordinates in YAML are authored at 4K; ScaleSize/ScalePos convert
// them to the target resolution using integer midpoint rounding to match bash.
type Spec struct {
	W             int
	H             int
	LayoutOffsetX int // horizontal centering offset for ultrawide outputs
}

// SpecFromPreset returns a Spec for a named resolution preset.
// Valid presets: hd, qhd, 4k, 6k, uwqhd, uw4k.
func SpecFromPreset(preset string) (Spec, error) {
	var w, h int
	switch preset {
	case "hd":
		w, h = 1920, 1080
	case "qhd":
		w, h = 2560, 1440
	case "4k":
		w, h = 3840, 2160
	case "6k":
		w, h = 5760, 3240
	case "uwqhd":
		w, h = 3440, 1440
	case "uw4k":
		w, h = 5120, 2160
	default:
		return Spec{}, fmt.Errorf("unknown output resolution preset: %s", preset)
	}

	// LayoutOffsetX centres the 4K-authored layout within ultrawide canvases.
	scaledBaseW := (BaseW*h + BaseH/2) / BaseH
	offsetX := (w - scaledBaseW) / 2
	if offsetX < 0 {
		offsetX = 0
	}

	return Spec{W: w, H: h, LayoutOffsetX: offsetX}, nil
}

// ScaleSize scales a 4K-authored size value to the target resolution.
// Uses integer midpoint rounding: (v*H + BaseH/2) / BaseH.
// Do NOT use math.Round — this must match the bash integer arithmetic exactly.
func (s Spec) ScaleSize(v int) int {
	return (v*s.H + BaseH/2) / BaseH
}

// ScalePos scales a 4K-authored position to the target resolution.
// X positions add LayoutOffsetX for ultrawide centering.
func (s Spec) ScalePos(v int, axis byte) int {
	scaled := s.ScaleSize(v)
	if axis == 'x' {
		return scaled + s.LayoutOffsetX
	}
	return scaled
}

// Margin returns the scaled safety margin at the target resolution.
func (s Spec) Margin() int {
	return s.ScaleSize(BaseMargin)
}
