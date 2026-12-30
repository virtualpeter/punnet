package cli

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"punnet/internal/hints"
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
	hits, err := cfg.engine().Search(q, refresh)
	if err != nil {
		return err
	}
	if len(hits) == 0 {
		printManualAdd(q)
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "HINT\tNAME\tLINES\tURL")
	for _, g := range hits {
		name := g.Name
		if g.InLibrary {
			name += " (in library)"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", g.Hint, name, dash(strings.Join(g.Lines, ",")), dash(g.URL))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Println()
	best := hits[0]
	fmt.Printf("Best match: %s", best.Name)
	if best.Key != "" {
		fmt.Printf(" (%s)", best.Key)
	}
	fmt.Println()
	if len(best.Lines) > 1 {
		fmt.Printf("  majors: %s\n", strings.Join(best.Lines, ", "))
		fmt.Println("Add it with:")
		fmt.Printf("  punnet add %s\n", best.Key)
		if len(best.DefaultLines) > 0 {
			fmt.Printf("This tracks majors %s.\n", strings.Join(best.DefaultLines, ", "))
		}
		fmt.Println("To keep a different set:")
		fmt.Printf("  punnet add %s --track-lines 17,21,25\n", best.Key)
	} else {
		if best.CheckURL != "" {
			fmt.Printf("  feed: %s\n", best.CheckURL)
		}
		if best.URL != "" {
			fmt.Printf("  download: %s\n", best.URL)
		}
		fmt.Println("Add it with:")
		fmt.Printf("  punnet add --from-hint %s:%s\n", best.Source, best.ID)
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
	return cfg.engine().ImportMissing(nil)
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
