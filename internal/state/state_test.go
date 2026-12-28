package state

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveLoad(t *testing.T) {
	home := t.TempDir()
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	f.Put("santa", Record{Version: "2026.11", URL: "https://example.com/santa.dmg", CheckedAt: time.Unix(0, 0).UTC()})
	if err := f.Save(home); err != nil {
		t.Fatal(err)
	}
	got, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := got.Get("santa")
	if !ok || rec.Version != "2026.11" {
		t.Fatalf("got %#v", rec)
	}
}

func TestAlreadyBuilt(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "santa-2026.11.pkg")
	if err := os.WriteFile(pkg, []byte("pkg"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := Record{BuiltVersion: "2026.11", BuiltURL: "https://example.com/santa.dmg", BuiltPath: pkg}
	if !rec.AlreadyBuilt("2026.11", "https://example.com/santa.dmg") {
		t.Fatal("expected already built")
	}
	if rec.AlreadyBuilt("2026.12", "https://example.com/santa.dmg") {
		t.Fatal("new version should rebuild")
	}
}
