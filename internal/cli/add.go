package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"punnet/internal/hints"
	"punnet/internal/recipe"
	"punnet/internal/state"
	"punnet/internal/track"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func cmdAdd(cfg config, args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	name := fs.String("name", "", "product display name")
	bundleID := fs.String("bundle-id", "", "bundle identifier")
	teamID := fs.String("team-id", "", "Developer ID team")
	homepage := fs.String("homepage", "", "product homepage")
	checkKind := fs.String("check", "", "github-releases, sparkle, xml, json, or http")
	checkURL := fs.String("url", "", "check or download URL")
	repo := fs.String("repo", "", "GitHub owner/repo")
	asset := fs.String("asset", "", "GitHub asset regex")
	versionPath := fs.String("version-path", "", "JSON path to the version")
	downloadPath := fs.String("download-path", "", "JSON path to the download URL")
	versionKey := fs.String("version-key", "", "XML plist key for the version")
	downloadKey := fs.String("download-key", "", "XML plist key for the download URL")
	versionRegex := fs.String("version-regex", "", "regex that captures the version")
	downloadRegex := fs.String("download-regex", "", "regex that captures the download URL")
	downloadURL := fs.String("download-url", "", "packaging URL if different from the check URL")
	packageID := fs.String("package-id", "", "crate package identifier; defaults to --bundle-id")
	appName := fs.String("app-name", "", "app bundle to rebuild from the archive, e.g. Firefox.app")
	force := fs.Bool("force", false, "overwrite an existing product")
	fromHint := fs.String("from-hint", "", "promote a hint as source:id")
	trackWithin := fs.String("track", "", "latest, major, minor, or patch")
	trackLine := fs.String("track-line", "", "version line to stay on, e.g. 5 or 5.2611")
	trackLines := fs.String("track-lines", "", "comma-separated lines to maintain together, e.g. 17,21,25")
	var rewrites stringList
	fs.Var(&rewrites, "rewrite", "download rewrite as from=to; repeatable")
	help, err := parseFlags(fs, reorderFlags(args))
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	if *fromHint != "" {
		id := ""
		if fs.NArg() == 1 {
			id = fs.Arg(0)
		} else if fs.NArg() > 1 {
			return fmt.Errorf("usage: punnet add [id] --from-hint source:id")
		}
		return addFromHint(cfg, id, *fromHint, *appName, *packageID, *force, *trackWithin, *trackLine, parseTrackLines(*trackLines))
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: punnet add <id> --name NAME --check KIND [options]")
	}
	id := fs.Arg(0)
	if *checkKind == "" && *name == "" {
		return addNamed(cfg, id, *appName, *packageID, *force, *trackWithin, *trackLine, parseTrackLines(*trackLines))
	}
	if recipe.Exists(cfg.library, id) && !*force {
		return fmt.Errorf("%s already exists; use --force to overwrite or punnet set", id)
	}
	r := &recipe.Recipe{
		ID:       id,
		Name:     *name,
		BundleID: *bundleID,
		TeamID:   *teamID,
		Homepage: *homepage,
		Check: recipe.Check{
			Kind:          *checkKind,
			URL:           *checkURL,
			Repo:          *repo,
			Asset:         *asset,
			Version:       *versionPath,
			Download:      *downloadPath,
			VersionKey:    *versionKey,
			DownloadKey:   *downloadKey,
			VersionRegex:  *versionRegex,
			DownloadRegex: *downloadRegex,
		},
		Download: recipe.Download{URL: *downloadURL},
		Track:    recipe.Track{Within: *trackWithin, Line: *trackLine, Lines: parseTrackLines(*trackLines)},
	}
	rew, err := parseRewrites(rewrites)
	if err != nil {
		return err
	}
	r.Download.Rewrite = rew
	if err := validateCheck(r); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.library, 0o755); err != nil {
		return err
	}
	if err := r.Save(cfg.library); err != nil {
		return err
	}
	pkgID := *packageID
	if pkgID == "" {
		pkgID = *bundleID
	}
	if pkgID == "" {
		pkgID = id
	}
	var manifest any
	if *appName != "" {
		manifest = recipe.AppManifest(pkgID, *appName)
	} else {
		manifest = recipe.PassthroughManifest(pkgID)
	}
	if err := recipe.WriteCrateJSON(r.Dir, manifest); err != nil {
		return err
	}
	fmt.Printf("added %s\n", id)
	return nil
}

