package retain

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"punnet/internal/artifact"
	"punnet/internal/history"
	"punnet/internal/recipe"
)

func TestKeepDefaultAndOverride(t *testing.T) {
	if Keep(&recipe.Recipe{}) != 3 {
		t.Fatal("default keep")
	}
	if Keep(&recipe.Recipe{Retain: 5}) != 5 {
		t.Fatal("override keep")
	}
}

func TestPruneKeepsLastNAndHistory(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "pkgs")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := &recipe.Recipe{ID: "santa", Retain: 2}
	ids := []string{"santa"}
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	hist := &history.File{ID: "santa"}
	for i, version := range []string{"2026.9", "2026.10", "2026.11"} {
		pkg := filepath.Join(dir, "santa-"+version+".pkg")
		if err := os.WriteFile(pkg, []byte(version), 0o644); err != nil {
			t.Fatal(err)
		}
		built := base.Add(time.Duration(i) * time.Hour)
		man := &artifact.Manifest{ID: "santa", Version: version, Pkg: pkg, BuiltAt: built, Origin: artifact.OriginVendor, SHA256: version, Size: int64(len(version))}
		if err := man.Save(); err != nil {
			t.Fatal(err)
		}
		hist.Seen(version, "", version, false, time.Time{}, built)
		hist.RecordBuild(version, history.Build{BuiltAt: built, Path: pkg, Origin: artifact.OriginVendor, SHA256: version, Size: int64(len(version))})
	}
	if err := hist.Save(home); err != nil {
		t.Fatal(err)
	}
	removed, err := Prune(home, dir, r, ids, base.Add(4*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 {
		t.Fatalf("removed %#v", removed)
	}
	if _, err := os.Stat(filepath.Join(dir, "santa-2026.9.pkg")); !os.IsNotExist(err) {
		t.Fatal("oldest pkg should be gone")
	}
	if _, err := os.Stat(filepath.Join(dir, "santa-2026.9.json")); !os.IsNotExist(err) {
		t.Fatal("oldest sidecar should be gone")
	}
	if _, err := os.Stat(filepath.Join(dir, "santa-2026.11.pkg")); err != nil {
		t.Fatal(err)
	}
	got, err := history.Load(home, "santa")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, v := range got.Versions {
		if v.Version != "2026.9" {
			continue
		}
		found = true
		if len(v.Builds) != 1 || v.Builds[0].SHA256 != "2026.9" || v.Builds[0].RemovedAt.IsZero() {
			t.Fatalf("history %#v", v)
		}
	}
	if !found {
		t.Fatal("pruned version missing from history")
	}
}

func TestPruneKeepsTrackLinesSeparate(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "pkgs")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ids := []string{"amazon-corretto-17", "amazon-corretto-21"}
	write := func(id, version string, hour int) {
		pkg := filepath.Join(dir, id+"-"+version+".pkg")
		if err := os.WriteFile(pkg, []byte(version), 0o644); err != nil {
			t.Fatal(err)
		}
		man := &artifact.Manifest{
			ID: id, Version: version, Pkg: pkg,
			BuiltAt: time.Date(2026, 12, 1, hour, 0, 0, 0, time.UTC),
			Origin:  artifact.OriginVendor,
		}
		if err := man.Save(); err != nil {
			t.Fatal(err)
		}
	}
	write("amazon-corretto-17", "17.0.1", 1)
	write("amazon-corretto-17", "17.0.2", 2)
	write("amazon-corretto-21", "21.0.1", 1)
	r := &recipe.Recipe{ID: "amazon-corretto-17", Retain: 1}
	removed, err := Prune(home, dir, r, ids, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 {
		t.Fatalf("removed %#v", removed)
	}
	if _, err := os.Stat(filepath.Join(dir, "amazon-corretto-21-21.0.1.pkg")); err != nil {
		t.Fatal("other line should stay")
	}
	if _, err := os.Stat(filepath.Join(dir, "amazon-corretto-17-17.0.2.pkg")); err != nil {
		t.Fatal("kept line build missing")
	}
}
