package recipe

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	CurationCatalog = "catalog"
	CurationWanted  = "wanted"
	CurationHeld    = "held"
	CurationIgnored = "ignored"
)

var idPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Recipe is the curated record for one product.
type Recipe struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	BundleID string            `json:"bundle_id,omitempty"`
	TeamID   string            `json:"team_id,omitempty"`
	Homepage string            `json:"homepage,omitempty"`
	Curation string            `json:"curation"`
	Check    Check             `json:"check,omitempty"`
	Download Download          `json:"download,omitempty"`
	Hints    map[string]string `json:"hints,omitempty"`
	Dir      string            `json:"-"`
}

// Check describes how to learn the current upstream version.
type Check struct {
	Kind              string `json:"kind,omitempty"`
	URL               string `json:"url,omitempty"`
	Repo              string `json:"repo,omitempty"`
	Asset             string `json:"asset,omitempty"`
	Version           string `json:"version,omitempty"`
	Download          string `json:"download,omitempty"`
	VersionKey        string `json:"version_key,omitempty"`
	DownloadKey       string `json:"download_key,omitempty"`
	VersionRegex      string `json:"version_regex,omitempty"`
	DownloadRegex     string `json:"download_regex,omitempty"`
	IncludePrerelease bool   `json:"include_prereleases,omitempty"`
}

// Download is the packaging source after a version is known.
type Download struct {
	URL     string    `json:"url,omitempty"`
	Rewrite []Rewrite `json:"rewrite,omitempty"`
}

// Rewrite replaces text in a resolved download URL.
type Rewrite struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func ValidCuration(s string) bool {
	switch s {
	case CurationCatalog, CurationWanted, CurationHeld, CurationIgnored:
		return true
	default:
		return false
	}
}

func ValidCheckKind(s string) bool {
	switch s {
	case "", "github-releases", "sparkle", "xml", "json", "http":
		return true
	default:
		return false
	}
}

// Load reads one recipe.json file.
func Load(path string) (*Recipe, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r Recipe
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	r.Dir = filepath.Dir(path)
	if err := r.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &r, nil
}

// LoadLibrary reads every library/<id>/recipe.json under root.
func LoadLibrary(root string) ([]*Recipe, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []*Recipe
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		path := filepath.Join(root, e.Name(), "recipe.json")
		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		r, err := Load(path)
		if err != nil {
			return nil, err
		}
		if r.ID != e.Name() {
			return nil, fmt.Errorf("%s: id %q does not match directory %q", path, r.ID, e.Name())
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (r *Recipe) Validate() error {
	if r.ID == "" {
		return fmt.Errorf("id is required")
	}
	if !idPattern.MatchString(r.ID) {
		return fmt.Errorf("id %q must be lowercase kebab-case", r.ID)
	}
	if r.Name == "" {
		return fmt.Errorf("name is required")
	}
	if !ValidCuration(r.Curation) {
		return fmt.Errorf("curation %q is not catalog, wanted, held, or ignored", r.Curation)
	}
	if !ValidCheckKind(r.Check.Kind) {
		return fmt.Errorf("check kind %q is not supported", r.Check.Kind)
	}
	if r.Curation == CurationWanted && r.Check.Kind == "" {
		return fmt.Errorf("wanted products need a check kind")
	}
	if r.Check.VersionRegex != "" {
		if _, err := regexp.Compile(r.Check.VersionRegex); err != nil {
			return fmt.Errorf("version_regex: %w", err)
		}
	}
	if r.Check.DownloadRegex != "" {
		if _, err := regexp.Compile(r.Check.DownloadRegex); err != nil {
			return fmt.Errorf("download_regex: %w", err)
		}
	}
	if r.Check.Asset != "" {
		if _, err := regexp.Compile(r.Check.Asset); err != nil {
			return fmt.Errorf("asset: %w", err)
		}
	}
	return nil
}

func (r *Recipe) Hint(source string) string {
	if r.Hints == nil {
		return ""
	}
	return r.Hints[source]
}

// ApplyRewrites applies download rewrite rules to a URL.
func (r *Recipe) ApplyRewrites(u string) string {
	for _, rw := range r.Download.Rewrite {
		u = strings.ReplaceAll(u, rw.From, rw.To)
	}
	return u
}

// ResolveDownload picks the URL crate would later fetch.
func (r *Recipe) ResolveDownload(version, checkedURL string) string {
	u := checkedURL
	if r.Download.URL != "" {
		u = r.Download.URL
	}
	u = strings.ReplaceAll(u, "{version}", version)
	return r.ApplyRewrites(u)
}
