package artifact

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"punnet/internal/recipe"
)

func TestOriginVendorAndRebuilt(t *testing.T) {
	dir := t.TempDir()
	vendor := &recipe.Recipe{ID: "santa", Dir: dir}
	if err := os.WriteFile(filepath.Join(dir, "crate.json"), []byte(`{"com.northpolesec.santa":{"app":"{url}"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Origin(vendor); got != OriginVendor {
		t.Fatalf("vendor origin %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "crate.json"), []byte(`{"com.google.Chrome":{"app":{"src":"{url}:Google Chrome.app","dest":"/Applications"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Origin(vendor); got != OriginRebuilt {
		t.Fatalf("rebuilt origin %q", got)
	}
}

func TestParseNameLongestID(t *testing.T) {
	ids := []string{"amazon-corretto", "amazon-corretto-17", "santa"}
	id, version, ok := ParseName("amazon-corretto-17-17.0.21.1.2.pkg", ids)
	if !ok || id != "amazon-corretto-17" || version != "17.0.21.1.2" {
		t.Fatalf("got %s %s %v", id, version, ok)
	}
	id, version, ok = ParseName("santa-2026.11.pkg", ids)
	if !ok || id != "santa" || version != "2026.11" {
		t.Fatalf("santa %s %s %v", id, version, ok)
	}
	stems := []string{"santa", "com.northpolesec.santa"}
	id, version, ok = ParseName("com.northpolesec.santa-2026.11.pkg", stems)
	if !ok || id != "com.northpolesec.santa" || version != "2026.11" {
		t.Fatalf("bundle %s %s %v", id, version, ok)
	}
}

func TestEnsureWritesSidecar(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "demo-1.2.3.pkg")
	if err := os.WriteFile(pkg, []byte("pkg"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &recipe.Recipe{ID: "demo", Dir: dir}
	if err := os.WriteFile(filepath.Join(dir, "crate.json"), []byte(`{"com.example.demo":{"app":"{url}"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	man, err := Ensure(r, "1.2.3", "https://example.com/demo.pkg", pkg, pkgTime(t, pkg))
	if err != nil {
		t.Fatal(err)
	}
	if man.Origin != OriginVendor || man.SHA256 == "" || man.Size != 3 {
		t.Fatalf("manifest %#v", man)
	}
	if _, err := os.Stat(SidecarPath(pkg)); err != nil {
		t.Fatal(err)
	}
}

func pkgTime(t *testing.T, path string) (tm time.Time) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime().UTC()
}
