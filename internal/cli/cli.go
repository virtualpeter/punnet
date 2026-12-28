package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"punnet/internal/build"
	"punnet/internal/check"
	"punnet/internal/drift"
	"punnet/internal/fetch"
	"punnet/internal/hints"
	"punnet/internal/paths"
	"punnet/internal/recipe"
	"punnet/internal/state"
	"punnet/internal/track"
)

type config struct {
	library string
	home    string
	client  *fetch.Client
}

func Run(args []string, version string) error {
	if len(args) == 0 {
		usage()
		return fmt.Errorf("missing command")
	}
	switch args[0] {
	case "-h", "--help", "help":
		usage()
		return nil
	case "-v", "--version", "version":
		fmt.Printf("punnet %s\n", version)
		return nil
	}

	cfg := config{
		library: paths.Library(),
		home:    paths.Home(),
		client:  fetch.New(),
	}

	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "import":
		return cmdImport(cfg, rest)
	case "search":
		return cmdSearch(cfg, rest)
	case "add":
		return cmdAdd(cfg, rest)
	case "set":
		return cmdSet(cfg, rest)
	case "catalog", "wanted", "status", "list":
		return cmdStatus(cfg, rest)
	case "show":
		return cmdShow(cfg, rest)
	case "check":
		return cmdCheck(cfg, rest)
	case "build":
		return cmdBuild(cfg, rest)
	case "hints":
		return cmdHints(cfg, rest)
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `Usage: punnet [COMMAND] [ARGS...]

Commands:
  import    Refresh a hint index from Homebrew, Installomator, or AutoPkg
  search    Find hint matches for a product name
  add       Add a product to the library
  set       Change a product already in the library
  status    List library apps and their version/build state
  show      Show one library app
  check     Poll library apps for new upstream versions
  build     Build library apps, or one app with --id
  hints     Optional: compare library apps with community catalogs
  version   Print the punnet version

See the apps you care about:
  punnet status
  punnet check --id santa
  punnet build --id santa

Add a GitHub product:
  punnet add santa --name Santa --check github-releases --repo northpolesec/santa --asset '^santa-[0-9.]+\\.dmg$' --bundle-id com.northpolesec.santa

Add an app rebuilt from a disk image:
  punnet add google-chrome --name 'Google Chrome' --check json --url https://example.com/version.json --version-path version --download-url https://example.com/chrome.dmg --app-name 'Google Chrome.app' --bundle-id com.google.Chrome

Change an app already in the library:
  punnet set santa --app-name Santa.app
  punnet set microsoft-company-portal --track major
  punnet set microsoft-company-portal --adopt
  punnet set amazon-corretto --track major --track-lines 17,21,25

Find hints, then add one:
  punnet search santa
  punnet add santa
  punnet search amazon corretto
  punnet add amazon-corretto

Environment:
  PUNNET_LIBRARY         Recipe library directory (default: ./library, or library beside the punnet binary)
  PUNNET_HOME            State, hint indexes, and PKGs (default: ~/.local/share/punnet)
  PUNNET_GITHUB_TOKEN    GitHub token for release checks
  GITHUB_TOKEN           Fallback GitHub token
  CRATE                  Path to the crate binary
  PUNNET_HOMEBREW_URL    Override Homebrew cask API URL
  PUNNET_INSTALLOMATOR_URL
  PUNNET_AUTOPKG_URL

`)
}

func cmdImport(cfg config, args []string) error {
	from, rest, err := takeFlag(args, "from")
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return fmt.Errorf("usage: punnet import homebrew|installomator|autopkg [--from PATH]")
	}
	source := rest[0]
	var idx *hints.Index
	switch source {
	case hints.SourceHomebrew:
		idx, err = hints.ImportHomebrew(cfg.client, from)
	case hints.SourceInstallomator:
		idx, err = hints.ImportInstallomator(cfg.client, from)
	case hints.SourceAutoPkg:
		idx, err = hints.ImportAutoPkg(cfg.client, from)
	default:
		return fmt.Errorf("unknown import source %q", source)
	}
	if err != nil {
		return err
	}
	if err := idx.Save(cfg.home); err != nil {
		return err
	}
	fmt.Printf("imported %d %s hints\n", len(idx.Items), source)
	return nil
}

