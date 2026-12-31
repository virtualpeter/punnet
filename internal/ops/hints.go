package ops

import (
	"fmt"

	"punnet/internal/hints"
)

func (e *Engine) Import(source, from string) (int, error) {
	var n int
	err := e.withLock(func() error {
		var (
			idx *hints.Index
			err error
		)
		switch source {
		case hints.SourceHomebrew:
			idx, err = hints.ImportHomebrew(e.client(), from)
		case hints.SourceInstallomator:
			idx, err = hints.ImportInstallomator(e.client(), from)
		case hints.SourceAutoPkg:
			idx, err = hints.ImportAutoPkg(e.client(), from)
		default:
			return fmt.Errorf("unknown import source %q", source)
		}
		if err != nil {
			return err
		}
		if err := idx.Save(e.Home); err != nil {
			return err
		}
		n = len(idx.Items)
		return nil
	})
	return n, err
}

func (e *Engine) loadHintIndexes() (map[string]*hints.Index, error) {
	indexes, err := hints.LoadAll(e.Home)
	if err != nil {
		return nil, err
	}
	if hints.NeedsImport(e.Home, indexes) {
		if err := e.importMissingHints(indexes); err != nil && hints.Empty(indexes) {
			return nil, err
		}
		indexes, err = hints.LoadAll(e.Home)
		if err != nil {
			return nil, err
		}
	}
	return indexes, nil
}

func (e *Engine) ImportMissing(indexes map[string]*hints.Index) error {
	return e.importMissingHints(indexes)
}

func (e *Engine) importMissingHints(indexes map[string]*hints.Index) error {
	var first error
	log := e.log()
	for _, source := range []string{hints.SourceHomebrew, hints.SourceInstallomator, hints.SourceAutoPkg} {
		if indexes != nil {
			if idx := indexes[source]; idx != nil && !idx.FetchedAt.IsZero() {
				if source != hints.SourceInstallomator || !hints.InstallomatorParserStale(e.Home) {
					continue
				}
			}
		}
		var (
			idx *hints.Index
			err error
		)
		switch source {
		case hints.SourceHomebrew:
			idx, err = hints.ImportHomebrew(e.client(), "")
		case hints.SourceInstallomator:
			idx, err = hints.ImportInstallomator(e.client(), "")
		case hints.SourceAutoPkg:
			idx, err = hints.ImportAutoPkg(e.client(), "")
		}
		if err != nil {
			fmt.Fprintf(log, "import %s: %v\n", source, err)
			if first == nil {
				first = err
			}
			continue
		}
		if err := idx.Save(e.Home); err != nil {
			return err
		}
		fmt.Fprintf(log, "imported %d %s hints\n", len(idx.Items), source)
	}
	return first
}

// SearchHit is one grouped hint match.
type SearchHit struct {
	Hint         string   `json:"hint"`
	Name         string   `json:"name"`
	Lines        []string `json:"lines,omitempty"`
	URL          string   `json:"url,omitempty"`
	InLibrary    bool     `json:"in_library,omitempty"`
	Source       string   `json:"source,omitempty"`
	ID           string   `json:"id,omitempty"`
	Key          string   `json:"key,omitempty"`
	DefaultLines []string `json:"default_lines,omitempty"`
	CheckURL     string   `json:"check_url,omitempty"`
}

func (e *Engine) Search(query string, refresh bool) ([]SearchHit, error) {
	indexes, err := hints.LoadAll(e.Home)
	if err != nil {
		return nil, err
	}
	if refresh || hints.NeedsImport(e.Home, indexes) {
		if err := e.withLock(func() error {
			return e.importMissingHints(indexes)
		}); err != nil && (refresh || hints.Empty(indexes)) {
			return nil, err
		}
		indexes, err = hints.LoadAll(e.Home)
		if err != nil {
			return nil, err
		}
	}
	matches := hints.Search(indexes, query)
	lib, _ := e.loadLibrary()
	inLibrary := map[string]bool{}
	for _, r := range lib {
		inLibrary[r.ID] = true
		for source, id := range r.Hints {
			inLibrary[source+":"+id] = true
		}
	}
	var out []SearchHit
	for _, g := range hints.GroupMatches(matches) {
		name := g.Name
		inLib := inLibrary[g.Key] || inLibrary[hints.LibraryID(g.Best)]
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
		out = append(out, SearchHit{
			Hint:         hint,
			Name:         name,
			Lines:        g.Lines,
			URL:          loc,
			InLibrary:    inLib,
			Source:       g.Best.Source,
			ID:           g.Best.ID,
			Key:          g.Key,
			DefaultLines: hints.DefaultLines(g),
			CheckURL:     g.Best.CheckURL,
		})
	}
	return out, nil
}

func (e *Engine) Hint(id string) (*hints.Item, error) {
	indexes, err := hints.LoadAll(e.Home)
	if err != nil {
		return nil, err
	}
	for _, source := range []string{hints.SourceHomebrew, hints.SourceInstallomator, hints.SourceAutoPkg} {
		if item, ok := indexes[source].Get(id); ok {
			return &item, nil
		}
	}
	return nil, fmt.Errorf("unknown product %q", id)
}
