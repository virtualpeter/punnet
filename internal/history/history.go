package history

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"time"

	"punnet/internal/store"
)

// Inspect is the last local validity summary kept with a build.
type Inspect struct {
	CheckedAt     time.Time `json:"checked_at,omitzero"`
	Status        string    `json:"status,omitempty"`
	Signed        *bool     `json:"signed,omitempty"`
	Signer        string    `json:"signer,omitempty"`
	TeamID        string    `json:"team_id,omitempty"`
	CertExpiresAt time.Time `json:"cert_expires_at,omitzero"`
	Pkgutil       string    `json:"pkgutil,omitempty"`
	Error         string    `json:"error,omitempty"`
}

// Build is one local PKG produced for a version.
type Build struct {
	BuiltAt   time.Time `json:"built_at"`
	Path      string    `json:"path,omitempty"`
	Origin    string    `json:"origin,omitempty"`
	SHA256    string    `json:"sha256,omitempty"`
	Size      int64     `json:"size,omitempty"`
	Inspect   Inspect   `json:"inspect,omitzero"`
	RemovedAt time.Time `json:"removed_at,omitzero"`
}

// Version is one observed upstream version and the builds made from it.
type Version struct {
	Version         string    `json:"version"`
	URL             string    `json:"url,omitempty"`
	UpstreamVersion string    `json:"upstream_version,omitempty"`
	Held            bool      `json:"held,omitempty"`
	FirstSeenAt     time.Time `json:"first_seen_at"`
	PublishedAt     time.Time `json:"published_at,omitzero"`
	LastSeenAt      time.Time `json:"last_seen_at"`
	Builds          []Build   `json:"builds,omitempty"`
}

// File is the durable timeline for one product ID.
type File struct {
	ID       string    `json:"id"`
	Versions []Version `json:"versions"`
}

func Dir(home string) string {
	return filepath.Join(home, "history")
}

func Path(home, id string) string {
	return filepath.Join(Dir(home), id+".json")
}

