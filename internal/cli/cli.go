package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"punnet/internal/artifact"
	appconfig "punnet/internal/config"
	"punnet/internal/drift"
	"punnet/internal/fetch"
	"punnet/internal/hints"
	"punnet/internal/history"
	"punnet/internal/ops"
	"punnet/internal/recipe"
	"punnet/internal/state"
)

type config struct {
	library string
	home    string
	crate   string
	app     appconfig.Config
	opts    appconfig.Options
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

	opts, rest, err := takeGlobal(args)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		usage()
		return fmt.Errorf("missing command")
	}
	if rest[0] == "-h" || rest[0] == "--help" || rest[0] == "help" {
		usage()
		return nil
	}

	loaded, err := appconfig.Load(opts)
	if err != nil {
		return err
	}
	client := fetch.New()
	if loaded.GitHubToken != "" {
		client.GitHubTok = loaded.GitHubToken
	}
	cfg := config{
		library: loaded.Library,
		home:    loaded.Home,
		crate:   loaded.Crate,
		app:     loaded,
		opts:    opts,
		client:  client,
	}

	cmd := rest[0]
	rest = rest[1:]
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
	case "history":
		return cmdHistory(cfg, rest)
	case "inspect":
		return cmdInspect(cfg, rest)
	case "prune":
		return cmdPrune(cfg, rest)
	case "hints":
		return cmdHints(cfg, rest)
	case "serve":
		return cmdServe(cfg, rest, version)
	case "user":
		return cmdUser(cfg, rest)
	case "managed-plist":
		return cmdManagedPlist(cfg, rest)
	default:
		usage()
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `Usage: punnet [GLOBAL FLAGS] [COMMAND] [ARGS...]

Commands:
  import         Refresh a hint index from Homebrew, Installomator, or AutoPkg
  search         Find hint matches for a product name
  add            Add a product to the library
  set            Change a product already in the library
  status         List library apps and their version/build state
  show           Show one library app
  check          Poll library apps for new upstream versions
  build          Build library apps, or one app with --id
  history        Show version and build history
  inspect        Check local PKG hashes and signatures
  prune          Keep the last N local PKGs and tidy older files
  hints          Optional: compare library apps with community catalogs
  serve          Run the dashboard, API, and package repo
  user           Create a dashboard user
  managed-plist  Write the macOS MDM preference-domain plist
  version        Print the punnet version

See the apps you care about:
  punnet status
  punnet check --id santa
  punnet build --id santa
  punnet history santa
  punnet inspect --id santa
  punnet prune --id santa

Add a GitHub product:
  punnet add santa --name Santa --check github-releases --repo northpolesec/santa --asset '^santa-[0-9.]+\\.dmg$' --bundle-id com.northpolesec.santa

Add an app rebuilt from a disk image:
  punnet add google-chrome --name 'Google Chrome' --check json --url https://example.com/version.json --version-path version --download-url https://example.com/chrome.dmg --app-name 'Google Chrome.app' --bundle-id com.google.Chrome

Change an app already in the library:
  punnet set santa --app-name Santa.app
  punnet set microsoft-company-portal --track major
  punnet set microsoft-company-portal --adopt
  punnet set amazon-corretto --track major --track-lines 17,21,25
  punnet set google-chrome --retain 2

Find hints, then add one:
  punnet search santa
  punnet add santa
  punnet search amazon corretto
  punnet add amazon-corretto

Global flags (override config):
  --config PATH          Config file
  --config-dir DIR       config.d drop-in directory
  --library DIR          Recipe library directory
  --home DIR             State, hint indexes, and PKGs
  --crate PATH           crate binary
  --github-token TOKEN   GitHub token for release checks

Environment:
  PUNNET_CONFIG          Config file
  PUNNET_CONFIG_DIR      config.d directory
  PUNNET_LIBRARY         Recipe library directory
  PUNNET_HOME            State, hint indexes, and PKGs
  PUNNET_CRATE           Path to the crate binary
  CRATE                  Fallback crate path
  PUNNET_GITHUB_TOKEN    GitHub token for release checks
  GITHUB_TOKEN           Fallback GitHub token
  PUNNET_MANAGED_PLIST   Load this managed plist instead of the macOS domain
  PUNNET_HOMEBREW_URL    Override Homebrew cask API URL
  PUNNET_INSTALLOMATOR_URL
  PUNNET_AUTOPKG_URL

`)
}

func takeGlobal(args []string) (appconfig.Options, []string, error) {
	var opts appconfig.Options
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, eat, err := splitGlobal(a, args, i)
		if err != nil {
			return opts, nil, err
		}
		if name == "" {
			rest = append(rest, a)
			continue
		}
		if eat {
			i++
		}
		switch name {
		case "config":
			opts.ConfigFile = value
		case "config-dir":
			opts.ConfigDir = value
		case "library":
			opts.Library = value
		case "home":
			opts.Home = value
		case "crate":
			opts.Crate = value
		case "github-token":
			opts.GitHubToken = value
		}
	}
	return opts, rest, nil
}

