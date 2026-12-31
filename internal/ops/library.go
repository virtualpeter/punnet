package ops

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"punnet/internal/hints"
	"punnet/internal/recipe"
	"punnet/internal/state"
	"punnet/internal/track"
)

// AddOpts is a library add request.
type AddOpts struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	BundleID      string           `json:"bundle_id"`
	TeamID        string           `json:"team_id"`
	Homepage      string           `json:"homepage"`
	CheckKind     string           `json:"check_kind"`
	CheckURL      string           `json:"check_url"`
	Repo          string           `json:"repo"`
	Asset         string           `json:"asset"`
	VersionPath   string           `json:"version_path"`
	DownloadPath  string           `json:"download_path"`
	VersionKey    string           `json:"version_key"`
	DownloadKey   string           `json:"download_key"`
	VersionRegex  string           `json:"version_regex"`
	DownloadRegex string           `json:"download_regex"`
	DownloadURL   string           `json:"download_url"`
	Published     string           `json:"published"`
	PackageID     string           `json:"package_id"`
	AppName       string           `json:"app_name"`
	Force         bool             `json:"force"`
	FromHint      string           `json:"from_hint"`
	Track         string           `json:"track"`
	TrackLine     string           `json:"track_line"`
	TrackLines    []string         `json:"track_lines"`
	Retain        int              `json:"retain"`
	Rewrites      []recipe.Rewrite `json:"rewrites"`
	CrateJSON     json.RawMessage  `json:"crate_json"`
}

// SetOpts is a library update request.
type SetOpts struct {
	Name          string           `json:"name"`
	BundleID      string           `json:"bundle_id"`
	TeamID        string           `json:"team_id"`
	Homepage      string           `json:"homepage"`
	CheckKind     string           `json:"check_kind"`
	CheckURL      string           `json:"check_url"`
	Repo          string           `json:"repo"`
	Asset         string           `json:"asset"`
	VersionPath   string           `json:"version_path"`
	DownloadPath  string           `json:"download_path"`
	VersionKey    string           `json:"version_key"`
	DownloadKey   string           `json:"download_key"`
	VersionRegex  string           `json:"version_regex"`
	DownloadRegex string           `json:"download_regex"`
	DownloadURL   string           `json:"download_url"`
	PackageID     string           `json:"package_id"`
	AppName       string           `json:"app_name"`
	Passthrough   bool             `json:"passthrough"`
	Track         string           `json:"track"`
	TrackLine     string           `json:"track_line"`
	TrackLines    []string         `json:"track_lines"`
	Adopt         bool             `json:"adopt"`
	Retain        *int             `json:"retain"`
	Rewrites      []recipe.Rewrite `json:"rewrites"`
	CrateJSON     json.RawMessage  `json:"crate_json"`
	Recipe        *recipe.Recipe   `json:"recipe"`
}

// LibraryItem is one family recipe plus crate.json.
type LibraryItem struct {
	Recipe    *recipe.Recipe  `json:"recipe"`
	CrateJSON json.RawMessage `json:"crate_json,omitempty"`
}

func (e *Engine) ListLibrary() ([]LibraryItem, error) {
	lib, err := e.loadLibrary()
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []LibraryItem
	for _, r := range lib {
		item := LibraryItem{Recipe: r}
		if data, err := os.ReadFile(r.CratePath()); err == nil {
			item.CrateJSON = data
		}
		out = append(out, item)
	}
	return out, nil
}

func (e *Engine) GetLibrary(id string) (*LibraryItem, error) {
	root, err := e.libraryPath()
	if err != nil {
		return nil, err
	}
	r, err := LoadFamilyRecipe(root, id)
	if err != nil {
		return nil, err
	}
	item := &LibraryItem{Recipe: r}
	if data, err := os.ReadFile(r.CratePath()); err == nil {
		item.CrateJSON = data
	}
	return item, nil
}

func ValidateCheck(r *recipe.Recipe) error {
	switch r.Check.Kind {
	case "github-releases":
		if r.Check.Repo == "" {
			return fmt.Errorf("github-releases needs repo")
		}
	case "sparkle", "xml", "json", "http":
		if r.Check.URL == "" {
			return fmt.Errorf("%s needs url", r.Check.Kind)
		}
	case "":
		return fmt.Errorf("need check")
	}
	if r.Check.Kind == "json" && r.Check.Version == "" {
		return fmt.Errorf("json check needs version-path")
	}
	if r.Check.Kind == "xml" && r.Check.VersionKey == "" && r.Check.Version == "" {
		return fmt.Errorf("xml check needs version-key")
	}
	if r.Check.Kind == "http" && r.Check.VersionRegex == "" && r.Check.Version == "" {
		return fmt.Errorf("http check needs version-regex")
	}
	return nil
}

