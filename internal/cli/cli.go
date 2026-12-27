package cli

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"punnet/internal/check"
	"punnet/internal/drift"
	"punnet/internal/fetch"
	"punnet/internal/hints"
	"punnet/internal/paths"
	"punnet/internal/recipe"
	"punnet/internal/state"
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
	case "catalog":
		return cmdCatalog(cfg, rest)
	case "wanted":
		return cmdWanted(cfg, rest)
	case "show":
		return cmdShow(cfg, rest)
	case "check":
		return cmdCheck(cfg, rest)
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
  catalog   List library products and imported hints
  wanted    List curated products marked wanted
  show      Show one product, last check, and hint drift
  check     Poll wanted products for new upstream versions
  hints     Report community hint drift against the library
  version   Print the punnet version

Environment:
  PUNNET_LIBRARY         Recipe library directory (default: ./library)
  PUNNET_HOME            State and hint index directory
  PUNNET_GITHUB_TOKEN    GitHub token for release checks
  GITHUB_TOKEN           Fallback GitHub token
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

func cmdCatalog(cfg config, args []string) error {
	fs := flag.NewFlagSet("catalog", flag.ContinueOnError)
	hintsOnly := fs.Bool("hints", false, "include imported hint products")
	if err := fs.Parse(args); err != nil {
		return err
	}
	lib, err := recipe.LoadLibrary(cfg.library)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tCURATION\tSOURCE")
	seen := map[string]bool{}
	for _, r := range lib {
		fmt.Fprintf(w, "%s\t%s\t%s\tlibrary\n", r.ID, r.Name, r.Curation)
		seen[r.ID] = true
		for _, token := range r.Hints {
			seen[token] = true
		}
	}
	if *hintsOnly || len(lib) == 0 {
		indexes, err := hints.LoadAll(cfg.home)
		if err != nil {
			return err
		}
		for _, source := range []string{hints.SourceHomebrew, hints.SourceInstallomator, hints.SourceAutoPkg} {
			idx := indexes[source]
			for _, item := range idx.Sorted() {
				if seen[item.ID] {
					continue
				}
				name := item.Name
				if name == "" {
					name = item.ID
				}
				fmt.Fprintf(w, "%s\t%s\tcatalog\t%s\n", item.ID, name, source)
				seen[item.ID] = true
			}
		}
	} else {
		indexes, err := hints.LoadAll(cfg.home)
		if err != nil {
			return err
		}
		n := 0
		for _, idx := range indexes {
			n += len(idx.Items)
		}
		if n > 0 {
			fmt.Fprintf(os.Stderr, "%d hint products available; punnet catalog --hints to list them\n", n)
		}
	}
	return w.Flush()
}

func cmdWanted(cfg config, args []string) error {
	fs := flag.NewFlagSet("wanted", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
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
	fmt.Fprintln(w, "ID\tNAME\tVERSION\tCHECKED")
	for _, r := range lib {
		if r.Curation != recipe.CurationWanted {
			continue
		}
		rec, _ := st.Get(r.ID)
		checked := "-"
		if !rec.CheckedAt.IsZero() {
			checked = rec.CheckedAt.UTC().Format(time.RFC3339)
		}
		version := rec.Version
		if version == "" {
			version = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.ID, r.Name, version, checked)
	}
	return w.Flush()
}

func cmdShow(cfg config, args []string) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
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
	for _, r := range lib {
		if r.ID == id {
			found = r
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
	rec, _ := st.Get(found.ID)
	fmt.Printf("id:        %s\n", found.ID)
	fmt.Printf("name:      %s\n", found.Name)
	fmt.Printf("curation:  %s\n", found.Curation)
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
	if rec.Version != "" {
		fmt.Printf("version:   %s\n", rec.Version)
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
	indexes, err := hints.LoadAll(cfg.home)
	if err != nil {
		return err
	}
	printHintMatches(found, indexes)
	findings := drift.Compare(found, indexes, rec)
	if len(findings) == 0 {
		fmt.Println("drift:     none reported")
		return nil
	}
	fmt.Println("drift:")
	for _, f := range findings {
		fmt.Printf("  %s\n", f.String())
	}
	return nil
}

func printHintMatches(r *recipe.Recipe, indexes map[string]*hints.Index) {
	for _, source := range []string{hints.SourceHomebrew, hints.SourceInstallomator, hints.SourceAutoPkg} {
		token := r.Hint(source)
		if token == "" {
			continue
		}
		item, ok := indexes[source].Get(token)
		if !ok {
			fmt.Printf("hint %-12s %s (not imported)\n", source+":", token)
			continue
		}
		fmt.Printf("hint %-12s %s", source+":", token)
		if item.Version != "" {
			fmt.Printf("  version=%s", item.Version)
		}
		if item.URL != "" {
			fmt.Printf("  url=%s", item.URL)
		}
		if item.CheckURL != "" {
			fmt.Printf("  check=%s", item.CheckURL)
		}
		fmt.Println()
	}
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
			fmt.Printf("curation:  catalog\n")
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
	all := fs.Bool("all", false, "check every library product that has a check")
	if err := fs.Parse(args); err != nil {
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
	fmt.Fprintln(w, "ID\tPREVIOUS\tCURRENT\tSTATUS")
	var failed int
	for _, r := range lib {
		if *id != "" && r.ID != *id {
			continue
		}
		if *id == "" && !*all && r.Curation != recipe.CurationWanted {
			continue
		}
		if r.Check.Kind == "" {
			continue
		}
		prev, _ := st.Get(r.ID)
		res, err := check.Run(cfg.client, r)
		now := time.Now().UTC()
		if err != nil {
			failed++
			st.Put(r.ID, state.Record{
				Version:   prev.Version,
				URL:       prev.URL,
				CheckedAt: now,
				Error:     err.Error(),
			})
			fmt.Fprintf(w, "%s\t%s\t-\terror: %s\n", r.ID, dash(prev.Version), err.Error())
			continue
		}
		status := "current"
		if prev.Version == "" {
			status = "new"
		} else if prev.Version != res.Version {
			status = "updated"
		}
		st.Put(r.ID, state.Record{
			Version:   res.Version,
			URL:       res.URL,
			CheckedAt: now,
		})
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.ID, dash(prev.Version), res.Version, status)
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

func cmdHints(cfg config, args []string) error {
	fs := flag.NewFlagSet("hints", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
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
	indexes, err := hints.LoadAll(cfg.home)
	if err != nil {
		return err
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
