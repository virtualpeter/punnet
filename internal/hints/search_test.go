package hints

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchRanksExactName(t *testing.T) {
	indexes := map[string]*Index{
		SourceHomebrew: {
			Source: SourceHomebrew,
			Items: map[string]Item{
				"firefox":       {Source: SourceHomebrew, ID: "firefox", Name: "Mozilla Firefox"},
				"firefox-beta":  {Source: SourceHomebrew, ID: "firefox-beta", Name: "Firefox Beta"},
				"google-chrome": {Source: SourceHomebrew, ID: "google-chrome", Name: "Google Chrome"},
			},
		},
		SourceInstallomator: {
			Source: SourceInstallomator,
			Items: map[string]Item{
				"firefox": {Source: SourceInstallomator, ID: "firefox", Name: "Firefox"},
			},
		},
	}
	got := Search(indexes, "firefox")
	if len(got) < 2 {
		t.Fatalf("got %#v", got)
	}
	if got[0].Name != "Firefox" && got[0].ID != "firefox" {
		t.Fatalf("expected exact firefox first, got %#v", got[0])
	}
}

func TestPromoteInstallomatorGitHub(t *testing.T) {
	promo, err := Promote(nil, Item{
		Source: SourceInstallomator,
		ID:     "santa",
		Name:   "Santa",
		Repo:   "northpolesec/santa",
		TeamID: "ZMCG7MLDV9",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if promo.Incomplete {
		t.Fatalf("unexpected incomplete: %s", promo.Reason)
	}
	if promo.Recipe.ID != "santa" || promo.Recipe.Check.Kind != "github-releases" {
		t.Fatalf("recipe %#v", promo.Recipe)
	}
}

func TestPromoteSuspiciousPackage(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "testdata", "installomator", "fragments", "labels", "suspiciouspackage.sh"))
	if err != nil {
		t.Fatal(err)
	}
	item, ok := ParseInstallomatorLabel(body)
	if !ok {
		t.Fatal("parse failed")
	}
	promo, err := Promote(nil, item, "")
	if err != nil {
		t.Fatal(err)
	}
	if promo.Incomplete {
		t.Fatalf("unexpected incomplete: %s", promo.Reason)
	}
	if promo.Recipe.Check.Kind != "xml" {
		t.Fatalf("kind %q", promo.Recipe.Check.Kind)
	}
	if promo.Recipe.Check.URL != "https://www.mothersruin.com/software/SuspiciousPackage/data/SuspiciousPackageVersionInfo.plist" {
		t.Fatalf("check url %q", promo.Recipe.Check.URL)
	}
	if promo.Recipe.Check.VersionKey != "CFBundleShortVersionString" {
		t.Fatalf("version key %q", promo.Recipe.Check.VersionKey)
	}
	if promo.Recipe.Download.URL != "https://mothersruin.com/software/downloads/SuspiciousPackage.dmg" {
		t.Fatalf("download %q", promo.Recipe.Download.URL)
	}
}

