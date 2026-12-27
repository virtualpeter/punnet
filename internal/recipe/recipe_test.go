package recipe

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadLibrary(t *testing.T) {
	root := filepath.Join("..", "..", "library")
	recs, err := LoadLibrary(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"google-chrome":            CurationWanted,
		"santa":                    CurationWanted,
		"claude":                   CurationWanted,
		"microsoft-company-portal": CurationWanted,
		"xcode":                    CurationCatalog,
	}
	got := map[string]string{}
	for _, r := range recs {
		got[r.ID] = r.Curation
	}
	for id, curation := range want {
		if got[id] != curation {
			t.Errorf("%s: curation %q, want %q", id, got[id], curation)
		}
	}
}

func TestValidateRejectsBadCuration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recipe.json")
	if err := os.WriteFile(path, []byte(`{"id":"demo","name":"Demo","curation":"maybe"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected curation error")
	}
}

func TestResolveDownloadRewrite(t *testing.T) {
	r := &Recipe{
		Download: Download{
			Rewrite: []Rewrite{{From: "-Upgrade", To: "-Installer"}},
		},
	}
	got := r.ResolveDownload("5.2611.30", "https://example.com/CompanyPortal_5.2611.30-Upgrade.pkg")
	want := "https://example.com/CompanyPortal_5.2611.30-Installer.pkg"
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}
