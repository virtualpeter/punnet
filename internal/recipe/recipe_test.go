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
	want := []string{"claude", "google-chrome", "microsoft-company-portal", "santa"}
	got := map[string]bool{}
	for _, r := range recs {
		got[r.ID] = true
		if r.Check.Kind == "" {
			t.Errorf("%s: missing check", r.ID)
		}
	}
	for _, id := range want {
		if !got[id] {
			t.Errorf("missing %s", id)
		}
	}
}

func TestValidateTrackWithin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recipe.json")
	body := `{"id":"demo","name":"Demo","check":{"kind":"json","url":"https://example.com","version":"v"},"track":{"within":"epoch"}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected track within error")
	}
}

func TestValidateRequiresCheck(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "recipe.json")
	if err := os.WriteFile(path, []byte(`{"id":"demo","name":"Demo"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected check error")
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

func TestClaudeZipToPkgRewrite(t *testing.T) {
	root := filepath.Join("..", "..", "library")
	recs, err := LoadLibrary(root)
	if err != nil {
		t.Fatal(err)
	}
	var claude *Recipe
	for _, r := range recs {
		if r.ID == "claude" {
			claude = r
			break
		}
	}
	if claude == nil {
		t.Fatal("missing claude recipe")
	}
	got := claude.ResolveDownload("20.3155.1", "https://downloads.claude.ai/releases/darwin/universal/20.3155.1/Claude-abc.zip")
	want := "https://downloads.claude.ai/releases/darwin/universal/20.3155.1/Claude-abc.pkg"
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestExpandTrackLines(t *testing.T) {
	r := &Recipe{
		ID:   "amazon-corretto",
		Name: "Amazon Corretto",
		Check: Check{
			Kind: "github-releases",
			Repo: "corretto/corretto-{line}",
		},
		Download: Download{URL: "https://example.com/corretto-{line}.pkg"},
		Track:    Track{Within: "major", Lines: []string{"17", "21"}},
		Dir:      "/tmp/amazon-corretto",
	}
	got := r.Expand()
	if len(got) != 2 {
		t.Fatalf("got %d instances", len(got))
	}
	if got[0].ID != "amazon-corretto-17" || got[0].Parent != "amazon-corretto" {
		t.Fatalf("first %#v", got[0])
	}
	if got[1].Check.Repo != "corretto/corretto-21" || got[1].Download.URL != "https://example.com/corretto-21.pkg" {
		t.Fatalf("second %#v", got[1])
	}
	if got[0].Track.Line != "17" || len(got[0].Track.Lines) != 0 {
		t.Fatalf("line %#v", got[0].Track)
	}
}

func TestRenderCrateJSON(t *testing.T) {
	src := []byte(`{"app":"{url}:Google Chrome.app","note":"{version}"}`)
	got := string(RenderCrateJSON(src, "159.0", "https://example.com/chrome.dmg", ""))
	want := `{"app":"https://example.com/chrome.dmg:Google Chrome.app","note":"159.0"}`
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}