func cmdStatus(cfg config, args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	lib, err := recipe.LoadLibrary(cfg.library)
	if err != nil {
		if os.IsNotExist(err) {
			printEmptyLibrary()
			return nil
		}
		return err
	}
	st, err := state.Load(cfg.home)
	if err != nil {
		return err
	}
	if len(lib) == 0 {
		printEmptyLibrary()
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tVERSION\tCHECKED\tBUILT\tSTATE")
	for _, r := range recipe.ExpandAll(lib) {
		rec, _ := st.Get(r.ID)
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			r.ID, r.Name, dash(rec.Version), checkedAt(rec), dash(rec.BuiltVersion), productState(r, rec))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Println("Build one product with: punnet build --id <id>")
	return nil
}

func checkedAt(rec state.Record) string {
	if rec.CheckedAt.IsZero() {
		return "-"
	}
	return rec.CheckedAt.UTC().Format(time.RFC3339)
}

func productState(r *recipe.Recipe, rec state.Record) string {
	if rec.BuildError != "" {
		return "build error"
	}
	if rec.Error != "" {
		return "check error"
	}
	if r.Check.Kind == "" {
		return "needs check"
	}
	if rec.Version == "" {
		if rec.Held {
			return "held"
		}
		return "unchecked"
	}
	if rec.Held {
		return "held"
	}
	if rec.BuiltVersion == rec.Version && rec.BuiltPath != "" {
		return "built"
	}
	return "ready"
}

func cmdShow(cfg config, args []string) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: punnet show <id>")
	}
	id := fs.Arg(0)
	lib, err := recipe.LoadLibrary(cfg.library)
	if err != nil {
		return err
	}
	var found *recipe.Recipe
	var family *recipe.Recipe
	for _, r := range lib {
		if r.ID == id {
			family = r
			found = r
			break
		}
		for _, inst := range r.Expand() {
			if inst.ID == id {
				found = inst
				family = r
				break
			}
		}
		if found != nil {
			break
		}
	}
	if found == nil {
		return showHint(cfg, id)
	}
	st, err := state.Load(cfg.home)
	if err != nil {
		return err
	}
	if family != nil && len(family.Track.Lines) > 0 && found.ID == family.ID {
		return showFamily(family, st)
	}
	rec, _ := st.Get(found.ID)
	fmt.Printf("id:        %s\n", found.ID)
	fmt.Printf("name:      %s\n", found.Name)
	if found.BundleID != "" {
		fmt.Printf("bundle:    %s\n", found.BundleID)
	}
	if found.TeamID != "" {
		fmt.Printf("team:      %s\n", found.TeamID)
	}
	if found.Homepage != "" {
		fmt.Printf("homepage:  %s\n", found.Homepage)
	}
	if found.Check.Kind != "" {
		fmt.Printf("check:     %s\n", found.Check.Kind)
	}
	if found.Check.URL != "" {
		fmt.Printf("check url: %s\n", found.Check.URL)
	}
	if found.Check.Repo != "" {
		fmt.Printf("repo:      %s\n", found.Check.Repo)
	}
	if found.Download.URL != "" {
		fmt.Printf("download:  %s\n", found.Download.URL)
	}
	if found.Track.Within != "" {
		fmt.Printf("track:     %s\n", found.Track.Within)
	}
	if found.Track.Line != "" {
		fmt.Printf("track line: %s\n", found.Track.Line)
	}
	if found.Parent != "" {
		fmt.Printf("family:    %s\n", found.Parent)
	}
	if rec.Version != "" {
		fmt.Printf("version:   %s\n", rec.Version)
	}
	if rec.Held && rec.UpstreamVersion != "" {
		fmt.Printf("upstream:  %s\n", rec.UpstreamVersion)
	}
	if rec.URL != "" {
		fmt.Printf("last url:  %s\n", rec.URL)
	}
	if rec.Error != "" {
		fmt.Printf("error:     %s\n", rec.Error)
	}
	if !rec.CheckedAt.IsZero() {
		fmt.Printf("checked:   %s\n", rec.CheckedAt.UTC().Format(time.RFC3339))
	}
	if rec.BuiltPath != "" {
		fmt.Printf("built:     %s\n", rec.BuiltPath)
	}
	if rec.BuiltVersion != "" {
		fmt.Printf("built ver: %s\n", rec.BuiltVersion)
	}
	if rec.BuildError != "" {
		fmt.Printf("build err: %s\n", rec.BuildError)
	}
	return nil
}

func showFamily(family *recipe.Recipe, st *state.File) error {
	fmt.Printf("id:        %s\n", family.ID)
	fmt.Printf("name:      %s\n", family.Name)
	if family.Track.Within != "" {
		fmt.Printf("track:     %s\n", family.Track.Within)
	}
	fmt.Printf("lines:     %s\n", strings.Join(family.Track.Lines, ", "))
	for _, inst := range family.Expand() {
		rec, _ := st.Get(inst.ID)
		fmt.Printf("  %s  %s  %s\n", inst.ID, dash(rec.Version), productState(inst, rec))
	}
	return nil
}

