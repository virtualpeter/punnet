package state

import (
	"os"
	"path/filepath"
	"time"

	"punnet/internal/store"
)

// Record is the last successful or failed check for one product.
type Record struct {
	Version         string    `json:"version,omitempty"`
	URL             string    `json:"url,omitempty"`
	UpstreamVersion string    `json:"upstream_version,omitempty"`
	UpstreamURL     string    `json:"upstream_url,omitempty"`
	Held            bool      `json:"held,omitempty"`
	CheckedAt       time.Time `json:"checked_at"`
	Error           string    `json:"error,omitempty"`
	BuiltVersion    string    `json:"built_version,omitempty"`
	BuiltURL        string    `json:"built_url,omitempty"`
	BuiltPath       string    `json:"built_path,omitempty"`
	BuiltAt         time.Time `json:"built_at,omitempty"`
	BuildError      string    `json:"build_error,omitempty"`
}

// AlreadyBuilt reports whether this version and URL already produced a pkg.
func (r Record) AlreadyBuilt(version, url string) bool {
	if r.BuiltVersion == "" || r.BuiltPath == "" {
		return false
	}
	if r.BuiltVersion != version || r.BuiltURL != url {
		return false
	}
	_, err := os.Stat(r.BuiltPath)
	return err == nil
}

// File is the watch state snapshot.
type File struct {
	Products map[string]Record `json:"products"`
}

func Path(home string) string {
	return filepath.Join(home, "state.json")
}

func Load(home string) (*File, error) {
	if home == "" {
		return &File{Products: map[string]Record{}}, nil
	}
	db, err := store.Open(home)
	if err != nil {
		return nil, err
	}
	rows, err := db.SQL.Query(`SELECT id, version, url, upstream_version, upstream_url, held, checked_at, error,
		built_version, built_url, built_path, built_at, build_error FROM product_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	f := &File{Products: map[string]Record{}}
	for rows.Next() {
		var (
			id, checkedAt, builtAt string
			held                   int
			rec                    Record
		)
		if err := rows.Scan(&id, &rec.Version, &rec.URL, &rec.UpstreamVersion, &rec.UpstreamURL, &held, &checkedAt, &rec.Error,
			&rec.BuiltVersion, &rec.BuiltURL, &rec.BuiltPath, &builtAt, &rec.BuildError); err != nil {
			return nil, err
		}
		rec.Held = store.IntBool(held)
		rec.CheckedAt = store.ParseTime(checkedAt)
		rec.BuiltAt = store.ParseTime(builtAt)
		f.Products[id] = rec
	}
	return f, rows.Err()
}

func (f *File) Save(home string) error {
	if home == "" {
		return nil
	}
	db, err := store.Open(home)
	if err != nil {
		return err
	}
	if f.Products == nil {
		f.Products = map[string]Record{}
	}
	tx, err := db.SQL.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM product_state`); err != nil {
		return err
	}
	for id, rec := range f.Products {
		if _, err := tx.Exec(`INSERT INTO product_state (
			id, version, url, upstream_version, upstream_url, held, checked_at, error,
			built_version, built_url, built_path, built_at, build_error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, rec.Version, rec.URL, rec.UpstreamVersion, rec.UpstreamURL, store.BoolInt(rec.Held),
			store.FormatTime(rec.CheckedAt), rec.Error, rec.BuiltVersion, rec.BuiltURL, rec.BuiltPath,
			store.FormatTime(rec.BuiltAt), rec.BuildError,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (f *File) Get(id string) (Record, bool) {
	rec, ok := f.Products[id]
	return rec, ok
}

func (f *File) Put(id string, rec Record) {
	if f.Products == nil {
		f.Products = map[string]Record{}
	}
	f.Products[id] = rec
}
