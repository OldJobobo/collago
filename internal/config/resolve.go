package config

import (
	"os"
	"path/filepath"
)

// ApplySceneFileOverrides folds YAML-level values into cfg for the three
// fields that support CLI > YAML > env precedence: output-resolution, src-dir,
// out-dir. Only applied when the corresponding CLI flag was not set.
func ApplySceneFileOverrides(cfg *CLIConfig, sf *SceneFile, scenesFile string) {
	if !cfg.CLIOutputResolutionSet && sf.OutputResolution != "" {
		cfg.OutputResolution = sf.OutputResolution
	}
	if !cfg.CLISrcDirSet && sf.SrcDir != "" {
		cfg.SrcDir = resolveRelPath(scenesFile, sf.SrcDir)
	}
	if !cfg.CLIOutDirSet && sf.OutDir != "" {
		cfg.OutDir = resolveRelPath(scenesFile, sf.OutDir)
	}
	for i := range sf.Scenes {
		for j := range sf.Scenes[i].TextLayers {
			tl := &sf.Scenes[i].TextLayers[j]
			if tl.TextFile != "" {
				tl.TextFile = resolveRelPath(scenesFile, tl.TextFile)
			}
		}
	}
}

// resolveRelPath resolves rawPath relative to the directory of baseFile.
// Absolute paths are returned unchanged.
func resolveRelPath(baseFile, rawPath string) string {
	if rawPath == "" || filepath.IsAbs(rawPath) {
		return rawPath
	}
	return filepath.Join(filepath.Dir(baseFile), rawPath)
}

// AbsPath returns the absolute form of path, resolving relative paths against cwd.
func AbsPath(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return filepath.Join(cwd, path), nil
}
