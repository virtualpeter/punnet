package recipe

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

var idPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Recipe is one app in the library.
type Recipe struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	BundleID string            `json:"bundle_id,omitempty"`
	TeamID   string            `json:"team_id,omitempty"`
	Homepage string            `json:"homepage,omitempty"`
	Check    Check             `json:"check,omitempty"`
	Download Download          `json:"download,omitempty"`
	Track    Track             `json:"track,omitempty"`
	Hints    map[string]string `json:"hints,omitempty"`
	Retain   int               `json:"retain,omitempty"`
	Dir      string            `json:"-"`
	Parent   string            `json:"-"`
}

// Track says which upstream version changes this library app will follow.
type Track struct {
	Within string   `json:"within,omitempty"`
	Line   string   `json:"line,omitempty"`
	Lines  []string `json:"lines,omitempty"`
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
	Published         string `json:"published,omitempty"`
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
	if !ValidCheckKind(r.Check.Kind) {
		return fmt.Errorf("check kind %q is not supported", r.Check.Kind)
	}
	if r.Check.Kind == "" {
		return fmt.Errorf("check kind is required")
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
	if !ValidTrackWithin(r.Track.Within) {
		return fmt.Errorf("track within %q is not supported", r.Track.Within)
	}
	if r.Track.Line != "" && len(r.Track.Lines) > 0 {
		return fmt.Errorf("track cannot set both line and lines")
	}
	if len(r.Track.Lines) > 0 && !r.Track.Active() {
		return fmt.Errorf("track lines need within major, minor, or patch")
	}
	seen := map[string]bool{}
	for _, line := range r.Track.Lines {
		if strings.TrimSpace(line) == "" {
			return fmt.Errorf("track lines cannot be empty")
		}
		if seen[line] {
			return fmt.Errorf("duplicate track line %q", line)
		}
		seen[line] = true
	}
	if r.Retain < 0 {
		return fmt.Errorf("retain must be at least 1, or omitted for the default of 3")
	}
	return nil
}

func ValidTrackWithin(s string) bool {
	switch s {
	case "", "latest", "major", "minor", "patch":
		return true
	default:
		return false
	}
}

func (t Track) Active() bool {
	switch t.Within {
	case "major", "minor", "patch":
		return true
	default:
		return false
	}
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
	u = strings.ReplaceAll(u, "{line}", r.Track.Line)
	u = ResolveArch(u)
	return r.ApplyRewrites(u)
}

// ResolveArch replaces recipe CPU markers with the host architecture token.
func ResolveArch(s string) string {
	arch := "aarch64"
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "386" {
		arch = "x64"
	}
	s = strings.ReplaceAll(s, "{arch}", arch)
	s = strings.ReplaceAll(s, "${cpu_arch}", arch)
	return s
}

// CratePath is the applecrate manifest beside recipe.json.
func (r *Recipe) CratePath() string {
	return filepath.Join(r.Dir, "crate.json")
}

// RenderCrateJSON substitutes {version}, {url}, and {line} in a crate manifest.
func RenderCrateJSON(src []byte, version, url, line string) []byte {
	s := string(src)
	s = strings.ReplaceAll(s, "{version}", version)
	s = strings.ReplaceAll(s, "{url}", url)
	s = strings.ReplaceAll(s, "{line}", line)
	return []byte(s)
}

// LoadCrateJSON reads and renders the product crate.json.
func (r *Recipe) LoadCrateJSON(version, url string) ([]byte, error) {
	data, err := os.ReadFile(r.CratePath())
	if err != nil {
		return nil, err
	}
	return RenderCrateJSON(data, version, url, r.Track.Line), nil
}
