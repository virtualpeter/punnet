package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (db *DB) importLegacy() error {
	done, err := db.Meta("legacy_imported")
	if err != nil {
		return err
	}
	if done == "1" {
		return nil
	}
	empty, err := db.operationalEmpty()
	if err != nil {
		return err
	}
	files := legacyFiles(db.Home)
	if empty && len(files) > 0 {
		if err := db.importFiles(files); err != nil {
			return err
		}
		if err := renameLegacy(files); err != nil {
			return err
		}
	}
	return db.SetMeta("legacy_imported", "1")
}

func (db *DB) operationalEmpty() (bool, error) {
	tables := []string{
		"runtime_config", "users", "product_state", "history_versions",
		"jobs", "product_runs", "hint_indexes", "hint_items",
	}
	for _, table := range tables {
		var n int
		if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return false, nil
		}
	}
	return true, nil
}

func legacyFiles(home string) []string {
	var files []string
	add := func(path string) {
		if _, err := os.Stat(path); err == nil {
			files = append(files, path)
		}
	}
	add(filepath.Join(home, "state.json"))
	add(filepath.Join(home, "jobs.json"))
	add(filepath.Join(home, "users.json"))
	add(filepath.Join(home, "server.json"))
	for _, dir := range []string{"logs", "history", "hints"} {
		matches, _ := filepath.Glob(filepath.Join(home, dir, "*.json"))
		files = append(files, matches...)
	}
	return files
}

