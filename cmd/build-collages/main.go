package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"golang.org/x/sync/errgroup"
	"gopkg.in/yaml.v3"

	"collago/internal/allocate"
	"collago/internal/canvas"
	"collago/internal/config"
	"collago/internal/log"
	"collago/internal/render"
	"collago/internal/validate"

	"gopkg.in/gographics/imagick.v3/imagick"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		os.Exit(1)
	}
}

func run(args []string) error {
	imagick.Initialize()
	defer imagick.Terminate()
	// 1. Parse CLI flags and apply env fallbacks.
	// pflag writes its own error to stderr; we just exit on failure.
	cfg, err := config.ParseFlags(args)
	if err != nil {
		return err
	}

	l := log.New(cfg.Verbosity)

	fatal := func(msg string) error {
		l.LogError(msg)
		return fmt.Errorf("%s", msg)
	}
	fatalf := func(format string, args ...any) error {
		msg := fmt.Sprintf(format, args...)
		l.LogError(msg)
		return fmt.Errorf("%s", msg)
	}

	// 2. Load and parse the scenes file.
	if cfg.ScenesFile == "" {
		return fatal("--scenes-file is required (or set SCENES_FILE)")
	}
	scenesFile, err := config.AbsPath(cfg.ScenesFile)
	if err != nil {
		return fatal(err.Error())
	}

	data, err := os.ReadFile(scenesFile)
	if err != nil {
		return fatalf("missing scenes file: %s", scenesFile)
	}

	var sf config.SceneFile
	if err := yaml.Unmarshal(data, &sf); err != nil {
		return fatalf("failed to parse scenes file: %s", err)
	}

	// 3. Apply YAML-level path/resolution overrides (CLI > YAML > env > default).
	config.ApplySceneFileOverrides(cfg, &sf, scenesFile)

	// 3.5. Load text_file content into text layers after path resolution.
	for i := range sf.Scenes {
		for j := range sf.Scenes[i].TextLayers {
			tl := &sf.Scenes[i].TextLayers[j]
			if tl.TextFile == "" {
				continue
			}
			textData, err := os.ReadFile(tl.TextFile)
			if err != nil {
				return fatalf("failed to read text_file for scene %s: %s", sf.Scenes[i].Name, tl.TextFile)
			}
			tl.Text = strings.TrimRight(string(textData), "\n")
			tl.TextFile = ""
		}
	}

	// 4. Validate/adjust preview modes.
	if cfg.ValidateOnly && cfg.ProbeRender {
		return fatal("--validate-only and --probe-render cannot be used together")
	}
	if cfg.ValidateOnly && cfg.PreviewContactSheet {
		return fatal("--validate-only and --preview-contact-sheet cannot be used together")
	}
	if cfg.ProbeRender && !cfg.CLIOutputResolutionSet {
		cfg.OutputResolution = "hd"
	}

	// 5. Resolve canvas spec.
	spec, err := canvas.SpecFromPreset(cfg.OutputResolution)
	if err != nil {
		return fatal(err.Error())
	}

	// 6. Validate settings and scene definitions.
	if err := validate.Settings(cfg, &sf); err != nil {
		return fatal(err.Error())
	}
	if err := validate.Scenes(&sf); err != nil {
		return fatal(err.Error())
	}

	// 7. Log startup info.
	l.Status(l.Info("Starting wallpaper build"))
	l.Verbose("  " + l.Muted("scenes:") + " " + l.Path(scenesFile))
	l.Verbose("  " + l.Muted("resolution:") + " " + l.Accent(cfg.OutputResolution) +
		" " + l.Muted(fmt.Sprintf("(%dx%d)", spec.W, spec.H)))
	l.Verbose("  " + l.Muted("source dir:") + " " + l.Path(cfg.SrcDir))
	l.Verbose("  " + l.Muted("output:") + " " + l.Path(cfg.OutDir))
	l.Verbose("  " + l.Muted("bg mode/style:") + " " + l.Accent(cfg.BgMode+" / "+cfg.BgStyle))
	l.Verbose("  " + l.Muted("shadow style:") + " " + l.Accent(cfg.ShadowStyle))
	if cfg.ValidateOnly {
		l.Verbose("  " + l.Muted("mode:") + " " + l.Accent("validate-only"))
	}

	l.Verbose(l.Muted("Loaded ") + l.Accent(fmt.Sprintf("%d", len(sf.Scenes))) +
		l.Muted(" scenes from ") + l.Path(scenesFile))

	// 8. Load sources and validate declared images.
	sources, err := allocate.LoadSources(cfg.SrcDir)
	if err != nil {
		return fatal(err.Error())
	}
	sourceSet := allocate.SourceSet(sources)

	l.Verbose(l.Muted("Loaded ") + l.Accent(fmt.Sprintf("%d", len(sources))) +
		l.Muted(" source images from ") + l.Path(cfg.SrcDir))

	if err := validate.DeclaredImages(&sf, sourceSet); err != nil {
		return fatal(err.Error())
	}

	// 9. Allocate sources to scenes (sequential — must not be parallelised).
	assignments, err := allocate.AllocateAll(&sf, sources)
	if err != nil {
		return fatal(err.Error())
	}

	for i := range sf.Scenes {
		l.Verbose(l.Muted("Assigned hero image set for ") + l.Scene(sf.Scenes[i].Name))
		l.Verbose(l.Muted("Assigned midground image set for ") + l.Scene(sf.Scenes[i].Name))
	}

	// 10. Validate assignments.
	heroAssigned, midAssigned := allocate.SplitAssignments(assignments)
	if err := validate.Assignments(&sf, heroAssigned, midAssigned); err != nil {
		return fatal(err.Error())
	}

	// 11. Validate-only: geometry check then exit.
	if cfg.ValidateOnly {
		warnCount := validate.CheckGeometries(&sf, spec, l)
		l.Status(
			l.Success("Validation passed") +
				l.Muted(" for ") +
				l.Accent(fmt.Sprintf("%d", len(sf.Scenes))) +
				l.Muted(" scene(s); assigned ") +
				l.Accent(fmt.Sprintf("%d", len(sources))) +
				l.Muted(" available source(s)"),
		)
		if warnCount > 0 {
			l.Status(l.Warn("Geometry warnings:") + " " + l.Accent(fmt.Sprintf("%d", warnCount)))
		}
		return nil
	}

	// Create output directory.
	if err := os.MkdirAll(cfg.OutDir, 0755); err != nil {
		return fatalf("failed to create output dir: %s", err)
	}

	// Build render config.
	rc := render.NewRenderConfig(cfg, &sf, spec)
	defer rc.Destroy()

	// Parallel scene rendering with a conservative auto worker count.
	sem := make(chan struct{}, resolveRenderWorkers(cfg.RenderWorkers))
	eg := new(errgroup.Group)
	for i := range sf.Scenes {
		i := i
		eg.Go(func() error {
			sem <- struct{}{}
			defer func() { <-sem }()
			sc := &sf.Scenes[i]
			sa := assignments[i]
			l.Verbose(l.Muted("Rendering ") + l.Scene(sc.Name))
			if err := render.ComposeScene(rc, sc, sa); err != nil {
				l.LogError(err.Error())
				return err
			}
			l.Verbose(l.Muted("Done ") + l.Scene(sc.Name))
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return fmt.Errorf("render failed")
	}

	l.Status(
		l.Success("Done") +
			l.Muted(" — rendered ") +
			l.Accent(fmt.Sprintf("%d", len(sf.Scenes))) +
			l.Muted(" scene(s) to ") +
			l.Path(cfg.OutDir),
	)
	return nil
}

func resolveRenderWorkers(requested int) int {
	if requested > 0 {
		return requested
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > 4 {
		workers = 4
	}
	if workers < 1 {
		workers = 1
	}
	return workers
}
