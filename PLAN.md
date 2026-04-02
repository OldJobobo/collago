````markdown
# Rewrite `build-collages.sh` as Go + imagick

## Overview

The bash wallpaper compositing pipeline (`scripts/build-collages.sh`, 2499 lines) processes 10+ scenes per build with roughly 10–15 `magick` process forks per scene. Each fork carries about 50–100ms of startup overhead and execution is serial.

The Go rewrite calls ImageMagick’s C API directly via MagickWand bindings, eliminating fork overhead, and renders scenes in parallel with goroutines.

**Expected speedup:** 4–10× for a full multi-scene build.

---

## Project Layout

```text
collago/
  reference/                  # bash originals (read-only reference)
    build-collages.sh
    grade-backgrounds.sh
    classic-scenes.yaml
    comic-page-spread-scenes.yaml
    declarative-showcase-scenes.yaml
    design-studio-scenes.yaml
    eclipse-spine-scene.yaml
    experimental-scenes.yaml
    feature-showcase-scenes.yaml
    minimalist-watchmen-scenes.yaml
    grade-backgrounds-overrides.tsv
  cmd/
    build-collages/
      main.go              # init imagick, wire phases, parallel render loop
  internal/
    config/
      flags.go             # CLIConfig struct + pflag parsing + env fallbacks
      yaml.go              # SceneFile/Scene/Slot/TextLayer structs + custom unmarshalers
      resolve.go           # path resolution, CLI/file/env precedence merge
    canvas/
      resolution.go        # Spec struct, SpecFromPreset, ScaleSize, ScalePos
    allocate/
      allocate.go          # SourcePool, AllocateAll, selectPreferred
    render/
      background.go        # BuildBackground: gradient + bg_image pipeline
      panel.go             # BuildPanel: resize+border+shadow+rotate+grade
      text.go              # BuildTextPanel: label/caption text wand
      composite.go         # ComposeScene: accumulate mid+hero+text → JPEG
      contactsheet.go      # BuildContactSheet: thumbnail grid
    validate/
      validate.go          # all validation logic from bash
    log/
      log.go               # Logger with Verbose/Brief/Silent + color
  go.mod                   # imagick.v3, yaml.v3, pflag, golang.org/x/sync
  go.sum
````

---

## Key Dependencies

| Package                                  | Purpose                                                             |
| ---------------------------------------- | ------------------------------------------------------------------- |
| `gopkg.in/gographics/imagick.v3/imagick` | MagickWand C API bindings (CGO, requires `libMagickWand-7.Q16HDRI`) |
| `gopkg.in/yaml.v3`                       | YAML 1.2 parsing; handles block scalars and heterogeneous arrays    |
| `github.com/spf13/pflag`                 | GNU-style `--flag value` CLI to match bash interface                |
| `golang.org/x/sync/errgroup`             | Goroutine pool with error propagation                               |

---

## Data Structures

### YAML structs (`internal/config/yaml.go`)

```go
type SceneFile struct {
    OutputResolution string                `yaml:"output_resolution"`
    SrcDir           string                `yaml:"src_dir"`
    OutDir           string                `yaml:"out_dir"`
    Treatments       map[string]Treatment  `yaml:"treatments"`
    Scenes           []Scene               `yaml:"scenes"`
}

type Scene struct {
    Name       string
    Layout     string
    Background Background      // custom unmarshal: [style, colorA, colorB]
    BgImage    *BgImage
    Treatment  *SceneTreatment
    Shadow     string          // "soft" | "hard" | ""
    HeroSlots  []Slot          // custom unmarshal: [w, h, rotate, x, y, ?key]
    MidSlots   []Slot
    HeroImages []string
    MidImages  []string
    TextLayers []TextLayer
}

type Slot struct {
    W, H         int
    Rotate       float64
    X, Y         int
    TreatmentKey string    // optional 6th element
}
// Slot.UnmarshalYAML handles both 5- and 6-element arrays

type BgImage struct {
    Source          string
    Fit             string
    Blur            float64
    Brightness      float64
    Saturation      float64
    Colorize        string
    ColorizeAmount  float64  // 0–100, default 30
    Vignette        float64
    WashOpacity     float64
    WashBlend       string   // over | multiply | overlay | soft-light | screen | hard-light
}
```

### Resolution scaling (`internal/canvas/resolution.go`)

Presets:

* `hd = 1920x1080`
* `qhd = 2560x1440`
* `4k = 3840x2160`
* `6k = 5760x3240`
* `uwqhd = 3440x1440`
* `uw4k = 5120x2160`

All slot coordinates are authored at 4K. Scaling uses integer arithmetic to match bash exactly:

```go
func (s Spec) ScaleSize(v int) int {
    return (v*s.H + s.BaseH/2) / s.BaseH   // midpoint rounding, NOT math.Round
}

