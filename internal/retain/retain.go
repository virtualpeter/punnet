package retain

import (
	"os"
	"path/filepath"
	"sort"
	"time"

	"punnet/internal/artifact"
	"punnet/internal/history"
	"punnet/internal/recipe"
)

const DefaultKeep = 3

// Keep is the number of local PKG builds to retain for a product.
func Keep(r *recipe.Recipe) int {
	if r != nil && r.Retain > 0 {
		return r.Retain
	}
	return DefaultKeep
}

type localPkg struct {
	Path    string
	Version string
	BuiltAt time.Time
}

// Prune deletes older PKG and sidecar files for one product ID.
// History keeps the build stats and records removed_at.
func Prune(home, pkgDir string, r *recipe.Recipe, stems []string, now time.Time) ([]string, error) {
	if r == nil {
		return nil, nil
	}
	keep := Keep(r)
	if keep < 1 {
		keep = 1
	}
	paths, err := artifact.List(pkgDir, r, stems)
	if err != nil {
		return nil, err
	}
	items := make([]localPkg, 0, len(paths))
	for _, path := range paths {
		_, version, ok := artifact.ParseName(filepath.Base(path), stems)
		if !ok {
			continue
		}
		item := localPkg{Path: path, Version: version}
		if man, err := artifact.Load(path); err == nil && !man.BuiltAt.IsZero() {
			item.BuiltAt = man.BuiltAt
		} else if info, err := os.Stat(path); err == nil {
			item.BuiltAt = info.ModTime().UTC()
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].BuiltAt.Equal(items[j].BuiltAt) {
			return items[i].BuiltAt.After(items[j].BuiltAt)
		}
		return items[i].Version > items[j].Version
	})
	if len(items) <= keep {
		return nil, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	hist, err := history.Load(home, r.ID)
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, item := range items[keep:] {
		if err := os.Remove(item.Path); err != nil && !os.IsNotExist(err) {
			return removed, err
		}
		side := artifact.SidecarPath(item.Path)
		if err := os.Remove(side); err != nil && !os.IsNotExist(err) {
			return removed, err
		}
		hist.RecordRemoved(item.Version, item.Path, now)
		removed = append(removed, item.Path)
	}
	if err := hist.Save(home); err != nil {
		return removed, err
	}
	return removed, nil
}