func addNamed(cfg config, name, appName, packageID string, force bool, trackWithin, trackLine string, trackLines []string) error {
	indexes, err := loadHintIndexes(cfg)
	if err != nil {
		return err
	}
	matches := hints.Search(indexes, name)
	if len(matches) == 0 {
		return fmt.Errorf("no hints matched %q; run punnet search %s, or punnet add %s --name NAME --check KIND", name, name, hints.LibraryID(hints.Item{ID: name, Name: name}))
	}
	groups := hints.GroupMatches(matches)
	best := groups[0]
	if len(trackLines) == 0 {
		trackLines = hints.DefaultLines(best)
	}
	if promo, ok := hints.PromoteFamily(best.Best, hints.FamilyMembers(indexes, best.Best), "", trackLines); ok {
		return savePromoted(cfg, promo, appName, packageID, force, trackWithin, trackLine, best.Members)
	}
	return addFromHint(cfg, "", best.Best.Source+":"+best.Best.ID, appName, packageID, force, trackWithin, trackLine, trackLines)
}

func loadHintIndexes(cfg config) (map[string]*hints.Index, error) {
	indexes, err := hints.LoadAll(cfg.home)
	if err != nil {
		return nil, err
	}
	if hints.NeedsImport(indexes) {
		if err := importMissingHints(cfg, indexes); err != nil && hints.Empty(indexes) {
			return nil, err
		}
		indexes, err = hints.LoadAll(cfg.home)
		if err != nil {
			return nil, err
		}
	}
	return indexes, nil
}

func addFromHint(cfg config, id, ref, appName, packageID string, force bool, trackWithin, trackLine string, trackLines []string) error {
	source, hintID, err := hints.ParseRef(ref)
	if err != nil {
		return err
	}
	indexes, err := loadHintIndexes(cfg)
	if err != nil {
		return err
	}
	item, ok := indexes[source].Get(hintID)
	if !ok {
		return fmt.Errorf("hint %s not found; run punnet search <name>", ref)
	}
	members := hints.FamilyMembers(indexes, item)
	if len(trackLines) == 0 {
		trackLines = hints.DefaultLines(hints.Group{Key: hints.FamilyKey(item), Lines: hints.FamilyLines(members), Best: item, Members: members})
	}
	if promo, ok := hints.PromoteFamily(item, members, id, trackLines); ok {
		return savePromoted(cfg, promo, appName, packageID, force, trackWithin, trackLine, members)
	}
	promo, err := hints.Promote(cfg.client, item, id)
	if err != nil {
		return err
	}
	r := promo.Recipe
	for _, other := range hints.Related(indexes, item) {
		if other.Name != "" && (r.Name == "" || r.Name == item.Name || strings.Contains(r.Name, "2019") || strings.HasPrefix(r.Name, "MS")) {
			if strings.Contains(other.Name, " ") {
				r.Name = other.Name
			}
		}
		if promo.Incomplete {
			if otherPromo, err := hints.Promote(cfg.client, other, r.ID); err == nil && !otherPromo.Incomplete {
				otherPromo.Recipe.Name = r.Name
				promo = otherPromo
				r = otherPromo.Recipe
			}
		}
	}
	if promo.Incomplete {
		return fmt.Errorf("%s cannot be added from %s: %s\nadd it with punnet add %s --name %q --check ...", r.ID, ref, promo.Reason, r.ID, r.Name)
	}
	return savePromoted(cfg, promo, appName, packageID, force, trackWithin, trackLine, nil)
}

