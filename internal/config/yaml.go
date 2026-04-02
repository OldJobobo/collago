package config

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// SceneFile is the top-level structure parsed from a scenes YAML file.
type SceneFile struct {
	OutputResolution string               `yaml:"output_resolution"`
	SrcDir           string               `yaml:"src_dir"`
	OutDir           string               `yaml:"out_dir"`
	Treatments       map[string]Treatment `yaml:"treatments"`
	Scenes           []Scene              `yaml:"scenes"`
}

// Treatment defines brightness and saturation adjustments referenced by name.
type Treatment struct {
	Brightness float64 `yaml:"brightness"`
	Saturation float64 `yaml:"saturation"`
}

// Scene defines a single composite wallpaper.
type Scene struct {
	Name       string          `yaml:"name"`
	Layout     string          `yaml:"layout"`
	Background Background      `yaml:"background"`
	BgImage    *BgImage        `yaml:"bg_image"`
	Treatment  *SceneTreatment `yaml:"treatment"`
	Shadow     string          `yaml:"shadow"`
	HeroSlots  []Slot          `yaml:"hero_slots"`
	MidSlots   []Slot          `yaml:"mid_slots"`
	HeroImages []string        `yaml:"hero_images"`
	MidImages  []string        `yaml:"mid_images"`
	TextLayers []TextLayer     `yaml:"text_layers"`
}

// Background is unmarshalled from a YAML array [style, color_a, color_b].
type Background struct {
	Style  string
	ColorA string
	ColorB string
}

func (b *Background) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.SequenceNode || len(value.Content) != 3 {
		return fmt.Errorf("background must be a 3-element array [style, color_a, color_b], got %d element(s)", len(value.Content))
	}
	b.Style = value.Content[0].Value
	b.ColorA = value.Content[1].Value
	b.ColorB = value.Content[2].Value
	return nil
}

// BgImage defines an optional background image layer blended with the gradient.
// Brightness, Saturation, and ColorizeAmount use pointers so that nil means
// "absent in YAML" (use render-time default) while 0 means "explicitly zero".
type BgImage struct {
	Source         string   `yaml:"source"`
	Fit            string   `yaml:"fit"`
	Blur           float64  `yaml:"blur"`
	Brightness     *float64 `yaml:"brightness"` // nil → default 1.0
	Saturation     *float64 `yaml:"saturation"` // nil → default 100
	Colorize       string   `yaml:"colorize"`
	ColorizeAmount *float64 `yaml:"colorize_amount"` // nil → default 30
	Vignette       float64  `yaml:"vignette"`
	WashBlend      string   `yaml:"wash_blend"`
	WashOpacity    float64  `yaml:"wash_opacity"`
}

// SceneTreatment references named treatments for bg, mid, and fg layers.
type SceneTreatment struct {
	BG  string `yaml:"bg"`
	Mid string `yaml:"mid"`
	FG  string `yaml:"fg"`
}

// Slot defines a panel slot. Unmarshalled from a YAML array of 5 or 6 elements:
// [w, h, rotate, x, y] or [w, h, rotate, x, y, treatment_key]
// All coordinates are authored at 4K; ScaleSize/ScalePos apply at render time.
type Slot struct {
	W            int
	H            int
	Rotate       float64
	X            int
	Y            int
	TreatmentKey string
}

func (s *Slot) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.SequenceNode {
		return fmt.Errorf("slot must be an array")
	}
	n := len(value.Content)
	if n < 5 {
		return fmt.Errorf("slot must have at least 5 elements [w, h, rotate, x, y], got %d", n)
	}
	if err := value.Content[0].Decode(&s.W); err != nil {
		return fmt.Errorf("slot w: %w", err)
	}
	if err := value.Content[1].Decode(&s.H); err != nil {
		return fmt.Errorf("slot h: %w", err)
	}
	if err := value.Content[2].Decode(&s.Rotate); err != nil {
		return fmt.Errorf("slot rotate: %w", err)
	}
	if err := value.Content[3].Decode(&s.X); err != nil {
		return fmt.Errorf("slot x: %w", err)
	}
	if err := value.Content[4].Decode(&s.Y); err != nil {
		return fmt.Errorf("slot y: %w", err)
	}
	if n >= 6 {
		s.TreatmentKey = value.Content[5].Value
	}
	return nil
}

// TextLayer defines a text overlay for a scene.
type TextLayer struct {
	Text             string  `yaml:"text"`
	TextFile         string  `yaml:"text_file"`
	Mode             string  `yaml:"mode"` // label | caption | pre | ""→label
	Font             string  `yaml:"font"`
	Fill             string  `yaml:"fill"`
	StrokeColor      string  `yaml:"stroke_color"`
	StrokeWidth      float64 `yaml:"stroke_width"`
	PointSize        int     `yaml:"point_size"`
	Kerning          float64 `yaml:"kerning"`
	InterlineSpacing int     `yaml:"interline_spacing"`
	Opacity          float64 `yaml:"opacity"` // 0–1
	Gravity          string  `yaml:"gravity"`
	X                int     `yaml:"x"`
	Y                int     `yaml:"y"`
	Width            int     `yaml:"width"` // required for caption mode
	Height           int     `yaml:"height"`
	Rotate           float64 `yaml:"rotate"`
	ShadowColor      string  `yaml:"shadow_color"`
	ShadowOpacity    float64 `yaml:"shadow_opacity"` // 0–1
	ShadowBlur       float64 `yaml:"shadow_blur"`
	ShadowX          int     `yaml:"shadow_x"`
	ShadowY          int     `yaml:"shadow_y"`
	GlowColor        string  `yaml:"glow_color"`
	GlowOpacity      float64 `yaml:"glow_opacity"` // 0–1
	GlowBlur         float64 `yaml:"glow_blur"`
}