func (s Spec) ScalePos(v, axis int) int {
    scaled := s.ScaleSize(v)
    if axis == 'x' {
        return scaled + s.LayoutOffsetX    // centering for ultrawide
    }
    return scaled
}

// LayoutOffsetX = max(0, (W - ScaleSize(3840)) / 2)
```

---

## Allocation Algorithm (`internal/allocate/allocate.go`)

Sequential and stateful. It processes scenes in index order and must **not** be parallelized.

```go
type SourceStats struct {
    HeroCount  int
    TotalCount int
    LastScene  int
}
```

### Selection priority

1. Lowest `HeroCount`
2. Lowest `TotalCount`
3. Lowest `LastScene` (LRU)

### Rules

* **Early exit:** if `HeroCount == 0 && TotalCount == 0`, immediately select it
* **Exclusion:** hero list and mid list for the same scene are mutually exclusive
* **Uniqueness:** sorted-join of hero filenames must be unique across all scenes

Declared images (`hero_images` / `mid_images` from YAML) seed the first `N` slots. `selectPreferred` fills remaining slots.

---

## Rendering Pipeline

### Background (`render/background.go`)

1. Create gradient canvas (`solid`, `vertical`, `diagonal`, `radial`) via `SparseColorImage` or `NewImage`
2. If `bg_image` is set:

   * load image
   * resize (`fill`, `fit`, or `stretch`)
   * blur
   * brightness / saturation adjustment
   * colorize
   * vignette using radial-gradient mask → `Multiply` compose
   * wash blend:

     * `Over` at opacity, or
     * `Blend` compose with `compose:args`

### Panel (`render/panel.go`)

```text
ReadImage(source)
ResizeImage → CropImage (fill mode, centered)   ← mid panels
ResizeImage (fit mode, no crop)                 ← hero panels
BorderImage(frameColor, mid=12 | hero=18)
if soft shadow:
  clone → SetBackgroundColor(shadowColor) →
  ShadowImage(opacity, sigma, dx, dy)
  → CompositeImage(panel, Over) on shadow clone
  → swap: shadow is now base
RotateImage(transparent, degrees)
EvaluateImageChannel(Multiply, brightness)
ModulateImage(100, saturation, 100)
```

### Shadow specs

* **Mid soft shadow:** `ShadowImage(28, 6, 0, 5)`
* **Hero soft shadow:** `ShadowImage(72, 16, 0, 10)`

After rotation, call `GetImageWidth()` / `GetImageHeight()` to replace bash `identify` for safe `xy` clamping.

### Hard shadow (`render/composite.go`)

Applied at composite time, not in panel prep:

```text
shadow := clone(panel) → ColorizeImage(black,1.0)
       → EvaluateChannel(Alpha,Multiply,mid=0.46|hero=0.62)
canvas.CompositeImage(shadow, Over, x+6, y+6)   // shadow first
canvas.CompositeImage(panel,  Over, x,   y)     // panel on top
```

### Text (`render/text.go`)

```text
wand.SetFont / wand.SetPointsize / wand.SetBackgroundColor(transparent)
write text to os.CreateTemp
ReadImage("label:@/tmp/..." or "caption:@...")
EvaluateChannel(Alpha, Multiply, opacity)
RotateImage(transparent, degrees)
canvas.CompositeImageGravity(textWand, Over, gravity, x, y)
```

### Final output

```go
canvas.SetImageFormat("JPEG")
canvas.SetCompressionQuality(93)   // probe mode: 82
canvas.WriteImage(outPath)
```

---

## Parallel Render Loop (`cmd/build-collages/main.go`)

```go
imagick.Initialize()
defer imagick.Terminate()

// Allocation is sequential:
assignments, err := allocate.AllocateAll(scenes, cfg.SrcDir)

// Rendering is parallel:
g, ctx := errgroup.WithContext(context.Background())
sem := make(chan struct{}, runtime.NumCPU())

for i, scene := range scenes {
    i, scene := i, scene
    g.Go(func() error {
        sem <- struct{}{}
        defer func() { <-sem }()
        return render.ComposeScene(ctx, cfg, canvasSpec, scene, assignments[i], cfg.OutDir)
    })
}