func showHint(cfg config, id string) error {
	indexes, err := hints.LoadAll(cfg.home)
	if err != nil {
		return err
	}
	for _, source := range []string{hints.SourceHomebrew, hints.SourceInstallomator, hints.SourceAutoPkg} {
		if item, ok := indexes[source].Get(id); ok {
			fmt.Printf("id:        %s\n", item.ID)
			fmt.Printf("name:      %s\n", item.Name)
			fmt.Printf("source:    %s\n", item.Source)
			if item.Version != "" {
				fmt.Printf("version:   %s\n", item.Version)
			}
			if item.URL != "" {
				fmt.Printf("url:       %s\n", item.URL)
			}
			if item.CheckURL != "" {
				fmt.Printf("check url: %s\n", item.CheckURL)
			}
			if item.Repo != "" {
				fmt.Printf("repo:      %s\n", item.Repo)
			}
			if item.Computed {
				fmt.Printf("computed:  yes\n")
			}
			return nil
		}
	}
	return fmt.Errorf("unknown product %q", id)
}

func cmdCheck(cfg config, args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	id := fs.String("id", "", "check only this product")
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	lib, err := recipe.LoadLibrary(cfg.library)
	if err != nil {
		return err
	}
	st, err := state.Load(cfg.home)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tPREVIOUS\tCURRENT\tSTATUS")
	var failed int
	for _, r := range recipe.ExpandAll(lib) {
		if !r.Matches(*id) {
			continue
		}
		if r.Check.Kind == "" {
			continue
		}
		prev, _ := st.Get(r.ID)
		previous := prev.Version
		res, err := check.RunAt(cfg.client, r, track.Current(r, prev.Version))
		now := time.Now().UTC()
		if err != nil {
			failed++
			prev.CheckedAt = now
			prev.Error = err.Error()
			st.Put(r.ID, prev)
			fmt.Fprintf(w, "%s\t%s\t-\terror: %s\n", r.ID, dash(prev.Version), err.Error())
			continue
		}
		applyCheckResult(&prev, res, now)
		status := "current"
		if previous == "" && !res.Held {
			status = "new"
		} else if res.Held {
			status = "held"
			if res.UpstreamVersion != "" {
				status = "held " + res.UpstreamVersion
			}
		} else if previous != res.Version {
			status = "updated"
		}
		st.Put(r.ID, prev)
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.ID, dash(previous), dash(prev.Version), status)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := st.Save(cfg.home); err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed", failed)
	}
	return nil
}

func cmdBuild(cfg config, args []string) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	id := fs.String("id", "", "build only this product")
	outDir := fs.String("out", "", "output directory for pkg files")
	forceCheck := fs.Bool("check", false, "run a fresh version check before building")
	force := fs.Bool("force", false, "rebuild even when the same version is already built")
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	if *outDir == "" {
		*outDir = filepath.Join(cfg.home, "pkgs")
	}
	crateBin, err := build.FindCrate()
	if err != nil {
		return err
	}
	lib, err := recipe.LoadLibrary(cfg.library)
	if err != nil {
		return err
	}
	st, err := state.Load(cfg.home)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tVERSION\tSTATUS\tPKG")
	var failed int
	var built int
	for _, r := range recipe.ExpandAll(lib) {
		if !r.Matches(*id) {
			continue
		}
		if r.Check.Kind == "" {
			if *id != "" {
				return fmt.Errorf("%s has no version check", r.ID)
			}
			continue
		}
		built++
		rec, _ := st.Get(r.ID)
		version, url, rec, err := resolveBuildSource(cfg, r, rec, *forceCheck)
		if err != nil {
			failed++
			rec.BuildError = err.Error()
			st.Put(r.ID, rec)
			fmt.Fprintf(w, "%s\t-\terror: %s\t-\n", r.ID, err.Error())
			continue
		}
		if !*force && rec.AlreadyBuilt(version, url) {
			fmt.Fprintf(w, "%s\t%s\tskipped\t%s\n", r.ID, version, rec.BuiltPath)
			st.Put(r.ID, rec)
			continue
		}
		res, err := build.Run(crateBin, r, version, url, *outDir)
		now := time.Now().UTC()
		if err != nil {
			failed++
			rec.BuildError = err.Error()
			st.Put(r.ID, rec)
			fmt.Fprintf(w, "%s\t%s\terror: %s\t-\n", r.ID, version, err.Error())
			continue
		}
		rec.Version = version
		rec.URL = url
		rec.BuiltVersion = res.Version
		rec.BuiltURL = res.URL
		rec.BuiltPath = res.Path
		rec.BuiltAt = now
		rec.BuildError = ""
		st.Put(r.ID, rec)
		fmt.Fprintf(w, "%s\t%s\tbuilt\t%s\n", r.ID, version, res.Path)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := st.Save(cfg.home); err != nil {
		return err
	}
	if *id != "" && built == 0 {
		for _, r := range recipe.ExpandAll(lib) {
			if r.Matches(*id) {
				return fmt.Errorf("%s: no check configured", *id)
			}
		}
		return fmt.Errorf("unknown product %q", *id)
	}
	if failed > 0 {
		return fmt.Errorf("%d build(s) failed", failed)
	}
	return nil
}

