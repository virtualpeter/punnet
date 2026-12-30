package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"punnet/internal/artifact"
	"punnet/internal/history"
	"punnet/internal/recipe"
	"punnet/internal/state"
)

// Package is one local PKG still on disk for a product.
type Package struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Version string    `json:"version"`
	BuiltAt time.Time `json:"built_at,omitzero"`
	Origin  string    `json:"origin,omitempty"`
	SHA256  string    `json:"sha256,omitempty"`
	Size    int64     `json:"size,omitempty"`
	Latest  bool      `json:"latest,omitempty"`
}

func (e *Engine) matchingRecipes(id string) ([]*recipe.Recipe, []*recipe.Recipe, error) {
	lib, err := e.loadLibrary()
	if err != nil {
		return nil, nil, err
	}
	var matched []*recipe.Recipe
	for _, r := range recipe.ExpandAll(lib) {
		if r.Matches(id) {
			matched = append(matched, r)
		}
	}
	if len(matched) == 0 {
		return nil, nil, fmt.Errorf("unknown product %q", id)
	}
	return lib, matched, nil
}

func validPkgName(name string) bool {
	if name == "" || name != filepath.Base(name) {
		return false
	}
	if strings.Contains(name, "..") || strings.HasPrefix(name, ".") {
		return false
	}
	return strings.HasSuffix(name, ".pkg")
}

func samePkgPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	return filepath.Base(a) == filepath.Base(b)
}

func packageFromPath(r *recipe.Recipe, path string, stems []string, latestPath string) (Package, bool) {
	name := filepath.Base(path)
	stem, version, ok := artifact.ParseName(name, stems)
	if !ok || !artifact.Owns(r, stem) {
		return Package{}, false
	}
	item := Package{
		ID:      r.ID,
		Name:    name,
		Version: version,
		Latest:  samePkgPath(path, latestPath),
	}
	if man, err := artifact.Load(path); err == nil {
		if man.Version != "" {
			item.Version = man.Version
		}
		item.BuiltAt = man.BuiltAt
		item.Origin = man.Origin
		item.SHA256 = man.SHA256
		item.Size = man.Size
	}
	if item.BuiltAt.IsZero() || item.Size == 0 {
		if info, err := os.Stat(path); err == nil {
			if item.BuiltAt.IsZero() {
				item.BuiltAt = info.ModTime().UTC()
			}
			if item.Size == 0 {
				item.Size = info.Size()
			}
		}
	}
	return item, true
}

// Packages lists local PKGs for a product ID or family parent.
func (e *Engine) Packages(id string) ([]Package, error) {
	lib, matched, err := e.matchingRecipes(id)
	if err != nil {
		return nil, err
	}
	if err := e.withLock(func() error {
		return e.BackfillLibrary(lib, e.PkgDir())
	}); err != nil {
		return nil, err
	}
	st, err := state.Load(e.Home)
	if err != nil {
		return nil, err
	}
	stems := filePrefixes(lib)
	var out []Package
	for _, r := range matched {
		rec, _ := st.Get(r.ID)
		paths, err := artifact.List(e.PkgDir(), r, stems)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			item, ok := packageFromPath(r, path, stems, rec.BuiltPath)
			if !ok {
				continue
			}
			out = append(out, item)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		if !out[i].BuiltAt.Equal(out[j].BuiltAt) {
			return out[i].BuiltAt.After(out[j].BuiltAt)
		}
		return out[i].Version > out[j].Version
	})
	return out, nil
}

// PackageFile returns the local PKG or sidecar path for a product package.
func (e *Engine) PackageFile(id, name string, sidecar bool) (string, error) {
	if !validPkgName(name) {
		return "", fmt.Errorf("invalid package name")
	}
	lib, matched, err := e.matchingRecipes(id)
	if err != nil {
		return "", err
	}
	stems := filePrefixes(lib)
	stem, _, ok := artifact.ParseName(name, stems)
	if !ok {
		return "", fmt.Errorf("unknown package %q", name)
	}
	owned := false
	for _, r := range matched {
		if artifact.Owns(r, stem) {
			owned = true
			break
		}
	}
	if !owned {
		return "", fmt.Errorf("unknown package %q", name)
	}
	path := filepath.Join(e.PkgDir(), name)
	if sidecar {
		path = artifact.SidecarPath(path)
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("unknown package %q", name)
		}
		return "", err
	}
	return path, nil
}

// DeletePackage removes one local PKG and sidecar, records the removal, and
// retargets latest when the deleted file was the current build.
func (e *Engine) DeletePackage(id, name string) error {
	if !validPkgName(name) {
		return fmt.Errorf("invalid package name")
	}
	lib, matched, err := e.matchingRecipes(id)
	if err != nil {
		return err
	}
	return e.withLock(func() error {
		stems := filePrefixes(lib)
		stem, version, ok := artifact.ParseName(name, stems)
		if !ok {
			return fmt.Errorf("unknown package %q", name)
		}
		var owner *recipe.Recipe
		for _, r := range matched {
			if artifact.Owns(r, stem) {
				owner = r
				break
			}
		}
		if owner == nil {
			return fmt.Errorf("unknown package %q", name)
		}
		path := filepath.Join(e.PkgDir(), name)
		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("unknown package %q", name)
			}
			return err
		}
		if man, err := artifact.Load(path); err == nil && man.Version != "" {
			version = man.Version
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		side := artifact.SidecarPath(path)
		if err := os.Remove(side); err != nil && !os.IsNotExist(err) {
			return err
		}
		now := time.Now().UTC()
		hist, err := history.Load(e.Home, owner.ID)
		if err != nil {
			return err
		}
		hist.RecordRemoved(version, path, now)
		if err := hist.Save(e.Home); err != nil {
			return err
		}
		st, err := state.Load(e.Home)
		if err != nil {
			return err
		}
		rec, _ := st.Get(owner.ID)
		if !samePkgPath(rec.BuiltPath, path) {
			return nil
		}
		remaining, err := artifact.List(e.PkgDir(), owner, stems)
		if err != nil {
			return err
		}
		nextPath, nextVersion, nextAt, nextURL := newestLocal(remaining, stems)
		rec.BuiltPath = nextPath
		rec.BuiltVersion = nextVersion
		rec.BuiltAt = nextAt
		rec.BuiltURL = nextURL
		st.Put(owner.ID, rec)
		return st.Save(e.Home)
	})
}

func newestLocal(paths []string, stems []string) (path, version string, builtAt time.Time, url string) {
	type item struct {
		path    string
		version string
		builtAt time.Time
		url     string
	}
	var items []item
	for _, p := range paths {
		_, ver, ok := artifact.ParseName(filepath.Base(p), stems)
		if !ok {
			continue
		}
		it := item{path: p, version: ver}
		if man, err := artifact.Load(p); err == nil {
			if man.Version != "" {
				it.version = man.Version
			}
			it.builtAt = man.BuiltAt
			it.url = man.URL
		}
		if it.builtAt.IsZero() {
			if info, err := os.Stat(p); err == nil {
				it.builtAt = info.ModTime().UTC()
			}
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return "", "", time.Time{}, ""
	}
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].builtAt.Equal(items[j].builtAt) {
			return items[i].builtAt.After(items[j].builtAt)
		}
		return items[i].version > items[j].version
	})
	best := items[0]
	return best.path, best.version, best.builtAt, best.url
}