func splitGlobal(a string, args []string, i int) (name, value string, eat bool, err error) {
	for _, flagName := range []string{"config", "config-dir", "library", "home", "crate", "github-token"} {
		switch {
		case a == "--"+flagName:
			if i+1 >= len(args) {
				return "", "", false, fmt.Errorf("--%s needs a value", flagName)
			}
			return flagName, args[i+1], true, nil
		case strings.HasPrefix(a, "--"+flagName+"="):
			return flagName, strings.TrimPrefix(a, "--"+flagName+"="), false, nil
		}
	}
	return "", "", false, nil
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
	n, err := cfg.engine().Import(source, from)
	if err != nil {
		return err
	}
	fmt.Printf("imported %d %s hints\n", n, source)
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
	lib, err := recipe.LoadActive(cfg.library, cfg.home)
	if err != nil {
		if os.IsNotExist(err) {
			printEmptyLibrary()
			return nil
		}
		return err
	}
	if len(lib) == 0 {
		printEmptyLibrary()
		return nil
	}
	products, err := cfg.engine().Status()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tVERSION\tCHECKED\tBUILT\tSTATE")
	for _, p := range products {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			p.ID, p.Name, dash(p.Version), checkedAt(p.Record), dash(p.BuiltVersion), p.State)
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
	return ops.ProductState(r, rec)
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
	lib, err := recipe.LoadActive(cfg.library, cfg.home)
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
	if updated, err := backfillProduct(cfg, found, rec, defaultPkgDir(cfg), artifact.FilePrefixes(lib)); err != nil {
		return err
	} else {
		if updated.BuiltPath != rec.BuiltPath {
			st.Put(found.ID, updated)
			if err := st.Save(cfg.home); err != nil {
				return err
			}
		}
		rec = updated
	}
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
	return printHistoryTail(cfg.home, found.ID, 3)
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
	rows, err := cfg.engine().Check(*id)
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tPREVIOUS\tCURRENT\tSTATUS")
	for _, row := range rows {
		status := row.Status
		current := dash(row.Current)
		if row.Error != "" {
			status = "error: " + row.Error
			current = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", row.ID, dash(row.Previous), current, status)
	}
	if flushErr := w.Flush(); flushErr != nil {
		return flushErr
	}
	return err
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
		*outDir = defaultPkgDir(cfg)
	}
	rows, err := cfg.engine().Build(ops.BuildOpts{
		ID:         *id,
		OutDir:     *outDir,
		ForceCheck: *forceCheck,
		Force:      *force,
	})
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tVERSION\tSTATUS\tPKG")
	for _, row := range rows {
		status := row.Status
		version := dash(row.Version)
		pkg := dash(row.Pkg)
		if row.Error != "" {
			status = "error: " + row.Error
			pkg = "-"
			if row.Version == "" {
				version = "-"
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", row.ID, version, status, pkg)
	}
	if flushErr := w.Flush(); flushErr != nil {
		return flushErr
	}
	return err
}

func cmdHistory(cfg config, args []string) error {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	id := ""
	if fs.NArg() > 1 {
		return fmt.Errorf("usage: punnet history [id]")
	}
	if fs.NArg() == 1 {
		id = fs.Arg(0)
	}
	rows, err := cfg.engine().History(id)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tVERSION\tFIRST_SEEN\tPUBLISHED\tORIGIN\tSIGNED\tLOCAL\tURL")
	for _, row := range rows {
		local := "no"
		if row.Local {
			local = "yes"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			row.ID, row.Version, stamp(row.FirstSeen), stamp(row.Published), dash(row.Origin), dash(row.Signed), local, dash(row.URL))
	}
	return w.Flush()
}

func cmdInspect(cfg config, args []string) error {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	id := fs.String("id", "", "inspect only this product")
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	rows, err := cfg.engine().Inspect(*id)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tVERSION\tORIGIN\tSIGNED\tSHA256\tPKG")
	for _, row := range rows {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", row.ID, row.Version, dash(row.Origin), dash(row.Signed), shortHash(row.SHA256), row.Path)
	}
	return w.Flush()
}

func cmdPrune(cfg config, args []string) error {
	fs := flag.NewFlagSet("prune", flag.ContinueOnError)
	id := fs.String("id", "", "prune only this product")
	help, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if help {
		return nil
	}
	rows, err := cfg.engine().Prune(*id)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tKEEP\tREMOVED")
	for _, row := range rows {
		fmt.Fprintf(w, "%s\t%d\t%d\n", row.ID, row.Keep, len(row.Removed))
		for _, path := range row.Removed {
			fmt.Fprintf(w, "%s\t%d\t%s\n", row.ID, row.Keep, path)
		}
	}
	return w.Flush()
}

func printHistoryTail(home, id string, n int) error {
	hist, err := history.Load(home, id)
	if err != nil {
		return err
	}
	versions := hist.LatestFirst()
	if len(versions) == 0 {
		return nil
	}
	if n > 0 && len(versions) > n {
		versions = versions[:n]
	}
	fmt.Println("history:")
	for _, v := range versions {
		local := "removed"
		origin := "-"
		if b, ok := v.CurrentBuild(); ok {
			local = "local"
			origin = dash(b.Origin)
		} else if len(v.Builds) > 0 {
			origin = dash(v.Builds[len(v.Builds)-1].Origin)
		} else {
			local = "unbuilt"
		}
		fmt.Printf("  %s  first %s  published %s  %s  %s\n",
			v.Version, stamp(v.FirstSeenAt), stamp(v.PublishedAt), origin, local)
	}
	fmt.Printf("See full history with: punnet history %s\n", id)
	return nil
}

func signedLabel(insp history.Inspect) string {
	return ops.SignedLabel(insp)
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format(time.RFC3339)
}

func shortHash(sum string) string {
	if len(sum) > 12 {
		return sum[:12]
	}
	return dash(sum)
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
	lib, err := recipe.LoadActive(cfg.library, cfg.home)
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
