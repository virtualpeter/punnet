package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenCreatesDatabase(t *testing.T) {
	home := t.TempDir()
	db, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Path(home)); err != nil {
		t.Fatal(err)
	}
	again, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if db != again {
		t.Fatal("expected cached handle")
	}
	empty, err := db.operationalEmpty()
	if err != nil {
		t.Fatal(err)
	}
	if !empty {
		t.Fatal("new database should be empty")
	}
}

func TestImportLegacyJSON(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "history"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "hints"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, "state.json"), `{"products":{"santa":{"version":"2026.11","checked_at":"2026-12-30T01:00:00Z"}}}`)
	write(filepath.Join(home, "jobs.json"), `{"seq":2,"jobs":[{"id":"2","kind":"check","product":"santa","status":"ok","log":"ok\n"}]}`)
	write(filepath.Join(home, "users.json"), `{"users":[{"username":"admin","password_hash":"hash","role":"admin"}]}`)
	write(filepath.Join(home, "server.json"), `{"crate":"/opt/crate"}`)
	write(filepath.Join(home, "history", "santa.json"), `{"id":"santa","versions":[{"version":"2026.11","first_seen_at":"2026-12-01T00:00:00Z","last_seen_at":"2026-12-02T00:00:00Z"}]}`)
	write(filepath.Join(home, "logs", "santa.json"), `{"id":"santa","runs":[{"kind":"check","status":"ok","log":"checked\n"}]}`)
	write(filepath.Join(home, "hints", "homebrew.json"), `{"source":"homebrew","fetched_at":"2026-12-30T01:00:00Z","items":{"santa":{"id":"santa","name":"Santa"}}}`)

	db, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	var version string
	if err := db.SQL.QueryRow(`SELECT version FROM product_state WHERE id = 'santa'`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != "2026.11" {
		t.Fatalf("state %q", version)
	}
	var jobLog string
	if err := db.SQL.QueryRow(`SELECT log FROM jobs WHERE id = '2'`).Scan(&jobLog); err != nil {
		t.Fatal(err)
	}
	if jobLog != "ok\n" {
		t.Fatalf("job log %q", jobLog)
	}
	var user string
	if err := db.SQL.QueryRow(`SELECT username FROM users`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if user != "admin" {
		t.Fatalf("user %q", user)
	}
	raw, err := LoadRuntimeJSON(home)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"crate":"/opt/crate"}` {
		t.Fatalf("runtime %s", raw)
	}
	var hist string
	if err := db.SQL.QueryRow(`SELECT version FROM history_versions WHERE product_id = 'santa'`).Scan(&hist); err != nil {
		t.Fatal(err)
	}
	if hist != "2026.11" {
		t.Fatalf("history %q", hist)
	}
	var runLog string
	if err := db.SQL.QueryRow(`SELECT log FROM product_runs WHERE product_id = 'santa'`).Scan(&runLog); err != nil {
		t.Fatal(err)
	}
	if runLog != "checked\n" {
		t.Fatalf("run log %q", runLog)
	}
	var hint string
	if err := db.SQL.QueryRow(`SELECT name FROM hint_items WHERE source = 'homebrew' AND id = 'santa'`).Scan(&hint); err != nil {
		t.Fatal(err)
	}
	if hint != "Santa" {
		t.Fatalf("hint %q", hint)
	}
	for _, path := range []string{
		filepath.Join(home, "state.json"),
		filepath.Join(home, "jobs.json"),
		filepath.Join(home, "users.json"),
		filepath.Join(home, "server.json"),
		filepath.Join(home, "history", "santa.json"),
		filepath.Join(home, "logs", "santa.json"),
		filepath.Join(home, "hints", "homebrew.json"),
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("legacy file still present: %s", path)
		}
		if _, err := os.Stat(path + ".migrated"); err != nil {
			t.Fatalf("missing migrated %s: %v", path, err)
		}
	}
}

func TestRuntimeRoundTrip(t *testing.T) {
	home := t.TempDir()
	if err := SaveRuntimeJSON(home, []byte(`{"library":"/tmp/lib"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRuntimeJSON(home)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "{\"library\":\"/tmp/lib\"}\n" {
		t.Fatalf("runtime %q", got)
	}
}

func TestTimeRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 30, 1, 2, 3, 4, time.UTC)
	got := ParseTime(FormatTime(now))
	if !got.Equal(now) {
		t.Fatalf("time %s", got)
	}
	if !ParseTime("").IsZero() {
		t.Fatal("empty time")
	}
}