func LoadFamilyRecipe(library, id string) (*recipe.Recipe, error) {
	if recipe.Exists(library, id) {
		return recipe.Load(filepath.Join(library, id, "recipe.json"))
	}
	lib, err := recipe.LoadLibrary(library)
	if err != nil {
		return nil, err
	}
	for _, r := range lib {
		for _, inst := range r.Expand() {
			if inst.ID == id {
				return r, nil
			}
		}
	}
	return nil, fmt.Errorf("unknown product %q", id)
}

func (e *Engine) Add(opts AddOpts) (*recipe.Recipe, error) {
	var saved *recipe.Recipe
	err := e.withLock(func() error {
		r, err := e.addLocked(opts)
		saved = r
		return err
	})
	return saved, err
}

func (e *Engine) addLocked(opts AddOpts) (*recipe.Recipe, error) {
	if err := e.refuseManagedLibrary(); err != nil {
		return nil, err
	}
	if opts.FromHint != "" {
		return e.addFromHint(opts.ID, opts.FromHint, opts.AppName, opts.PackageID, opts.Force, opts.Track, opts.TrackLine, opts.TrackLines)
	}
	if opts.ID == "" {
		return nil, fmt.Errorf("id is required")
	}
	if opts.CheckKind == "" && opts.Name == "" {
		return e.addNamed(opts.ID, opts.AppName, opts.PackageID, opts.Force, opts.Track, opts.TrackLine, opts.TrackLines)
	}
	if recipe.Exists(e.Library, opts.ID) && !opts.Force {
		return nil, fmt.Errorf("%s already exists; use force to overwrite or set", opts.ID)
	}
	r := &recipe.Recipe{
		ID:       opts.ID,
		Name:     opts.Name,
		BundleID: opts.BundleID,
		TeamID:   opts.TeamID,
		Homepage: opts.Homepage,
		Check: recipe.Check{
			Kind:          opts.CheckKind,
			URL:           opts.CheckURL,
			Repo:          opts.Repo,
			Asset:         opts.Asset,
			Version:       opts.VersionPath,
			Download:      opts.DownloadPath,
			VersionKey:    opts.VersionKey,
			DownloadKey:   opts.DownloadKey,
			VersionRegex:  opts.VersionRegex,
			DownloadRegex: opts.DownloadRegex,
			Published:     opts.Published,
		},
		Download: recipe.Download{URL: opts.DownloadURL, Rewrite: opts.Rewrites},
		Track:    recipe.Track{Within: opts.Track, Line: opts.TrackLine, Lines: opts.TrackLines},
		Retain:   opts.Retain,
	}
	if err := ValidateCheck(r); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(e.Library, 0o755); err != nil {
		return nil, err
	}
	if err := r.Save(e.Library); err != nil {
		return nil, err
	}
	if err := writeCrate(r, opts.PackageID, opts.AppName, false, opts.CrateJSON); err != nil {
		return nil, err
	}
	return r, nil
}

func writeCrate(r *recipe.Recipe, packageID, appName string, passthrough bool, raw json.RawMessage) error {
	if len(raw) > 0 {
		var manifest any
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return fmt.Errorf("crate.json: %w", err)
		}
		return recipe.WriteCrateJSON(r.Dir, manifest)
	}
	pkgID := packageID
	if pkgID == "" {
		pkgID = r.BundleID
	}
	if pkgID == "" {
		pkgID = r.ID
	}
	var manifest any
	if appName != "" {
		manifest = recipe.AppManifest(pkgID, appName)
	} else if passthrough || appName == "" {
		manifest = recipe.PassthroughManifest(pkgID)
	}
	return recipe.WriteCrateJSON(r.Dir, manifest)
}

func (e *Engine) addNamed(name, appName, packageID string, force bool, trackWithin, trackLine string, trackLines []string) (*recipe.Recipe, error) {
	indexes, err := e.loadHintIndexes()
	if err != nil {
		return nil, err
	}
	matches := hints.Search(indexes, name)
	if len(matches) == 0 {
		return nil, fmt.Errorf("no hints matched %q; run search %s, or add %s --name NAME --check KIND", name, name, hints.LibraryID(hints.Item{ID: name, Name: name}))
	}
	groups := hints.GroupMatches(matches)
	best := groups[0]
	if len(trackLines) == 0 {
		trackLines = hints.DefaultLines(best)
	}
	if promo, ok := hints.PromoteFamily(best.Best, hints.FamilyMembers(indexes, best.Best), "", trackLines); ok {
		return e.savePromoted(promo, appName, packageID, force, trackWithin, trackLine)
	}
	return e.addFromHint("", best.Best.Source+":"+best.Best.ID, appName, packageID, force, trackWithin, trackLine, trackLines)
}

