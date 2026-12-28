package cli

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"punnet/internal/hints"
	"punnet/internal/recipe"
)

func cmdSearch(cfg config, args []string) error {
	refresh := false
	var query []string
	for _, a := range args {
		if a == "--refresh" {
			refresh = true
			continue
		}
		query = append(query, a)
	}
	if len(query) == 0 {
		return fmt.Errorf("usage: punnet search <name> [--refresh]")
	}
	q := query[0]
	if len(query) > 1 {
		q = joinQuery(query)
	}
	indexes, err := hints.LoadAll(cfg.home)
	if err != nil {
		return err
	}
	if refresh || hints.NeedsImport(indexes) {
		if err := importMissingHints(cfg, indexes); err != nil && (refresh || hints.Empty(indexes)) {
			return err
		}
		indexes, err = hints.LoadAll(cfg.home)
		if err != nil {
			return err
		}
	}
	matches := hints.Search(indexes, q)
	if len(matches) == 0 {
		printManualAdd(q)
		return nil
	}
	lib, _ := recipe.LoadLibrary(cfg.library)
	inLibrary := map[string]bool{}
	for _, r := range lib {
		inLibrary[r.ID] = true
		for source, id := range r.Hints {
			inLibrary[source+":"+id] = true
		}
	}
	groups := hints.GroupMatches(matches)
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "HINT\tNAME\tLINES\tURL")
	for _, g := range groups {
		name := g.Name
		if inLibrary[g.Key] || inLibrary[hints.LibraryID(g.Best)] {
			name += " (in library)"
		}
		loc := g.Best.URL
		if loc == "" {
			loc = g.Best.CheckURL
		}
		if loc == "" {
			loc = g.Best.Repo
		}
		hint := g.Best.Source + ":" + g.Best.ID
		if len(g.Lines) > 1 {
			hint = g.Key
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", hint, name, dash(strings.Join(g.Lines, ",")), dash(loc))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Println()
	best := groups[0]
	fmt.Printf("Best match: %s", best.Name)
	if best.Key != "" {
		fmt.Printf(" (%s)", best.Key)
	}
	fmt.Println()
	if len(best.Lines) > 1 {
		fmt.Printf("  majors: %s\n", strings.Join(best.Lines, ", "))
		fmt.Println("Add it with:")
		fmt.Printf("  punnet add %s\n", best.Key)
		if def := hints.DefaultLines(best); len(def) > 0 {
			fmt.Printf("This tracks majors %s.\n", strings.Join(def, ", "))
		}
		fmt.Println("To keep a different set:")
		fmt.Printf("  punnet add %s --track-lines 17,21,25\n", best.Key)
	} else {
		if best.Best.CheckURL != "" {
			fmt.Printf("  feed: %s\n", best.Best.CheckURL)
		}
		if best.Best.URL != "" {
			fmt.Printf("  download: %s\n", best.Best.URL)
		}
		fmt.Println("Add it with:")
		fmt.Printf("  punnet add --from-hint %s:%s\n", best.Best.Source, best.Best.ID)
		fmt.Println("Or add a different match with punnet add --from-hint <hint>.")
	}
	fmt.Println("If none of these are acceptable, add the app with punnet add and a vendor check.")
	fmt.Println("  punnet add --help")
	return nil
}

func joinQuery(parts []string) string {
	out := parts[0]
	for _, p := range parts[1:] {
		out += " " + p
	}
	return out
}

func importAllHints(cfg config) error {
	return importMissingHints(cfg, nil)
}

func importMissingHints(cfg config, indexes map[string]*hints.Index) error {
	var first error
	for _, source := range []string{hints.SourceHomebrew, hints.SourceInstallomator, hints.SourceAutoPkg} {
		if indexes != nil {
			if idx := indexes[source]; idx != nil && !idx.FetchedAt.IsZero() {
				continue
			}
		}
		var (
			idx *hints.Index
			err error
		)
		switch source {
		case hints.SourceHomebrew:
			idx, err = hints.ImportHomebrew(cfg.client, "")
		case hints.SourceInstallomator:
			idx, err = hints.ImportInstallomator(cfg.client, "")
		case hints.SourceAutoPkg:
			idx, err = hints.ImportAutoPkg(cfg.client, "")
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "import %s: %v\n", source, err)
			if first == nil {
				first = err
			}
			continue
		}
		if err := idx.Save(cfg.home); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "imported %d %s hints\n", len(idx.Items), source)
	}
	return first
}

func printManualAdd(name string) {
	id := hints.LibraryID(hints.Item{ID: name, Name: name})
	fmt.Printf("No hints matched %q.\n", name)
	fmt.Println("Add it manually with the vendor version feed and download:")
	fmt.Printf("  punnet add %s --name %q --check xml --url https://example.com/feed.xml --version-key 'Update Version' --download-key Location\n", id, name)
	fmt.Printf("  punnet add %s --name %q --check github-releases --repo owner/repo --asset '\\.pkg$'\n", id, name)
	fmt.Printf("  punnet add %s --name %q --check sparkle --url https://example.com/appcast.xml\n", id, name)
	fmt.Println("Then:")
	fmt.Printf("  punnet check --id %s\n", id)
	fmt.Printf("  punnet build --id %s\n", id)
}