func TestPromoteFeedPlist(t *testing.T) {
	promo, err := Promote(nil, Item{
		Source:     SourceInstallomator,
		ID:         "suspiciouspackage",
		Name:       "Suspicious Package",
		URL:        "https://mothersruin.com/software/downloads/SuspiciousPackage.dmg",
		CheckKind:  "feed",
		CheckURL:   "https://www.mothersruin.com/software/SuspiciousPackage/data/SuspiciousPackageVersionInfo.plist",
		VersionKey: "CFBundleShortVersionString",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if promo.Incomplete || promo.Recipe.Check.Kind != "xml" {
		t.Fatalf("promo %#v", promo)
	}
}

func TestPromoteJSONHint(t *testing.T) {
	promo, err := Promote(nil, Item{
		Source:      SourceInstallomator,
		ID:          "shottr",
		Name:        "Shottr",
		CheckKind:   "json",
		CheckURL:    "https://shottr.cc/api/version.json",
		VersionPath: "latestVersion",
		Computed:    true,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if promo.Incomplete || promo.Recipe.Check.Kind != "json" || promo.Recipe.Check.Version != "latestVersion" {
		t.Fatalf("promo %#v", promo)
	}
}

func TestPromoteVersionTemplateDownload(t *testing.T) {
	promo, err := Promote(nil, Item{
		Source:    SourceInstallomator,
		ID:        "nodejs",
		Name:      "nodejs",
		URL:       "https://nodejs.org/dist/{version}/node-{version}.pkg",
		CheckKind: "json",
		CheckURL:  "https://nodejs.org/dist/index.json",
		Computed:  true,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if promo.Recipe.Download.URL != "https://nodejs.org/dist/{version}/node-{version}.pkg" {
		t.Fatalf("download %q", promo.Recipe.Download.URL)
	}
	if !promo.Incomplete {
		t.Fatal("expected incomplete json hint without a version path")
	}
}

func TestPromoteHomebrewIsCatalog(t *testing.T) {
	promo, err := Promote(nil, Item{
		Source:   SourceHomebrew,
		ID:       "firefox",
		Name:     "Mozilla Firefox",
		URL:      "https://download.mozilla.org/?product=firefox-latest&os=osx",
		Homepage: "https://www.mozilla.org/firefox/",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !promo.Incomplete {
		t.Fatalf("promo %#v", promo)
	}
}

func TestLibraryIDFromAutoPkg(t *testing.T) {
	got := LibraryID(Item{Source: SourceAutoPkg, ID: "com.github.autopkg.download.googlechrome"})
	if got != "googlechrome" {
		t.Fatalf("got %s", got)
	}
}

func TestProductKeyJoinsExcelHints(t *testing.T) {
	a := ProductKey(Item{ID: "com.github.autopkg.download.MSExcel2019", Name: "MSExcel2019"})
	b := ProductKey(Item{ID: "microsoftexcel", Name: "Microsoft Excel"})
	c := ProductKey(Item{ID: "microsoft-excel", Name: "Microsoft Excel"})
	if a != "excel" || b != "excel" || c != "excel" {
		t.Fatalf("keys %q %q %q", a, b, c)
	}
	if got := LibraryID(Item{Source: SourceAutoPkg, ID: "com.github.autopkg.download.MSExcel2019", Name: "MSExcel2019"}); got != "microsoft-excel" {
		t.Fatalf("library id %s", got)
	}
}

func TestGroupCorrettoMajors(t *testing.T) {
	matches := []Item{
		{Source: SourceInstallomator, ID: "amazoncorretto11jdk", Name: "Amazon Corretto 11 JDK", URL: "https://corretto.aws/downloads/latest/amazon-corretto-11-${cpu_arch}-macos-jdk.pkg"},
		{Source: SourceInstallomator, ID: "amazoncorretto21jdk", Name: "Amazon Corretto 21 JDK", URL: "https://corretto.aws/downloads/latest/amazon-corretto-21-${cpu_arch}-macos-jdk.pkg"},
	}
	groups := GroupMatches(matches)
	if len(groups) != 1 || groups[0].Key != "amazon-corretto" {
		t.Fatalf("groups %#v", groups)
	}
	if strings.Join(groups[0].Lines, ",") != "11,21" {
		t.Fatalf("lines %#v", groups[0].Lines)
	}
	promo, ok := PromoteFamily(matches[1], matches, "", []string{"17", "21"})
	if !ok {
		t.Fatal("expected family promotion")
	}
	if promo.Recipe.ID != "amazon-corretto" || promo.Recipe.Check.Kind != "http" {
		t.Fatalf("recipe %#v", promo.Recipe)
	}
	if promo.Recipe.Check.URL != "https://corretto.aws/downloads/latest/amazon-corretto-{line}-{arch}-macos-jdk.pkg" {
		t.Fatalf("url %s", promo.Recipe.Check.URL)
	}
	homebrew := Item{Source: SourceHomebrew, ID: "corretto@8", Name: "AWS Corretto JDK", URL: "https://corretto.aws/downloads/resources/8.514.01.1/amazon-corretto-8.514.01.1-macosx-aarch64.pkg", Version: "8.514.01.1"}
	promo, ok = PromoteFamily(homebrew, append(matches, homebrew), "", []string{"17", "21"})
	if !ok || promo.Recipe.Check.URL != "https://corretto.aws/downloads/latest/amazon-corretto-{line}-{arch}-macos-jdk.pkg" {
		t.Fatalf("homebrew family %#v", promo.Recipe)
	}
	if strings.Join(promo.Recipe.Track.Lines, ",") != "17,21" {
		t.Fatalf("track %#v", promo.Recipe.Track)
	}
}

func TestSearchStandaloneExcelInstaller(t *testing.T) {
	indexes := map[string]*Index{
		SourceHomebrew: {
			Source: SourceHomebrew,
			Items: map[string]Item{
				"microsoft-excel": {
					Source: SourceHomebrew, ID: "microsoft-excel", Name: "Microsoft Excel",
					URL: "https://example.com/Microsoft_Excel_16.118_Installer.pkg", Version: "16.118",
				},
			},
		},
		SourceInstallomator: {
			Source: SourceInstallomator,
			Items: map[string]Item{
				"microsoftexcel": {
					Source: SourceInstallomator, ID: "microsoftexcel", Name: "Microsoft Excel",
					CheckURL: "https://example.com/MacAutoupdate/0409XCEL2019.xml", Computed: true,
				},
				"microsoftexcelreset": {Source: SourceInstallomator, ID: "microsoftexcelreset", Name: "Microsoft Excel Reset"},
			},
		},
		SourceAutoPkg: {
			Source: SourceAutoPkg,
			Items: map[string]Item{
				"com.github.autopkg.download.MSExcel2016": {Source: SourceAutoPkg, ID: "com.github.autopkg.download.MSExcel2016", Name: "MSExcel2016"},
			},
		},
	}
	got := Search(indexes, "standalone excel installer")
	if len(got) == 0 {
		t.Fatal("expected excel matches")
	}
	if got[0].ID != "microsoftexcel" && got[0].ID != "microsoft-excel" {
		t.Fatalf("best match %#v", got[0])
	}
	if got[0].ID == "microsoftexcelreset" || got[0].ID == "com.github.autopkg.download.MSExcel2016" {
		t.Fatalf("best match should be current Excel, got %#v", got[0])
	}
}