func renameLegacy(files []string) error {
	for _, path := range files {
		if err := os.Rename(path, path+".migrated"); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (db *DB) importFiles(files []string) error {
	tx, err := db.SQL.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		base := filepath.Base(path)
		dir := filepath.Base(filepath.Dir(path))
		switch {
		case base == "state.json":
			if err := importState(tx, data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		case base == "jobs.json":
			if err := importJobs(tx, data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		case base == "users.json":
			if err := importUsers(tx, data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		case base == "server.json":
			if err := importRuntime(tx, data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		case dir == "history":
			if err := importHistory(tx, strings.TrimSuffix(base, ".json"), data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		case dir == "logs":
			if err := importLogs(tx, strings.TrimSuffix(base, ".json"), data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		case dir == "hints":
			if err := importHints(tx, strings.TrimSuffix(base, ".json"), data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	return tx.Commit()
}

type legacyState struct {
	Products map[string]legacyRecord `json:"products"`
}

type legacyRecord struct {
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

func importState(tx *sql.Tx, data []byte) error {
	var file legacyState
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	for id, rec := range file.Products {
		if _, err := tx.Exec(`INSERT INTO product_state (
			id, version, url, upstream_version, upstream_url, held, checked_at, error,
			built_version, built_url, built_path, built_at, build_error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, rec.Version, rec.URL, rec.UpstreamVersion, rec.UpstreamURL, BoolInt(rec.Held),
			FormatTime(rec.CheckedAt), rec.Error, rec.BuiltVersion, rec.BuiltURL, rec.BuiltPath,
			FormatTime(rec.BuiltAt), rec.BuildError,
		); err != nil {
			return err
		}
	}
	return nil
}

type legacyJobs struct {
	Seq  int         `json:"seq"`
	Jobs []legacyJob `json:"jobs"`
}

type legacyJob struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Product    string    `json:"product,omitempty"`
	Parent     string    `json:"parent,omitempty"`
	Children   []string  `json:"children,omitempty"`
	Lane       string    `json:"lane,omitempty"`
	Status     string    `json:"status"`
	Error      string    `json:"error,omitempty"`
	Log        string    `json:"log,omitempty"`
	Force      bool      `json:"force,omitempty"`
	ForceCheck bool      `json:"force_check,omitempty"`
	StartedAt  time.Time `json:"started_at,omitzero"`
	EndedAt    time.Time `json:"ended_at,omitzero"`
}

func importJobs(tx *sql.Tx, data []byte) error {
	var file legacyJobs
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO meta (key, value) VALUES ('job_seq', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, fmt.Sprintf("%d", file.Seq)); err != nil {
		return err
	}
	for i, job := range file.Jobs {
		if _, err := tx.Exec(`INSERT INTO jobs (
			id, kind, product, parent, lane, status, error, log, force, force_check, started_at, ended_at, position
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			job.ID, job.Kind, job.Product, job.Parent, job.Lane, job.Status, job.Error, job.Log,
			BoolInt(job.Force), BoolInt(job.ForceCheck), FormatTime(job.StartedAt), FormatTime(job.EndedAt), i,
		); err != nil {
			return err
		}
		for j, child := range job.Children {
			if _, err := tx.Exec(`INSERT INTO job_children (parent_id, child_id, position) VALUES (?, ?, ?)`, job.ID, child, j); err != nil {
				return err
			}
		}
	}
	return nil
}

type legacyUsers struct {
	Users []legacyUser `json:"users"`
}

type legacyUser struct {
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"`
	Role         string `json:"role"`
	Disabled     bool   `json:"disabled,omitempty"`
}

func importUsers(tx *sql.Tx, data []byte) error {
	var file legacyUsers
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	for _, user := range file.Users {
		if _, err := tx.Exec(`INSERT INTO users (username, password_hash, role, disabled) VALUES (?, ?, ?, ?)`,
			user.Username, user.PasswordHash, user.Role, BoolInt(user.Disabled)); err != nil {
			return err
		}
	}
	return nil
}

func importRuntime(tx *sql.Tx, data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO runtime_config (id, json) VALUES (1, ?) ON CONFLICT(id) DO UPDATE SET json = excluded.json`, string(data))
	return err
}

type legacyHistory struct {
	ID       string          `json:"id"`
	Versions []legacyVersion `json:"versions"`
}

type legacyVersion struct {
	Version         string        `json:"version"`
	URL             string        `json:"url,omitempty"`
	UpstreamVersion string        `json:"upstream_version,omitempty"`
	Held            bool          `json:"held,omitempty"`
	FirstSeenAt     time.Time     `json:"first_seen_at"`
	PublishedAt     time.Time     `json:"published_at,omitzero"`
	LastSeenAt      time.Time     `json:"last_seen_at"`
	Builds          []legacyBuild `json:"builds,omitempty"`
}

type legacyBuild struct {
	BuiltAt   time.Time       `json:"built_at"`
	Path      string          `json:"path,omitempty"`
	Origin    string          `json:"origin,omitempty"`
	SHA256    string          `json:"sha256,omitempty"`
	Size      int64           `json:"size,omitempty"`
	Inspect   json.RawMessage `json:"inspect,omitempty"`
	RemovedAt time.Time       `json:"removed_at,omitzero"`
}

func importHistory(tx *sql.Tx, id string, data []byte) error {
	var file legacyHistory
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	if file.ID != "" {
		id = file.ID
	}
	for _, version := range file.Versions {
		if _, err := tx.Exec(`INSERT INTO history_versions (
			product_id, version, url, upstream_version, held, first_seen_at, published_at, last_seen_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, version.Version, version.URL, version.UpstreamVersion, BoolInt(version.Held),
			FormatTime(version.FirstSeenAt), FormatTime(version.PublishedAt), FormatTime(version.LastSeenAt),
		); err != nil {
			return err
		}
		for _, build := range version.Builds {
			inspect := ""
			if len(build.Inspect) > 0 && string(build.Inspect) != "null" && string(build.Inspect) != "{}" {
				inspect = string(build.Inspect)
			}
			if _, err := tx.Exec(`INSERT INTO history_builds (
				product_id, version, built_at, path, origin, sha256, size, inspect_json, removed_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				id, version.Version, FormatTime(build.BuiltAt), build.Path, build.Origin, build.SHA256,
				build.Size, inspect, FormatTime(build.RemovedAt),
			); err != nil {
				return err
			}
		}
	}
	return nil
}

type legacyLogs struct {
	ID   string      `json:"id"`
	Runs []legacyRun `json:"runs"`
}

type legacyRun struct {
	JobID     string    `json:"job_id,omitempty"`
	Kind      string    `json:"kind"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	Log       string    `json:"log,omitempty"`
	StartedAt time.Time `json:"started_at,omitzero"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
}

func importLogs(tx *sql.Tx, id string, data []byte) error {
	var file legacyLogs
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	if file.ID != "" {
		id = file.ID
	}
	for _, run := range file.Runs {
		if _, err := tx.Exec(`INSERT INTO product_runs (
			product_id, job_id, kind, status, error, log, started_at, ended_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, run.JobID, run.Kind, run.Status, run.Error, run.Log, FormatTime(run.StartedAt), FormatTime(run.EndedAt),
		); err != nil {
			return err
		}
	}
	return nil
}

type legacyHints struct {
	Source    string                `json:"source"`
	FetchedAt time.Time             `json:"fetched_at"`
	Items     map[string]legacyItem `json:"items"`
}

type legacyItem struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Version   string `json:"version,omitempty"`
	URL       string `json:"url,omitempty"`
	Homepage  string `json:"homepage,omitempty"`
	TeamID    string `json:"team_id,omitempty"`
	Type      string `json:"type,omitempty"`
	CheckKind string `json:"check_kind,omitempty"`
	CheckURL  string `json:"check_url,omitempty"`
	Repo      string `json:"repo,omitempty"`
	Computed  bool   `json:"computed,omitempty"`
	Notes     string `json:"notes,omitempty"`
}

func importHints(tx *sql.Tx, source string, data []byte) error {
	var file legacyHints
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	if file.Source != "" {
		source = file.Source
	}
	if _, err := tx.Exec(`INSERT INTO hint_indexes (source, fetched_at) VALUES (?, ?) ON CONFLICT(source) DO UPDATE SET fetched_at = excluded.fetched_at`,
		source, FormatTime(file.FetchedAt)); err != nil {
		return err
	}
	for id, item := range file.Items {
		if item.ID != "" {
			id = item.ID
		}
		itemSource := item.Source
		if itemSource == "" {
			itemSource = source
		}
		if _, err := tx.Exec(`INSERT INTO hint_items (
			source, id, name, version, url, homepage, team_id, type, check_kind, check_url, repo, computed, notes
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			itemSource, id, item.Name, item.Version, item.URL, item.Homepage, item.TeamID, item.Type,
			item.CheckKind, item.CheckURL, item.Repo, BoolInt(item.Computed), item.Notes,
		); err != nil {
			return err
		}
	}
	return nil
}

// LoadRuntimeJSON returns the stored dashboard overlay, or nil if none.
func LoadRuntimeJSON(home string) ([]byte, error) {
	db, err := Open(home)
	if err != nil {
		return nil, err
	}
	var raw string
	err = db.SQL.QueryRow(`SELECT json FROM runtime_config WHERE id = 1`).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []byte(raw), nil
}

// SaveRuntimeJSON stores the dashboard overlay.
func SaveRuntimeJSON(home string, data []byte) error {
	db, err := Open(home)
	if err != nil {
		return err
	}
	_, err = db.SQL.Exec(`INSERT INTO runtime_config (id, json) VALUES (1, ?) ON CONFLICT(id) DO UPDATE SET json = excluded.json`, string(data))
	return err
}
