package ops

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"punnet/internal/fetch"
	"punnet/internal/hints"
	"punnet/internal/recipe"
)

func saveHintCatalogs(t *testing.T, home string, items ...hints.Item) {
	t.Helper()
	bySource := map[string]*hints.Index{}
	for _, source := range []string{hints.SourceHomebrew, hints.SourceInstallomator, hints.SourceAutoPkg} {
		bySource[source] = &hints.Index{Source: source, FetchedAt: time.Now().UTC(), Items: map[string]hints.Item{}}
	}
	for _, item := range items {
		idx := bySource[item.Source]
		if idx == nil {
			t.Fatalf("unknown source %s", item.Source)
		}
		idx.Items[item.ID] = item
	}
	for _, idx := range bySource {
		if err := idx.Save(home); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPreviewHintDoesNotWriteLibrary(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	saveHintCatalogs(t, home, hints.Item{
		Source:    hints.SourceInstallomator,
		ID:        "santa",
		Name:      "Santa",
		URL:       "https://github.com/northpolesec/santa",
		Homepage:  "https://github.com/northpolesec/santa",
		Repo:      "northpolesec/santa",
		CheckKind: "github-releases",
	})
	e := New(lib, home)
	preview, err := e.PreviewHint("", "installomator:santa", nil)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Incomplete {
		t.Fatalf("preview %#v", preview)
	}
	if preview.Recipe == nil || preview.Recipe.Check.Kind != "github-releases" || preview.Recipe.Check.Repo != "northpolesec/santa" {
		t.Fatalf("recipe %#v", preview.Recipe)
	}
	if preview.Recipe.Name != "Santa" {
		t.Fatalf("name %q", preview.Recipe.Name)
	}
	if len(preview.CrateJSON) == 0 {
		t.Fatal("expected suggested crate.json")
	}
	if recipe.Exists(lib, preview.Recipe.ID) {
		t.Fatal("preview wrote the library")
	}
}

func TestPreviewSuspiciousPackageHint(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	idx, err := hints.ImportInstallomator(fetch.New(), filepath.Join("..", "..", "testdata", "installomator"))
	if err != nil {
		t.Fatal(err)
	}
	saveHintCatalogs(t, home, idx.Sorted()...)
	e := New(lib, home)
	preview, err := e.PreviewHint("", "installomator:suspiciouspackage", nil)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Incomplete {
		t.Fatalf("preview %#v", preview)
	}
	if preview.Recipe == nil || preview.Recipe.Check.Kind != "xml" {
		t.Fatalf("recipe %#v", preview.Recipe)
	}
	if preview.Recipe.Check.URL != "https://www.mothersruin.com/software/SuspiciousPackage/data/SuspiciousPackageVersionInfo.plist" {
		t.Fatalf("check url %q", preview.Recipe.Check.URL)
	}
	if preview.Recipe.Check.VersionKey != "CFBundleShortVersionString" {
		t.Fatalf("version key %q", preview.Recipe.Check.VersionKey)
	}
	if preview.Recipe.Download.URL != "https://mothersruin.com/software/downloads/SuspiciousPackage.dmg" {
		t.Fatalf("download %q", preview.Recipe.Download.URL)
	}
}

func TestPreviewIncompleteHint(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	saveHintCatalogs(t, home, hints.Item{
		Source: hints.SourceHomebrew,
		ID:     "mystery",
		Name:   "Mystery App",
		URL:    "https://example.com/mystery.dmg",
	})
	e := New(lib, home)
	preview, err := e.PreviewHint("", "homebrew:mystery", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Incomplete || preview.Reason == "" {
		t.Fatalf("expected incomplete preview %#v", preview)
	}
	if preview.Recipe == nil || preview.Recipe.Name != "Mystery App" {
		t.Fatalf("recipe %#v", preview.Recipe)
	}
}

func TestProbeReleaseAndAsset(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/example/santa/releases", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"tag_name":     "v2026.11",
				"name":         "2026.11",
				"published_at": "2026-11-02T00:00:00Z",
				"assets": []map[string]string{
					{"name": "santa-2026.11.dmg", "browser_download_url": "https://example.com/santa-2026.11.dmg"},
					{"name": "notes.txt", "browser_download_url": "https://example.com/notes.txt"},
				},
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	e := New(t.TempDir(), t.TempDir())
	client := fetch.New()
	client.GitHubAPI = srv.URL
	e.Client = client

	rel, err := e.Probe(ProbeOpts{
		Step: "release",
		Recipe: &recipe.Recipe{
			ID:   "santa",
			Name: "Santa",
			Check: recipe.Check{
				Kind:  "github-releases",
				Repo:  "example/santa",
				Asset: `^santa-[0-9.]+\.dmg$`,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "2026.11" {
		t.Fatalf("version %q", rel.Version)
	}
	if len(rel.Assets) != 2 {
		t.Fatalf("assets %#v", rel.Assets)
	}

	asset, err := e.Probe(ProbeOpts{
		Step: "asset",
		Recipe: &recipe.Recipe{
			ID:   "santa",
			Name: "Santa",
			Check: recipe.Check{
				Kind:  "github-releases",
				Repo:  "example/santa",
				Asset: `^santa-[0-9.]+\.dmg$`,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if asset.URL != "https://example.com/santa-2026.11.dmg" {
		t.Fatalf("url %q", asset.URL)
	}
	if len(asset.MatchedAssets) != 1 || asset.MatchedAssets[0] != "santa-2026.11.dmg" {
		t.Fatalf("matched %#v", asset.MatchedAssets)
	}
	if _, err := os.Stat(filepath.Join(e.Home, "punnet.db")); err == nil {
		t.Fatal("probe wrote home state")
	}
}
