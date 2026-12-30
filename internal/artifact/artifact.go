package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"punnet/internal/history"
	"punnet/internal/recipe"
)

const (
	OriginVendor  = "vendor"
	OriginRebuilt = "rebuilt"
)

// Scan is reserved for a later virus or enterprise check.
type Scan struct{}

// Manifest is the sidecar stored next to a PKG.
type Manifest struct {
	ID      string          `json:"id"`
	Version string          `json:"version"`
	URL     string          `json:"url,omitempty"`
	Pkg     string          `json:"pkg"`
	BuiltAt time.Time       `json:"built_at"`
	Origin  string          `json:"origin"`
	SHA256  string          `json:"sha256,omitempty"`
	Size    int64           `json:"size,omitempty"`
	Inspect history.Inspect `json:"inspect,omitempty"`
	Scan    Scan            `json:"scan"`
}

func SidecarPath(pkgPath string) string {
	return strings.TrimSuffix(pkgPath, filepath.Ext(pkgPath)) + ".json"
}

func Load(pkgPath string) (*Manifest, error) {
	data, err := os.ReadFile(SidecarPath(pkgPath))
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (m *Manifest) Save() error {
	if m.Pkg == "" {
		return fmt.Errorf("manifest missing pkg path")
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := SidecarPath(m.Pkg)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// HashFile returns the SHA-256 hex digest and size of path.
func HashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// Origin reports whether crate.json copies a vendor pkg or rebuilds from an app.
func Origin(r *recipe.Recipe) string {
	data, err := os.ReadFile(r.CratePath())
	if err != nil {
		return OriginVendor
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return OriginVendor
	}
	for key, val := range raw {
		if key == "$comment" {
			continue
		}
		if rebuiltValue(val) {
			return OriginRebuilt
		}
	}
	return OriginVendor
}

func rebuiltValue(val any) bool {
	switch t := val.(type) {
	case map[string]any:
		if app, ok := t["app"]; ok {
			return rebuiltValue(app)
		}
		if _, ok := t["src"]; ok {
			return true
		}
		if _, ok := t["dest"]; ok {
			return true
		}
		for _, child := range t {
			if rebuiltValue(child) {
				return true
			}
		}
	}
	return false
}

// FilePrefixes lists product IDs and bundle IDs used in PKG filenames.
// Older files use the product ID; new files use the bundle ID.
func FilePrefixes(lib []*recipe.Recipe) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(s string) {
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, r := range recipe.ExpandAll(lib) {
		add(r.ID)
		add(r.BundleID)
	}
	return out
}

// Owns reports whether a parsed filename prefix belongs to this recipe.
func Owns(r *recipe.Recipe, prefix string) bool {
	if r == nil || prefix == "" {
		return false
	}
	return prefix == r.ID || prefix == r.BundleID
}

// ParseName splits {stem}-{version}.pkg using known stems, longest first.
func ParseName(name string, stems []string) (stem, version string, ok bool) {
	if !strings.HasSuffix(name, ".pkg") {
		return "", "", false
	}
	base := strings.TrimSuffix(name, ".pkg")
	best := ""
	for _, cand := range stems {
		prefix := cand + "-"
		if strings.HasPrefix(base, prefix) && len(cand) > len(best) {
			best = cand
		}
	}
	if best == "" {
		return "", "", false
	}
	version = strings.TrimPrefix(base, best+"-")
	if version == "" {
		return "", "", false
	}
	return best, version, true
}

// Ensure writes a sidecar for an existing PKG when one is missing.
func Ensure(r *recipe.Recipe, version, url, pkgPath string, builtAt time.Time) (*Manifest, error) {
	if man, err := Load(pkgPath); err == nil {
		return man, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	sum, size, err := HashFile(pkgPath)
	if err != nil {
		return nil, err
	}
	if builtAt.IsZero() {
		if info, err := os.Stat(pkgPath); err == nil {
			builtAt = info.ModTime().UTC()
		} else {
			builtAt = time.Now().UTC()
		}
	}
	man := &Manifest{
		ID:      r.ID,
		Version: version,
		URL:     url,
		Pkg:     pkgPath,
		BuiltAt: builtAt.UTC(),
		Origin:  Origin(r),
		SHA256:  sum,
		Size:    size,
	}
	if err := man.Save(); err != nil {
		return nil, err
	}
	return man, nil
}

// List returns PKG paths in dir that belong to r.
func List(dir string, r *recipe.Recipe, stems []string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		got, _, ok := ParseName(e.Name(), stems)
		if !ok || !Owns(r, got) {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	return out, nil
}
