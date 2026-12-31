package hints

import (
	"database/sql"
	"path/filepath"
	"sort"
	"time"

	"punnet/internal/store"
)

const (
	SourceHomebrew      = "homebrew"
	SourceInstallomator = "installomator"
	SourceAutoPkg       = "autopkg"

	// InstallomatorParserVersion is stored in meta so catalogs reimport after parser changes.
	InstallomatorParserVersion = "2"
	installomatorParserMeta    = "installomator_parser"
)

// Item is one product hint from a community catalog.
type Item struct {
	Source       string `json:"source"`
	ID           string `json:"id"`
	Name         string `json:"name,omitempty"`
	Version      string `json:"version,omitempty"`
	URL          string `json:"url,omitempty"`
	Homepage     string `json:"homepage,omitempty"`
	TeamID       string `json:"team_id,omitempty"`
	Type         string `json:"type,omitempty"`
	CheckKind    string `json:"check_kind,omitempty"`
	CheckURL     string `json:"check_url,omitempty"`
	Repo         string `json:"repo,omitempty"`
	VersionKey   string `json:"version_key,omitempty"`
	VersionPath  string `json:"version_path,omitempty"`
	VersionRegex string `json:"version_regex,omitempty"`
	Computed     bool   `json:"computed,omitempty"`
	Notes        string `json:"notes,omitempty"`
}

// Index is one imported catalog snapshot.
type Index struct {
	Source    string          `json:"source"`
	FetchedAt time.Time       `json:"fetched_at"`
	Items     map[string]Item `json:"items"`
}

func Dir(home string) string {
	return filepath.Join(home, "hints")
}

func Path(home, source string) string {
	return filepath.Join(Dir(home), source+".json")
}

func Load(home, source string) (*Index, error) {
	if home == "" {
		return &Index{Source: source, Items: map[string]Item{}}, nil
	}
	db, err := store.Open(home)
	if err != nil {
		return nil, err
	}
	idx := &Index{Source: source, Items: map[string]Item{}}
	var fetched string
	err = db.SQL.QueryRow(`SELECT fetched_at FROM hint_indexes WHERE source = ?`, source).Scan(&fetched)
	if err == nil {
		idx.FetchedAt = store.ParseTime(fetched)
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	rows, err := db.SQL.Query(`SELECT id, name, version, url, homepage, team_id, type, check_kind, check_url, repo, version_key, version_path, version_regex, computed, notes
		FROM hint_items WHERE source = ?`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			item     Item
			computed int
		)
		item.Source = source
		if err := rows.Scan(&item.ID, &item.Name, &item.Version, &item.URL, &item.Homepage, &item.TeamID, &item.Type,
			&item.CheckKind, &item.CheckURL, &item.Repo, &item.VersionKey, &item.VersionPath, &item.VersionRegex, &computed, &item.Notes); err != nil {
			return nil, err
		}
		item.Computed = store.IntBool(computed)
		idx.Items[item.ID] = item
	}
	return idx, rows.Err()
}

func LoadAll(home string) (map[string]*Index, error) {
	out := map[string]*Index{}
	for _, source := range []string{SourceHomebrew, SourceInstallomator, SourceAutoPkg} {
		idx, err := Load(home, source)
		if err != nil {
			return nil, err
		}
		out[source] = idx
	}
	return out, nil
}

func (idx *Index) Save(home string) error {
	if home == "" {
		return nil
	}
	db, err := store.Open(home)
	if err != nil {
		return err
	}
	if idx.Items == nil {
		idx.Items = map[string]Item{}
	}
	if idx.FetchedAt.IsZero() {
		idx.FetchedAt = time.Now().UTC()
	}
	tx, err := db.SQL.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO hint_indexes (source, fetched_at) VALUES (?, ?)
		ON CONFLICT(source) DO UPDATE SET fetched_at = excluded.fetched_at`, idx.Source, store.FormatTime(idx.FetchedAt)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM hint_items WHERE source = ?`, idx.Source); err != nil {
		return err
	}
	for id, item := range idx.Items {
		if item.ID == "" {
			item.ID = id
		}
		if item.Source == "" {
			item.Source = idx.Source
		}
		if _, err := tx.Exec(`INSERT INTO hint_items (
			source, id, name, version, url, homepage, team_id, type, check_kind, check_url, repo, version_key, version_path, version_regex, computed, notes
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			idx.Source, item.ID, item.Name, item.Version, item.URL, item.Homepage, item.TeamID, item.Type,
			item.CheckKind, item.CheckURL, item.Repo, item.VersionKey, item.VersionPath, item.VersionRegex, store.BoolInt(item.Computed), item.Notes,
		); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if idx.Source == SourceInstallomator {
		return db.SetMeta(installomatorParserMeta, InstallomatorParserVersion)
	}
	return nil
}

func (idx *Index) Sorted() []Item {
	out := make([]Item, 0, len(idx.Items))
	for _, item := range idx.Items {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (idx *Index) Get(id string) (Item, bool) {
	item, ok := idx.Items[id]
	return item, ok
}