func (e *Engine) addFromHint(id, ref, appName, packageID string, force bool, trackWithin, trackLine string, trackLines []string) (*recipe.Recipe, error) {
	promo, err := e.promoteHint(id, ref, trackLines)
	if err != nil {
		return nil, err
	}
	if promo.Incomplete {
		return nil, fmt.Errorf("%s cannot be added from %s: %s", promo.Recipe.ID, ref, promo.Reason)
	}
	return e.savePromoted(promo, appName, packageID, force, trackWithin, trackLine)
}

// HintPreview is a hint promotion that has not been saved to the library.
type HintPreview struct {
	Recipe     *recipe.Recipe  `json:"recipe"`
	CrateJSON  json.RawMessage `json:"crate_json,omitempty"`
	AppName    string          `json:"app_name,omitempty"`
	Incomplete bool            `json:"incomplete,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	TrackLines []string        `json:"track_lines,omitempty"`
	FromHint   string          `json:"from_hint,omitempty"`
}

// PreviewHint promotes a hint into recipe fields without writing the library.
func (e *Engine) PreviewHint(id, ref string, trackLines []string) (*HintPreview, error) {
	promo, err := e.promoteHint(id, ref, trackLines)
	if err != nil {
		return nil, err
	}
	out := &HintPreview{
		Recipe:     promo.Recipe,
		AppName:    promo.AppName,
		Incomplete: promo.Incomplete,
		Reason:     promo.Reason,
		FromHint:   ref,
	}
	if promo.Recipe != nil {
		out.TrackLines = append([]string{}, promo.Recipe.Track.Lines...)
		crate, err := suggestedCrate(promo.Recipe, promo.AppName)
		if err != nil {
			return nil, err
		}
		out.CrateJSON = crate
	}
	return out, nil
}

func (e *Engine) promoteHint(id, ref string, trackLines []string) (hints.Promotion, error) {
	source, hintID, err := hints.ParseRef(ref)
	if err != nil {
		return hints.Promotion{}, err
	}
	indexes, err := e.loadHintIndexes()
	if err != nil {
		return hints.Promotion{}, err
	}
	item, ok := indexes[source].Get(hintID)
	if !ok {
		return hints.Promotion{}, fmt.Errorf("hint %s not found; run search <name>", ref)
	}
	members := hints.FamilyMembers(indexes, item)
	if len(trackLines) == 0 {
		trackLines = hints.DefaultLines(hints.Group{Key: hints.FamilyKey(item), Lines: hints.FamilyLines(members), Best: item, Members: members})
	}
	if promo, ok := hints.PromoteFamily(item, members, id, trackLines); ok {
		return promo, nil
	}
	promo, err := hints.Promote(e.client(), item, id)
	if err != nil {
		return hints.Promotion{}, err
	}
	r := promo.Recipe
	for _, other := range hints.Related(indexes, item) {
		if other.Name != "" && (r.Name == "" || r.Name == item.Name || strings.Contains(r.Name, "2019") || strings.HasPrefix(r.Name, "MS")) {
			if strings.Contains(other.Name, " ") {
				r.Name = other.Name
			}
		}
		if promo.Incomplete {
			if otherPromo, err := hints.Promote(e.client(), other, r.ID); err == nil && !otherPromo.Incomplete {
				otherPromo.Recipe.Name = r.Name
				promo = otherPromo
				r = otherPromo.Recipe
			}
		}
	}
	return promo, nil
}

func suggestedCrate(r *recipe.Recipe, appName string) (json.RawMessage, error) {
	pkgID := r.BundleID
	if pkgID == "" {
		pkgID = r.ID
	}
	var manifest any
	if appName != "" {
		manifest = recipe.AppManifest(pkgID, appName)
	} else {
		manifest = recipe.PassthroughManifest(pkgID)
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (e *Engine) savePromoted(promo hints.Promotion, appName, packageID string, force bool, trackWithin, trackLine string) (*recipe.Recipe, error) {
	r := promo.Recipe
	if recipe.Exists(e.Library, r.ID) && !force {
		return nil, fmt.Errorf("%s already exists; use force to overwrite or set", r.ID)
	}
	if trackWithin != "" {
		r.Track.Within = trackWithin
	}
	if trackLine != "" {
		r.Track.Line = trackLine
		r.Track.Lines = nil
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(e.Library, 0o755); err != nil {
		return nil, err
	}
	if err := r.Save(e.Library); err != nil {
		return nil, err
	}
	if err := writeCrate(r, packageID, appName, false, nil); err != nil {
		return nil, err
	}
	return r, nil
}

func (e *Engine) Set(id string, opts SetOpts) (*recipe.Recipe, error) {
	var saved *recipe.Recipe
	err := e.withLock(func() error {
		r, err := e.setLocked(id, opts)
		saved = r
		return err
	})
	return saved, err
}

func (e *Engine) setLocked(id string, opts SetOpts) (*recipe.Recipe, error) {
	if err := e.refuseManagedLibrary(); err != nil {
		return nil, err
	}
	r, err := LoadFamilyRecipe(e.Library, id)
	if err != nil {
		return nil, err
	}
	if opts.Recipe != nil {
		next := *opts.Recipe
		next.ID = r.ID
		next.Dir = r.Dir
		r = &next
	}
	if opts.Name != "" {
		r.Name = opts.Name
	}
	if opts.BundleID != "" {
		r.BundleID = opts.BundleID
	}
	if opts.TeamID != "" {
		r.TeamID = opts.TeamID
	}
	if opts.Homepage != "" {
		r.Homepage = opts.Homepage
	}
	if opts.CheckKind != "" {
		r.Check.Kind = opts.CheckKind
	}
	if opts.CheckURL != "" {
		r.Check.URL = opts.CheckURL
	}
	if opts.Repo != "" {
		r.Check.Repo = opts.Repo
	}
	if opts.Asset != "" {
		r.Check.Asset = opts.Asset
	}
	if opts.VersionPath != "" {
		r.Check.Version = opts.VersionPath
	}
	if opts.DownloadPath != "" {
		r.Check.Download = opts.DownloadPath
	}
	if opts.VersionKey != "" {
		r.Check.VersionKey = opts.VersionKey
	}
	if opts.DownloadKey != "" {
		r.Check.DownloadKey = opts.DownloadKey
	}
	if opts.VersionRegex != "" {
		r.Check.VersionRegex = opts.VersionRegex
	}
	if opts.DownloadRegex != "" {
		r.Check.DownloadRegex = opts.DownloadRegex
	}
	if opts.DownloadURL != "" {
		r.Download.URL = opts.DownloadURL
	}
	if len(opts.Rewrites) > 0 {
		r.Download.Rewrite = opts.Rewrites
	}
	if opts.Track != "" {
		r.Track.Within = opts.Track
	}
	if opts.TrackLine != "" {
		r.Track.Line = opts.TrackLine
		r.Track.Lines = nil
	}
	if len(opts.TrackLines) > 0 {
		r.Track.Lines = opts.TrackLines
		r.Track.Line = ""
	}
	if opts.Retain != nil {
		r.Retain = *opts.Retain
	}
	if opts.Adopt {
		if len(r.Track.Lines) > 0 {
			return nil, fmt.Errorf("%s maintains several lines; change them with track-lines", r.ID)
		}
		st, err := state.Load(e.Home)
		if err != nil {
			return nil, err
		}
		rec, _ := st.Get(id)
		next := rec.UpstreamVersion
		if next == "" {
			next = rec.Version
		}
		if next == "" {
			return nil, fmt.Errorf("%s has no checked version to adopt; run check --id %s", id, id)
		}
		if r.Track.Within == "" || r.Track.Within == "latest" {
			return nil, fmt.Errorf("%s is tracking latest; set track major, minor, or patch before adopt", id)
		}
		r.Track.Line = track.Line(next, r.Track.Within)
	}
	if err := ValidateCheck(r); err != nil {
		return nil, err
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if err := r.Save(e.Library); err != nil {
		return nil, err
	}
	if opts.PackageID != "" || opts.AppName != "" || opts.Passthrough || len(opts.CrateJSON) > 0 {
		if err := writeCrate(r, opts.PackageID, opts.AppName, opts.Passthrough, opts.CrateJSON); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (e *Engine) Delete(id string) error {
	return e.withLock(func() error {
		if err := e.refuseManagedLibrary(); err != nil {
			return err
		}
		r, err := LoadFamilyRecipe(e.Library, id)
		if err != nil {
			return err
		}
		return os.RemoveAll(filepath.Join(e.Library, r.ID))
	})
}
