package allocate

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"collago/internal/config"
)

// SceneAssignment holds the resolved hero and midground image filenames for one scene.
type SceneAssignment struct {
	HeroImages []string
	MidImages  []string
}

// sourceStats tracks usage of a single source file.
type sourceStats struct {
	heroCount  int
	totalCount int
	lastScene  int // -1 = never used
}

// pool is the internal state for source allocation across all scenes.
type pool struct {
	sources []string // all source filenames, sorted
	stats   map[string]*sourceStats
}

// LoadSources scans srcDir for regular files and returns their sorted filenames.
// Returns an error if the directory is missing or has fewer than 12 files.
func LoadSources(srcDir string) ([]string, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, fmt.Errorf("source directory not found: %s", srcDir)
	}

	var names []string
	for _, e := range entries {
		if e.Type()&fs.ModeType == 0 { // regular file only
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	if len(names) < 12 {
		return nil, fmt.Errorf("need at least 12 source images in %s, found %d", srcDir, len(names))
	}
	return names, nil
}

// SourceSet returns a map for O(1) existence checks.
func SourceSet(sources []string) map[string]bool {
	m := make(map[string]bool, len(sources))
	for _, s := range sources {
		m[s] = true
	}
	return m
}

// AllocateAll assigns hero and midground source images to every scene in order.
// Allocation is sequential — scenes must be processed in index order so that
// the LRU / lowest-use heuristic is deterministic and matches the bash output.
func AllocateAll(sf *config.SceneFile, sources []string) ([]SceneAssignment, error) {
	p := &pool{
		sources: sources,
		stats:   make(map[string]*sourceStats, len(sources)),
	}
	for _, s := range sources {
		p.stats[s] = &sourceStats{lastScene: -1}
	}

	total := len(sources)
	assignments := make([]SceneAssignment, len(sf.Scenes))

	for i := range sf.Scenes {
		sc := &sf.Scenes[i]

		// --- heroes ---
		heroes := make([]string, 0, len(sc.HeroSlots))
		for _, img := range sc.HeroImages {
			heroes = append(heroes, img)
			recordUse(p, img, "hero", i)
		}
		for slot := len(heroes); slot < len(sc.HeroSlots); slot++ {
			startIdx := (slot*7 + i*4 + i/2) % total
			// Exclude the growing hero list and any declared mid images.
			c, err := selectPreferred(p, startIdx, heroes, sc.MidImages)
			if err != nil {
				return nil, fmt.Errorf("unable to assign hero source within wallpaper %s: %w", sc.Name, err)
			}
			heroes = append(heroes, c)
			recordUse(p, c, "hero", i)
		}

		// --- mids ---
		mids := make([]string, 0, len(sc.MidSlots))
		for _, img := range sc.MidImages {
			mids = append(mids, img)
			recordUse(p, img, "mid", i)
		}
		midIdx := i * 3
		for slot := len(mids); slot < len(sc.MidSlots); slot++ {
			startIdx := midIdx % total
			// Exclude the finalised hero list and the growing mid list.
			c, err := selectPreferred(p, startIdx, heroes, mids)
			if err != nil {
				return nil, fmt.Errorf("unable to assign midground set for %s: %w", sc.Name, err)
			}
			mids = append(mids, c)
			recordUse(p, c, "mid", i)
			midIdx += 2
		}

		assignments[i] = SceneAssignment{HeroImages: heroes, MidImages: mids}
	}

	return assignments, nil
}

// selectPreferred returns the best available source from p.sources[startIdx…]
// (wrapping), skipping any filename found in excl1 or excl2.
//
// Selection priority (matches bash select_preferred_source):
//  1. Lowest heroCount
//  2. Lowest totalCount
//  3. Lowest lastScene (LRU)
//
// Early exit when heroCount == 0 && totalCount == 0 (unused source found).
func selectPreferred(p *pool, startIdx int, excl1, excl2 []string) (string, error) {
	total := len(p.sources)
	bestCandidate := ""
	bestHero := -1
	bestTotal := -1
	bestLast := 999999

	for offset := 0; offset < total; offset++ {
		idx := (startIdx + offset) % total
		candidate := p.sources[idx]

		if contains(excl1, candidate) || contains(excl2, candidate) {
			continue
		}

		st := p.stats[candidate]
		if bestCandidate == "" ||
			st.heroCount < bestHero ||
			(st.heroCount == bestHero && st.totalCount < bestTotal) ||
			(st.heroCount == bestHero && st.totalCount == bestTotal && st.lastScene < bestLast) {
			bestCandidate = candidate
			bestHero = st.heroCount
			bestTotal = st.totalCount
			bestLast = st.lastScene
			if st.heroCount == 0 && st.totalCount == 0 {
				break // early exit: untouched source
			}
		}
	}

	if bestCandidate == "" {
		return "", fmt.Errorf("all candidates excluded")
	}
	return bestCandidate, nil
}

func contains(list []string, needle string) bool {
	for _, item := range list {
		if item == needle {
			return true
		}
	}
	return false
}

func recordUse(p *pool, source, layer string, sceneIdx int) {
	st := p.stats[source]
	st.totalCount++
	st.lastScene = sceneIdx
	if layer == "hero" {
		st.heroCount++
	}
}

// SplitAssignments converts []SceneAssignment into two parallel slices
// suitable for validate.Assignments.
func SplitAssignments(assignments []SceneAssignment) (heroes, mids [][]string) {
	heroes = make([][]string, len(assignments))
	mids = make([][]string, len(assignments))
	for i, a := range assignments {
		heroes[i] = a.HeroImages
		mids[i] = a.MidImages
	}
	return
}

// AbsSourcePath returns the full path for a source filename.
func AbsSourcePath(srcDir, name string) string {
	return filepath.Join(srcDir, name)
}