return g.Wait()
```

Each goroutine must create its own:

* `MagickWand`
* `PixelWand`
* `DrawingWand`

None of these should be shared across goroutines.

---

## CLI Flags

These must match the bash interface exactly.

### Path and scene control

* `--src-dir`
* `--out-dir`
* `--scenes-file`
* `--output-resolution` (`hd`, `qhd`, `4k`, `6k`, `uwqhd`, `uw4k`)

### Background control

* `--bg-mode` (`default`, `random`)
* `--bg-style` (`default`, `solid`, `vertical`, `diagonal`, `radial`, `random`)
* `--bg-brightness`
* `--bg-saturation`
* `--bg-image-blur`
* `--bg-image-brightness`
* `--bg-image-saturation`
* `--bg-image-vignette`
* `--bg-image-wash-blend`
* `--bg-image-wash-opacity`

### Foreground / panel grading

* `--mid-brightness`
* `--mid-saturation`
* `--fg-brightness`
* `--fg-saturation`

### Shadow and execution modes

* `--shadow-style` (`soft`, `hard`)
* `--validate-only`
* `--probe-render`
* `--preview-contact-sheet`

### Logging

* `--brief`
* `--silent`

### Precedence order

Each flag checks uppercase environment variables when unset, for example:

* `SRC_DIR`
* `OUT_DIR`

Precedence must be:

**CLI flag > env var > YAML file value > default**

---

## Phases / TODO

## Phase 1 — Skeleton + Validate (no rendering)

* `go.mod` with all dependencies
* `internal/config/yaml.go`

  * all structs
  * custom `Slot.UnmarshalYAML`
  * custom `Background.UnmarshalYAML`
* `internal/config/flags.go`

  * `CLIConfig`
  * `ParseFlags`
  * env fallbacks
* `internal/config/resolve.go`

  * path resolution
  * precedence merge
* `internal/canvas/resolution.go`

  * `SpecFromPreset`
  * `ScaleSize`
  * `ScalePos`
* `internal/log/log.go`

  * logger with verbosity levels
  * ANSI color
* `internal/validate/validate.go`

  * port all validation from bash
* `internal/allocate/allocate.go`

  * `SourcePool`
  * `AllocateAll`
  * `selectPreferred`
* `cmd/build-collages/main.go`

  * wire validate + allocate path
  * `--validate-only` exits here
* Test:

  * run `--validate-only --brief` on all YAML files
  * compare output to bash

## Phase 2 — Gradient backgrounds + plain panels (no shadow)

* `internal/render/background.go`

  * gradient-only path
  * no `bg_image` yet
* `internal/render/panel.go`

  * resize
  * border
  * brightness / saturation
  * no shadow yet
* `internal/render/composite.go`

  * mid + hero composite → JPEG
  * no shadow offset yet
* wire parallel goroutine pool in `main.go`
* Test:

  * run with `--shadow-style hard` on `classic-scenes.yaml`
  * `--output-resolution hd`
  * compare against bash reference with `magick compare -metric RMSE`
  * target `RMSE < 3.0`

## Phase 3 — Shadow modes

* `internal/render/panel.go`

  * soft shadow via `ShadowImage` + clone-merge
* `internal/render/composite.go`

  * hard shadow clone + offset before panel composite
* Test:

  * `--shadow-style soft`
  * `--shadow-style hard`
  * target `RMSE < 3.0`

## Phase 4 — Background image layer

* `internal/render/background.go`

  * `fill` / `fit` / `stretch` resize
  * gaussian blur
  * colorize
  * vignette
  * all wash blend modes
* Test:

  * run scenes with `bg_image` entries from `feature-showcase-scenes.yaml`
  * target `RMSE < 5.0` since blur introduces more variance

## Phase 5 — Text layers

Goal: render `text_layers` from scene YAML into the final composite with the
same 4K-authored scaling model used by slots and text-safe scene composition.

* Add `internal/render/text.go`

  * implement `BuildTextLayer(spec canvas.Spec, tl config.TextLayer) (*imagick.MagickWand, error)`
  * keep text rendering isolated from panel/background rendering
  * resolve defaults for:

    * `mode` → `label`
    * `opacity` → `1.0`
    * `gravity` → ImageMagick default-safe fallback
  * scale authored 4K values through `canvas.Spec` for:

    * `point_size`
    * `x`, `y`
    * `width`, `height`
    * `stroke_width`
    * `interline_spacing`

* Implement mode-specific text rendering

  * `label` mode:

    * auto-size text using ImageMagick label semantics
  * `caption` mode:

    * render into a bounded text box using scaled `width`
    * use `height` when provided
  * apply shared styling:

    * `font`
    * `fill`
    * `stroke_color`
    * `stroke_width`
    * `kerning`
    * `interline_spacing`
    * `opacity`
    * `rotate`

* Update `internal/render/composite.go`

  * composite text after background, mid, and hero layers
  * loop over `sc.TextLayers`
  * place text using gravity plus scaled `x` / `y` offsets
  * keep text on top of panels unless z-order is added later

* Validation and error handling

  * reject invalid `mode`
  * reject empty `text`
  * reject missing or unreadable fonts
  * reject `caption` layers without usable width
  * return scene/index-specific errors such as `scene <name> text[1]: ...`

* Test:

  * add at least one fixture scene using both `label` and `caption`
  * run `--validate-only --brief` to verify YAML + validation path
  * run `--probe-render --brief` for visual inspection
  * compare against bash on scenes with `text_layers`
  * accept small visual diffs from font hinting and text rasterisation

## Phase 5.5 — Text effects

Goal: add reusable text effects with an emphasis on title treatment, starting
with drop shadow and outer glow, while keeping existing `text_layers`
compatible.

* Extend `internal/config/yaml.go`

  * add optional text effect fields:

    * `shadow_color`
    * `shadow_opacity`
    * `shadow_blur`
    * `shadow_x`
    * `shadow_y`
    * `glow_color`
    * `glow_opacity`
    * `glow_blur`
  * preserve zero-value / omitted-field behaviour so existing scenes render
    unchanged

* Extend `internal/validate/validate.go`

  * validate effect opacity fields in `0..1`
  * validate blur fields as `>= 0`
  * allow signed x/y offsets
  * reject only invalid numeric ranges, not partially specified effects

* Extend `internal/render/text.go`

  * resolve and scale shadow / glow parameters using the same 4K-authored
    sizing model as the rest of the layout
  * render a base text layer, then optional glow and shadow layers derived from
    text alpha
  * composite effect layers behind the base text before returning the final
    text wand

* Implement shadow

  * clone the text result
  * recolor to `shadow_color`
  * scale alpha by `shadow_opacity`
  * blur by `shadow_blur`
  * composite at `shadow_x`, `shadow_y`

* Implement glow

  * clone the text result
  * recolor to `glow_color`
  * scale alpha by `glow_opacity`
  * blur by `glow_blur`
  * composite centered behind the base text

* Test:

  * add showcase scenes demonstrating:

    * clean poster-style shadow
    * stronger neon / atmospheric glow
  * run `--validate-only --brief`
  * run `--probe-render --brief`

## Phase 6 — Contact sheet + build report

* `internal/render/contactsheet.go`

  * `AppendImages(false)` per row
  * `AppendImages(true)` for rows
  * thumbnail width `320px`
* build report writer in `main.go`

  * match `watchmen-build-report.txt` format
* Test:

  * `--preview-contact-sheet`
  * diff contact sheet vs bash

## Phase 7 — Polish

* `--probe-render` mode

  * default HD
  * JPEG quality `82`
* `MAGICK_THREAD_LIMIT=1` per goroutine

  * set before pool start to prevent oversubscription
* benchmark:

  * time bash and Go on 10-scene build at 4K
  * document speedup
* write `go test ./...` unit tests for:

  * `ScaleSize`
  * `ScalePos`
  * allocator determinism
  * YAML parsing of all scene files
  * all validation rules

---

## Correctness Verification

### Generate bash reference at HD

```bash
bash scripts/build-collages.sh \
  --scenes-file scripts/classic-scenes.yaml \
  --output-resolution hd \
  --out-dir /tmp/bash-ref \
  --silent