func savePromoted(cfg config, promo hints.Promotion, appName, packageID string, force bool, trackWithin, trackLine string, members []hints.Item) error {
	r := promo.Recipe
	if recipe.Exists(cfg.library, r.ID) && !force {
		return fmt.Errorf("%s already exists; use --force to overwrite or punnet set", r.ID)
	}
	if trackWithin != "" {
		r.Track.Within = trackWithin
	}
	if trackLine != "" {
		r.Track.Line = trackLine
		r.Track.Lines = nil
	}
	if err := r.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.library, 0o755); err != nil {
		return err
	}
	if err := r.Save(cfg.library); err != nil {
		return err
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
	} else {
		manifest = recipe.PassthroughManifest(pkgID)
	}
	if err := recipe.WriteCrateJSON(r.Dir, manifest); err != nil {
		return err
	}
	fmt.Printf("added %s\n", r.ID)
	if len(r.Track.Lines) > 0 {
		fmt.Printf("tracking majors: %s\n", strings.Join(r.Track.Lines, ", "))
		if available := hints.FamilyLines(members); len(available) > len(r.Track.Lines) {
			fmt.Printf("other majors: %s\n", strings.Join(available, ", "))
			fmt.Printf("  punnet set %s --track-lines %s\n", r.ID, strings.Join(available, ","))
		}
	}
	fmt.Println("See library state with: punnet status")
	fmt.Printf("  punnet check --id %s\n", r.ID)
	fmt.Printf("  punnet build --id %s\n", r.ID)
	return nil
}

func cmdSet(cfg config, args []string) error {
	fs := flag.NewFlagSet("set", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	name := fs.String("name", "", "product display name")
	bundleID := fs.String("bundle-id", "", "bundle identifier")
	teamID := fs.String("team-id", "", "Developer ID team")
	homepage := fs.String("homepage", "", "product homepage")
	checkKind := fs.String("check", "", "github-releases, sparkle, xml, json, or http")
	checkURL := fs.String("url", "", "check or download URL")
	repo := fs.String("repo", "", "GitHub owner/repo")
	asset := fs.String("asset", "", "GitHub asset regex")
	versionPath := fs.String("version-path", "", "JSON path to the version")
	downloadPath := fs.String("download-path", "", "JSON path to the download URL")
	versionKey := fs.String("version-key", "", "XML plist key for the version")
	downloadKey := fs.String("download-key", "", "XML plist key for the download URL")
	versionRegex := fs.String("version-regex", "", "regex that captures the version")
	downloadRegex := fs.String("download-regex", "", "regex that captures the download URL")
	downloadURL := fs.String("download-url", "", "packaging URL if different from the check URL")
	packageID := fs.String("package-id", "", "crate package identifier")
	appName := fs.String("app-name", "", "app bundle to rebuild from the archive")
	passthrough := fs.Bool("passthrough", false, "write a vendor-pkg crate.json")
	trackWithin := fs.String("track", "", "latest, major, minor, or patch")
	trackLine := fs.String("track-line", "", "version line to stay on, e.g. 5 or 5.2611")
	trackLines := fs.String("track-lines", "", "comma-separated lines to maintain together, e.g. 17,21,25")
	adopt := fs.Bool("adopt", false, "move the tracked line to the latest upstream version")
	retainN := fs.Int("retain", -1, "local PKG builds to keep; default 3")
	var rewrites stringList
	fs.Var(&rewrites, "rewrite", "download rewrite as from=to; repeatable")
	help, err := parseFlags(fs, reorderFlags(args))
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: punnet set <id> [options]")
	}
	id := fs.Arg(0)
	r, err := loadFamilyRecipe(cfg.library, id)
	if err != nil {
		return err
	}
	if *name != "" {
		r.Name = *name
	}
	if *bundleID != "" {
		r.BundleID = *bundleID
	}
	if *teamID != "" {
		r.TeamID = *teamID
	}
	if *homepage != "" {
		r.Homepage = *homepage
	}
	if *checkKind != "" {
		r.Check.Kind = *checkKind
	}
	if *checkURL != "" {
		r.Check.URL = *checkURL
	}
	if *repo != "" {
		r.Check.Repo = *repo
	}
	if *asset != "" {
		r.Check.Asset = *asset
	}
	if *versionPath != "" {
		r.Check.Version = *versionPath
	}
	if *downloadPath != "" {
		r.Check.Download = *downloadPath
	}
	if *versionKey != "" {
		r.Check.VersionKey = *versionKey
	}
	if *downloadKey != "" {
		r.Check.DownloadKey = *downloadKey
	}
	if *versionRegex != "" {
		r.Check.VersionRegex = *versionRegex
	}
	if *downloadRegex != "" {
		r.Check.DownloadRegex = *downloadRegex
	}
	if *downloadURL != "" {
		r.Download.URL = *downloadURL
	}
	if len(rewrites) > 0 {
		rew, err := parseRewrites(rewrites)
		if err != nil {
			return err
		}
		r.Download.Rewrite = rew
	}
	if *trackWithin != "" {
		r.Track.Within = *trackWithin
	}
	if *trackLine != "" {
		r.Track.Line = *trackLine
		r.Track.Lines = nil
	}
	if *trackLines != "" {
		r.Track.Lines = parseTrackLines(*trackLines)
		r.Track.Line = ""
	}
	if *retainN >= 0 {
		r.Retain = *retainN
	}
	if *adopt {
		if len(r.Track.Lines) > 0 {
			return fmt.Errorf("%s maintains several lines; change them with --track-lines", r.ID)
		}
		st, err := state.Load(cfg.home)
		if err != nil {
			return err
		}
		rec, _ := st.Get(id)
		next := rec.UpstreamVersion
		if next == "" {
			next = rec.Version
		}
		if next == "" {
			return fmt.Errorf("%s has no checked version to adopt; run punnet check --id %s", id, id)
		}
		if r.Track.Within == "" || r.Track.Within == "latest" {
			return fmt.Errorf("%s is tracking latest; set --track major, minor, or patch before --adopt", id)
		}
		r.Track.Line = track.Line(next, r.Track.Within)
	}
	if err := validateCheck(r); err != nil {
		return err
	}
	if err := r.Validate(); err != nil {
		return err
	}
	if err := r.Save(cfg.library); err != nil {
		return err
	}
	if *packageID != "" || *appName != "" || *passthrough {
		pkgID := *packageID
		if pkgID == "" {
			pkgID = r.BundleID
		}
		if pkgID == "" {
			pkgID = r.ID
		}
		var manifest any
		if *appName != "" {
			manifest = recipe.AppManifest(pkgID, *appName)
		} else {
			manifest = recipe.PassthroughManifest(pkgID)
		}
		if err := recipe.WriteCrateJSON(r.Dir, manifest); err != nil {
			return err
		}
	}
	fmt.Printf("updated %s\n", id)
	return nil
}

