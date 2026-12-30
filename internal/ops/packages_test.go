package ops

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"punnet/internal/artifact"
	"punnet/internal/history"
	"punnet/internal/state"
)

func writeDemoLibrary(t *testing.T, lib string) {
	t.Helper()
	dir := filepath.Join(lib, "demo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "recipe.json"), []byte(`{"id":"demo","name":"Demo","check":{"kind":"json","url":"https://example.com","version":"v"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "crate.json"), []byte(`{"com.example.demo":{"app":"{url}"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePkg(t *testing.T, dir, name, version string, built time.Time) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(version), 0o644); err != nil {
		t.Fatal(err)
	}
	man := &artifact.Manifest{ID: "demo", Version: version, URL: "https://example.com/" + version, Pkg: path, BuiltAt: built, Origin: artifact.OriginVendor, SHA256: version, Size: int64(len(version))}
	if err := man.Save(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPackagesListAndDeleteLatest(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	writeDemoLibrary(t, lib)
	pkgDir := filepath.Join(home, "pkgs")
	if err := os.Mkdir(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	older := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	newer := older.Add(time.Hour)
	oldPath := writePkg(t, pkgDir, "demo-1.2.2.pkg", "1.2.2", older)
	newPath := writePkg(t, pkgDir, "demo-1.2.3.pkg", "1.2.3", newer)
	st := &state.File{Products: map[string]state.Record{
		"demo": {Version: "1.2.3", BuiltVersion: "1.2.3", BuiltPath: newPath, BuiltAt: newer, BuiltURL: "https://example.com/1.2.3"},
	}}
	if err := st.Save(home); err != nil {
		t.Fatal(err)
	}
	hist := &history.File{ID: "demo"}
	hist.Seen("1.2.2", "", "1.2.2", false, time.Time{}, older)
	hist.RecordBuild("1.2.2", history.Build{BuiltAt: older, Path: oldPath, Origin: artifact.OriginVendor})
	hist.Seen("1.2.3", "", "1.2.3", false, time.Time{}, newer)
	hist.RecordBuild("1.2.3", history.Build{BuiltAt: newer, Path: newPath, Origin: artifact.OriginVendor})
	if err := hist.Save(home); err != nil {
		t.Fatal(err)
	}

	eng := New(lib, home)
	pkgs, err := eng.Packages("demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 2 {
		t.Fatalf("packages %d", len(pkgs))
	}
	if pkgs[0].Name != "demo-1.2.3.pkg" || !pkgs[0].Latest {
		t.Fatalf("newest %+v", pkgs[0])
	}
	if pkgs[1].Name != "demo-1.2.2.pkg" || pkgs[1].Latest {
		t.Fatalf("older %+v", pkgs[1])
	}

	if err := eng.DeletePackage("demo", "demo-1.2.3.pkg"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Fatal("latest pkg still present")
	}
	if _, err := os.Stat(artifact.SidecarPath(newPath)); !os.IsNotExist(err) {
		t.Fatal("latest sidecar still present")
	}
	got, err := state.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := got.Get("demo")
	if rec.BuiltPath != oldPath || rec.BuiltVersion != "1.2.2" {
		t.Fatalf("state after delete %+v", rec)
	}
	hist, err = history.Load(home, "demo")
	if err != nil {
		t.Fatal(err)
	}
	var removed bool
	for _, v := range hist.Versions {
		if v.Version != "1.2.3" {
			continue
		}
		for _, b := range v.Builds {
			if b.Path == newPath && !b.RemovedAt.IsZero() {
				removed = true
			}
		}
	}
	if !removed {
		t.Fatal("history did not record removal")
	}

	if err := eng.DeletePackage("demo", "../demo-1.2.2.pkg"); err == nil {
		t.Fatal("expected invalid name")
	}
	if err := eng.DeletePackage("demo", "other-1.0.0.pkg"); err == nil {
		t.Fatal("expected unknown package")
	}

	path, err := eng.PackageFile("demo", "demo-1.2.2.pkg", false)
	if err != nil || path != oldPath {
		t.Fatalf("package file %q %v", path, err)
	}
	side, err := eng.PackageFile("demo", "demo-1.2.2.pkg", true)
	if err != nil || side != artifact.SidecarPath(oldPath) {
		t.Fatalf("sidecar file %q %v", side, err)
	}
}
