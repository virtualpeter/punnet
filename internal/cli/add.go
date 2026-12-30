package cli

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"punnet/internal/ops"
	"punnet/internal/recipe"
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
		return printAdded(cfg, ops.AddOpts{
			ID:         id,
			FromHint:   *fromHint,
			AppName:    *appName,
			PackageID:  *packageID,
			Force:      *force,
			Track:      *trackWithin,
			TrackLine:  *trackLine,
			TrackLines: parseTrackLines(*trackLines),
		})
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: punnet add <id> --name NAME --check KIND [options]")
	}
	id := fs.Arg(0)
	rew, err := parseRewrites(rewrites)
	if err != nil {
		return err
	}
	return printAdded(cfg, ops.AddOpts{
		ID:            id,
		Name:          *name,
		BundleID:      *bundleID,
		TeamID:        *teamID,
		Homepage:      *homepage,
		CheckKind:     *checkKind,
		CheckURL:      *checkURL,
		Repo:          *repo,
		Asset:         *asset,
		VersionPath:   *versionPath,
		DownloadPath:  *downloadPath,
		VersionKey:    *versionKey,
		DownloadKey:   *downloadKey,
		VersionRegex:  *versionRegex,
		DownloadRegex: *downloadRegex,
		DownloadURL:   *downloadURL,
		PackageID:     *packageID,
		AppName:       *appName,
		Force:         *force,
		Track:         *trackWithin,
		TrackLine:     *trackLine,
		TrackLines:    parseTrackLines(*trackLines),
		Rewrites:      rew,
	})
}

func printAdded(cfg config, opts ops.AddOpts) error {
	r, err := cfg.engine().Add(opts)
	if err != nil {
		return err
	}
	fmt.Printf("added %s\n", r.ID)
	if len(r.Track.Lines) > 0 {
		fmt.Printf("tracking majors: %s\n", strings.Join(r.Track.Lines, ", "))
	}
	if opts.FromHint != "" || (opts.Name == "" && opts.CheckKind == "") {
		fmt.Println("See library state with: punnet status")
		fmt.Printf("  punnet check --id %s\n", r.ID)
		fmt.Printf("  punnet build --id %s\n", r.ID)
	}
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
	rew, err := parseRewrites(rewrites)
	if err != nil {
		return err
	}
	opts := ops.SetOpts{
		Name:          *name,
		BundleID:      *bundleID,
		TeamID:        *teamID,
		Homepage:      *homepage,
		CheckKind:     *checkKind,
		CheckURL:      *checkURL,
		Repo:          *repo,
		Asset:         *asset,
		VersionPath:   *versionPath,
		DownloadPath:  *downloadPath,
		VersionKey:    *versionKey,
		DownloadKey:   *downloadKey,
		VersionRegex:  *versionRegex,
		DownloadRegex: *downloadRegex,
		DownloadURL:   *downloadURL,
		PackageID:     *packageID,
		AppName:       *appName,
		Passthrough:   *passthrough,
		Track:         *trackWithin,
		TrackLine:     *trackLine,
		TrackLines:    parseTrackLines(*trackLines),
		Adopt:         *adopt,
		Rewrites:      rew,
	}
	if *retainN >= 0 {
		opts.Retain = retainN
	}
	if _, err := cfg.engine().Set(id, opts); err != nil {
		return err
	}
	fmt.Printf("updated %s\n", id)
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
