package hints

import (
	"os"
	"path/filepath"
	"testing"

	"punnet/internal/fetch"
)

func testdata(t *testing.T, parts ...string) string {
	t.Helper()
	return filepath.Join(append([]string{"..", "..", "testdata"}, parts...)...)
}

func TestParseHomebrew(t *testing.T) {
	data, err := os.ReadFile(testdata(t, "homebrew", "cask.json"))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := ParseHomebrew(data)
	if err != nil {
		t.Fatal(err)
	}
	chrome, ok := idx.Get("google-chrome")
	if !ok {
		t.Fatal("missing google-chrome")
	}
	if chrome.Version != "159.0.8154.113" {
		t.Fatalf("chrome version %q", chrome.Version)
	}
	if chrome.URL == "" {
		t.Fatal("chrome url missing")
	}
}

func TestImportHomebrewFromFile(t *testing.T) {
	idx, err := ImportHomebrew(fetch.New(), testdata(t, "homebrew", "cask.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := idx.Get("firefox"); !ok {
		t.Fatal("expected firefox hint")
	}
}

func TestParseInstallomatorCompanyPortal(t *testing.T) {
	body, err := os.ReadFile(testdata(t, "installomator", "fragments", "labels", "microsoftcompanyportal.sh"))
	if err != nil {
		t.Fatal(err)
	}
	item, ok := ParseInstallomatorLabel(body)
	if !ok {
		t.Fatal("parse failed")
	}
	if item.ID != "microsoftcompanyportal" {
		t.Fatalf("id %q", item.ID)
	}
	if !item.Computed {
		t.Fatal("expected computed downloadURL")
	}
	if item.CheckURL == "" {
		t.Fatal("expected MAU feed URL")
	}
	if item.TeamID != "UBF8T346G9" {
		t.Fatalf("team %q", item.TeamID)
	}
}

func TestImportInstallomatorDir(t *testing.T) {
	idx, err := ImportInstallomator(fetch.New(), testdata(t, "installomator"))
	if err != nil {
		t.Fatal(err)
	}
	santa, ok := idx.Get("santa")
	if !ok {
		t.Fatal("missing santa")
	}
	if santa.Repo != "northpolesec/santa" {
		t.Fatalf("santa repo %q", santa.Repo)
	}
	if santa.TeamID != "EQHXZ8M8AV" {
		t.Fatalf("fixture team %q", santa.TeamID)
	}
}

func TestImportAutoPkgDir(t *testing.T) {
	idx, err := ImportAutoPkg(fetch.New(), testdata(t, "autopkg"))
	if err != nil {
		t.Fatal(err)
	}
	chrome, ok := idx.Get("com.github.autopkg.download.googlechrome")
	if !ok {
		t.Fatal("missing chrome recipe")
	}
	if chrome.URL != "https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg" {
		t.Fatalf("chrome url %q", chrome.URL)
	}
	santa, ok := idx.Get("com.github.autopkg.download.santa")
	if !ok {
		t.Fatal("missing santa recipe")
	}
	if santa.Repo != "northpolesec/santa" {
		t.Fatalf("santa repo %q", santa.Repo)
	}
	if santa.CheckKind != "github-releases" {
		t.Fatalf("santa check %q", santa.CheckKind)
	}
}
