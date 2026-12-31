package hints

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"punnet/internal/fetch"
	"punnet/internal/store"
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
	suspicious, ok := idx.Get("suspiciouspackage")
	if !ok {
		t.Fatal("missing suspiciouspackage")
	}
	if suspicious.CheckKind != "xml" || suspicious.VersionKey != "CFBundleShortVersionString" {
		t.Fatalf("suspicious %#v", suspicious)
	}
}

func TestParseInstallomatorSuspiciousPackage(t *testing.T) {
	body, err := os.ReadFile(testdata(t, "installomator", "fragments", "labels", "suspiciouspackage.sh"))
	if err != nil {
		t.Fatal(err)
	}
	item, ok := ParseInstallomatorLabel(body)
	if !ok {
		t.Fatal("parse failed")
	}
	if item.URL != "https://mothersruin.com/software/downloads/SuspiciousPackage.dmg" {
		t.Fatalf("url %q", item.URL)
	}
	if item.CheckKind != "xml" {
		t.Fatalf("kind %q", item.CheckKind)
	}
	if item.CheckURL != "https://www.mothersruin.com/software/SuspiciousPackage/data/SuspiciousPackageVersionInfo.plist" {
		t.Fatalf("check url %q", item.CheckURL)
	}
	if item.VersionKey != "CFBundleShortVersionString" {
		t.Fatalf("version key %q", item.VersionKey)
	}
	if item.TeamID != "936EB786NH" {
		t.Fatalf("team %q", item.TeamID)
	}
}

func TestParseInstallomatorJSONAndVersionTemplate(t *testing.T) {
	shottrBody, err := os.ReadFile(testdata(t, "installomator", "fragments", "labels", "shottr.sh"))
	if err != nil {
		t.Fatal(err)
	}
	shottr, ok := ParseInstallomatorLabel(shottrBody)
	if !ok {
		t.Fatal("shottr parse failed")
	}
	if shottr.CheckKind != "json" || shottr.CheckURL != "https://shottr.cc/api/version.json" {
		t.Fatalf("shottr %#v", shottr)
	}
	if shottr.VersionPath != "latestVersion" {
		t.Fatalf("shottr path %q", shottr.VersionPath)
	}

	nodeBody, err := os.ReadFile(testdata(t, "installomator", "fragments", "labels", "nodejs.sh"))
	if err != nil {
		t.Fatal(err)
	}
	node, ok := ParseInstallomatorLabel(nodeBody)
	if !ok {
		t.Fatal("nodejs parse failed")
	}
	if node.URL != "https://nodejs.org/dist/{version}/node-{version}.pkg" {
		t.Fatalf("nodejs url %q", node.URL)
	}
	if node.CheckKind != "json" || node.CheckURL != "https://nodejs.org/dist/index.json" {
		t.Fatalf("nodejs %#v", node)
	}
}

func TestParseInstallomatorRejectsRegexFeed(t *testing.T) {
	item, ok := ParseInstallomatorLabel([]byte(`regexfeed)
 name="Regex Feed"
 type="dmg"
 downloadURL="https://example.com/App.dmg"
 appNewVersion=$(curl -fs https://example.com/notes.html | grep -oE 'https://example.com/App-[0-9.]+\\.dmg')
 expectedTeamID="ABCD123456"
 ;;
`))
	if !ok {
		t.Fatal("parse failed")
	}
	if strings.Contains(item.CheckURL, "[") || strings.Contains(item.CheckURL, "\\") {
		t.Fatalf("kept regex fragment %q", item.CheckURL)
	}
	if item.CheckURL != "https://example.com/notes.html" {
		t.Fatalf("check url %q", item.CheckURL)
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

func TestNeedsImportWhenInstallomatorParserStale(t *testing.T) {
	home := t.TempDir()
	for _, source := range []string{SourceHomebrew, SourceInstallomator, SourceAutoPkg} {
		idx := &Index{Source: source, FetchedAt: time.Now().UTC(), Items: map[string]Item{}}
		if err := idx.Save(home); err != nil {
			t.Fatal(err)
		}
	}
	indexes, err := LoadAll(home)
	if err != nil {
		t.Fatal(err)
	}
	if NeedsImport(home, indexes) {
		t.Fatal("fresh catalogs should not need import")
	}
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetMeta(installomatorParserMeta, "1"); err != nil {
		t.Fatal(err)
	}
	if !NeedsImport(home, indexes) {
		t.Fatal("stale Installomator parser should reimport")
	}
}