func validateCheck(r *recipe.Recipe) error {
	switch r.Check.Kind {
	case "github-releases":
		if r.Check.Repo == "" {
			return fmt.Errorf("github-releases needs --repo")
		}
	case "sparkle", "xml", "json", "http":
		if r.Check.URL == "" {
			return fmt.Errorf("%s needs --url", r.Check.Kind)
		}
	case "":
		return fmt.Errorf("need --check")
	}
	if r.Check.Kind == "json" && r.Check.Version == "" {
		return fmt.Errorf("json check needs --version-path")
	}
	if r.Check.Kind == "xml" && r.Check.VersionKey == "" && r.Check.Version == "" {
		return fmt.Errorf("xml check needs --version-key")
	}
	if r.Check.Kind == "http" && r.Check.VersionRegex == "" && r.Check.Version == "" {
		return fmt.Errorf("http check needs --version-regex")
	}
	return nil
}

func parseTrackLines(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func loadFamilyRecipe(library, id string) (*recipe.Recipe, error) {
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

func parseRewrites(vals []string) ([]recipe.Rewrite, error) {
	var out []recipe.Rewrite
	for _, v := range vals {
		from, to, ok := strings.Cut(v, "=")
		if !ok || from == "" {
			return nil, fmt.Errorf("rewrite %q must be from=to", v)
		}
		out = append(out, recipe.Rewrite{From: from, To: to})
	}
	return out, nil
}

// reorderFlags moves flags ahead of positional args so
// `punnet add firefox --name Firefox` works with the flag package.
func reorderFlags(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				// Boolean flags have no value. Known bools:
				switch strings.TrimLeft(a, "-") {
				case "force", "passthrough", "refresh", "adopt":
				default:
					flags = append(flags, args[i+1])
					i++
				}
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}