func Load(home, id string) (*File, error) {
	if home == "" {
		return &File{ID: id, Versions: []Version{}}, nil
	}
	db, err := store.Open(home)
	if err != nil {
		return nil, err
	}
	rows, err := db.SQL.Query(`SELECT version, url, upstream_version, held, first_seen_at, published_at, last_seen_at
		FROM history_versions WHERE product_id = ? ORDER BY first_seen_at, version`, id)
	if err != nil {
		return nil, err
	}
	f := &File{ID: id, Versions: []Version{}}
	index := map[string]int{}
	for rows.Next() {
		var (
			v                              Version
			held                           int
			firstSeen, published, lastSeen string
		)
		if err := rows.Scan(&v.Version, &v.URL, &v.UpstreamVersion, &held, &firstSeen, &published, &lastSeen); err != nil {
			rows.Close()
			return nil, err
		}
		v.Held = store.IntBool(held)
		v.FirstSeenAt = store.ParseTime(firstSeen)
		v.PublishedAt = store.ParseTime(published)
		v.LastSeenAt = store.ParseTime(lastSeen)
		index[v.Version] = len(f.Versions)
		f.Versions = append(f.Versions, v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	builds, err := db.SQL.Query(`SELECT version, built_at, path, origin, sha256, size, inspect_json, removed_at
		FROM history_builds WHERE product_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer builds.Close()
	for builds.Next() {
		var (
			version, builtAt, removedAt, inspectJSON string
			b                                        Build
		)
		if err := builds.Scan(&version, &builtAt, &b.Path, &b.Origin, &b.SHA256, &b.Size, &inspectJSON, &removedAt); err != nil {
			return nil, err
		}
		b.BuiltAt = store.ParseTime(builtAt)
		b.RemovedAt = store.ParseTime(removedAt)
		if inspectJSON != "" {
			_ = json.Unmarshal([]byte(inspectJSON), &b.Inspect)
		}
		i, ok := index[version]
		if !ok {
			continue
		}
		f.Versions[i].Builds = append(f.Versions[i].Builds, b)
	}
	return f, builds.Err()
}

func (f *File) Save(home string) error {
	if home == "" {
		return nil
	}
	db, err := store.Open(home)
	if err != nil {
		return err
	}
	if f.Versions == nil {
		f.Versions = []Version{}
	}
	tx, err := db.SQL.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM history_builds WHERE product_id = ?`, f.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM history_versions WHERE product_id = ?`, f.ID); err != nil {
		return err
	}
	for _, version := range f.Versions {
		if _, err := tx.Exec(`INSERT INTO history_versions (
			product_id, version, url, upstream_version, held, first_seen_at, published_at, last_seen_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			f.ID, version.Version, version.URL, version.UpstreamVersion, store.BoolInt(version.Held),
			store.FormatTime(version.FirstSeenAt), store.FormatTime(version.PublishedAt), store.FormatTime(version.LastSeenAt),
		); err != nil {
			return err
		}
		for _, build := range version.Builds {
			inspect := ""
			if build.Inspect.Status != "" || !build.Inspect.CheckedAt.IsZero() || build.Inspect.Signer != "" || build.Inspect.Error != "" || build.Inspect.Signed != nil {
				data, err := json.Marshal(build.Inspect)
				if err != nil {
					return err
				}
				inspect = string(data)
			}
			if _, err := tx.Exec(`INSERT INTO history_builds (
				product_id, version, built_at, path, origin, sha256, size, inspect_json, removed_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				f.ID, version.Version, store.FormatTime(build.BuiltAt), build.Path, build.Origin, build.SHA256,
				build.Size, inspect, store.FormatTime(build.RemovedAt),
			); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Seen records that a version was observed. Rechecks update last_seen_at
// and fill published_at when the feed later provides it.
func (f *File) Seen(version, url, upstream string, held bool, published, now time.Time) {
	if version == "" {
		return
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	for i := range f.Versions {
		if f.Versions[i].Version != version {
			continue
		}
		v := &f.Versions[i]
		v.LastSeenAt = now
		if url != "" {
			v.URL = url
		}
		if upstream != "" {
			v.UpstreamVersion = upstream
		}
		v.Held = held
		if v.PublishedAt.IsZero() && !published.IsZero() {
			v.PublishedAt = published.UTC()
		}
		return
	}
	f.Versions = append(f.Versions, Version{
		Version:         version,
		URL:             url,
		UpstreamVersion: upstream,
		Held:            held,
		FirstSeenAt:     now,
		PublishedAt:     published.UTC(),
		LastSeenAt:      now,
	})
}

func (f *File) version(version string) *Version {
	for i := range f.Versions {
		if f.Versions[i].Version == version {
			return &f.Versions[i]
		}
	}
	return nil
}

// RecordBuild stores a successful local PKG against its version.
func (f *File) RecordBuild(version string, b Build) {
	if version == "" {
		return
	}
	v := f.version(version)
	if v == nil {
		now := b.BuiltAt
		if now.IsZero() {
			now = time.Now().UTC()
		}
		f.Seen(version, "", "", false, time.Time{}, now)
		v = f.version(version)
	}
	for i := range v.Builds {
		if v.Builds[i].RemovedAt.IsZero() && (v.Builds[i].Path == b.Path || v.Builds[i].SHA256 == b.SHA256 && b.SHA256 != "") {
			kept := v.Builds[i]
			if b.BuiltAt.IsZero() {
				b.BuiltAt = kept.BuiltAt
			}
			if b.Inspect.Status == "" {
				b.Inspect = kept.Inspect
			}
			v.Builds[i] = b
			return
		}
	}
	v.Builds = append(v.Builds, b)
}

// RecordInspect updates the current local build for a version.
func (f *File) RecordInspect(version, path string, insp Inspect) {
	v := f.version(version)
	if v == nil {
		return
	}
	for i := range v.Builds {
		if v.Builds[i].RemovedAt.IsZero() && (path == "" || v.Builds[i].Path == path) {
			v.Builds[i].Inspect = insp
			return
		}
	}
}

// ReplacePath rewrites a stored PKG path after a rename.
func (f *File) ReplacePath(oldPath, newPath string) {
	if oldPath == "" || oldPath == newPath {
		return
	}
	for i := range f.Versions {
		for j := range f.Versions[i].Builds {
			if f.Versions[i].Builds[j].Path == oldPath {
				f.Versions[i].Builds[j].Path = newPath
			}
		}
	}
}

// RecordRemoved marks the local PKG as cleaned up and keeps the stats.
func (f *File) RecordRemoved(version, path string, now time.Time) {
	v := f.version(version)
	if v == nil {
		return
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	for i := range v.Builds {
		if v.Builds[i].RemovedAt.IsZero() && (path == "" || v.Builds[i].Path == path) {
			v.Builds[i].RemovedAt = now
			return
		}
	}
}

// CurrentBuild returns the newest local build that has not been removed.
func (v Version) CurrentBuild() (Build, bool) {
	var best Build
	var ok bool
	for _, b := range v.Builds {
		if !b.RemovedAt.IsZero() {
			continue
		}
		if !ok || b.BuiltAt.After(best.BuiltAt) {
			best = b
			ok = true
		}
	}
	return best, ok
}

// LatestFirst returns versions newest first_seen first.
func (f *File) LatestFirst() []Version {
	out := append([]Version(nil), f.Versions...)
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].FirstSeenAt.Equal(out[j].FirstSeenAt) {
			return out[i].FirstSeenAt.After(out[j].FirstSeenAt)
		}
		return out[i].Version > out[j].Version
	})
	return out
}