```

### Generate Go output

```bash
./cmd/build-collages/build-collages \
  --scenes-file scripts/classic-scenes.yaml \
  --output-resolution hd \
  --out-dir /tmp/go-out \
  --silent
```

### RMSE comparison per scene

```bash
for f in /tmp/bash-ref/*.jpg; do
  name=$(basename "$f")
  printf "%s: " "$name"
  magick compare -metric RMSE "$f" "/tmp/go-out/$name" null: 2>&1
done
```

### Target RMSE thresholds

* **Gradient-only scenes:** `< 2.0`
* **Scenes with `bg_image`:** `< 5.0`
* **Scenes with `text_layers`:** `< 8.0` due to font hinting variance

---

## Subtle Behavioral Details to Preserve

1. **Mid resize = fill, Hero resize = fit**

   * mid panels use scale + crop
   * hero panels use resize only
   * bash uses `^` for mid and plain resize for hero

2. **Border widths differ**

   * mid = `12px`
   * hero = `18px`

3. **safe_xy uses post-rotation dimensions**

   * read width and height after `RotateImage()`
   * use `GetImageWidth()` / `GetImageHeight()`

4. **Hard shadow alpha differs by layer**

   * mid = `0.46`
   * hero = `0.62`

5. **Integer scaling uses midpoint rounding**

   * `(v*H + H/2) / H`
   * do **not** use `math.Round`

6. **Ultrawide layouts add `LayoutOffsetX`**

   * horizontal centering only for ultrawide outputs

7. **Contact sheet assembly order matters**

   * horizontal `AppendImages(false)` per row
   * then vertical `AppendImages(true)` across rows

8. **`bg_style` override vs random mode**

   * CLI `--bg-style` overrides all scenes
   * `--bg-mode random` only randomizes when the scene’s own style would otherwise be used

```

If you want, I can also turn this into a slightly more polished “engineering design doc” style version with a table of contents and tighter wording.
```