func resolveBuildSource(cfg config, r *recipe.Recipe, rec state.Record, forceCheck bool) (string, string, state.Record, error) {
	if forceCheck || rec.Version == "" || rec.URL == "" {
		res, err := check.RunAt(cfg.client, r, track.Current(r, rec.Version))
		now := time.Now().UTC()
		if err != nil {
			rec.CheckedAt = now
			rec.Error = err.Error()
			return "", "", rec, err
		}
		applyCheckResult(&rec, res, now)
	}
	if rec.Held {
		if rec.Version == "" || rec.URL == "" {
			return "", "", rec, fmt.Errorf("%s: held; upstream %s is outside track %s", r.ID, dash(rec.UpstreamVersion), trackName(r))
		}
		if rec.UpstreamVersion != "" && rec.UpstreamVersion != rec.Version && !strings.Contains(rec.URL, rec.Version) {
			return "", "", rec, fmt.Errorf("%s: held at %s; upstream %s is outside track %s and the download URL is not version-specific", r.ID, rec.Version, rec.UpstreamVersion, trackName(r))
		}
	}
	url := r.ResolveDownload(rec.Version, rec.URL)
	if url == "" {
		return "", "", rec, fmt.Errorf("%s: no download URL", r.ID)
	}
	return rec.Version, url, rec, nil
}

func applyCheckResult(rec *state.Record, res check.Result, now time.Time) {
	rec.CheckedAt = now
	rec.Error = ""
	rec.UpstreamVersion = res.UpstreamVersion
	rec.UpstreamURL = res.UpstreamURL
	rec.Held = res.Held
	if res.Version != "" {
		rec.Version = res.Version
		rec.URL = res.URL
	}
}

func trackName(r *recipe.Recipe) string {
	if r.Track.Line != "" {
		return r.Track.Within + " " + r.Track.Line
	}
	if r.Track.Within != "" {
		return r.Track.Within
	}
	return "latest"
}

func cmdHints(cfg config, args []string) error {
	fs := flag.NewFlagSet("hints", flag.ContinueOnError)
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	lib, err := recipe.LoadLibrary(cfg.library)
	if err != nil {
		return err
	}
	st, err := state.Load(cfg.home)
	if err != nil {
		return err
	}
	indexes, err := hints.LoadAll(cfg.home)
	if err != nil {
		return err
	}
	if hints.Empty(indexes) {
		if err := importAllHints(cfg); err != nil {
			return err
		}
		indexes, err = hints.LoadAll(cfg.home)
		if err != nil {
			return err
		}
	}
	var n int
	for _, r := range lib {
		rec, _ := st.Get(r.ID)
		for _, f := range drift.Compare(r, indexes, rec) {
			fmt.Println(f.String())
			n++
		}
	}
	if n == 0 {
		fmt.Println("no hint drift")
	}
	return nil
}

func printEmptyLibrary() {
	fmt.Println("Library is empty. Add an app with punnet add, or punnet search <name> then punnet add --from-hint <hint>.")
}

func parseFlags(fs *flag.FlagSet, args []string) (bool, error) {
	err := fs.Parse(args)
	if err == nil {
		return false, nil
	}
	if errors.Is(err, flag.ErrHelp) {
		return true, nil
	}
	return false, err
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// takeFlag pulls --name value or --name=value from anywhere in args.
func takeFlag(args []string, name string) (string, []string, error) {
	var value string
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--"+name || a == "-"+name:
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("--%s needs a value", name)
			}
			value = args[i+1]
			i++
		case strings.HasPrefix(a, "--"+name+"="):
			value = strings.TrimPrefix(a, "--"+name+"=")
		default:
			rest = append(rest, a)
		}
	}
	return value, rest, nil
}
