package check

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"punnet/internal/fetch"
	"punnet/internal/recipe"
)

func testdata(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "check", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func serve(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(body)
	}))
}

func TestJSONChrome(t *testing.T) {
	srv := serve(t, testdata(t, "chrome.json"))
	defer srv.Close()
	r := &recipe.Recipe{
		ID: "google-chrome",
		Check: recipe.Check{
			Kind:    "json",
			URL:     srv.URL,
			Version: "releases.0.version",
		},
		Download: recipe.Download{URL: "https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg"},
	}
	r.Check.Published = "releases.0.serving.startTime"
	res, err := Run(fetch.New(), r)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "159.0.8154.113" {
		t.Fatalf("version %q", res.Version)
	}
	if res.PublishedAt.UTC().Format("2006-01-02T15:04:05Z") != "2026-12-21T18:42:16Z" {
		t.Fatalf("published %s", res.PublishedAt)
	}
}

func TestJSONClaude(t *testing.T) {
	srv := serve(t, testdata(t, "claude.json"))
	defer srv.Close()
	r := &recipe.Recipe{
		ID: "claude",
		Check: recipe.Check{
			Kind:     "json",
			URL:      srv.URL,
			Version:  "currentRelease",
			Download: "releases.0.updateTo.url",
		},
	}
	res, err := Run(fetch.New(), r)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "20.3155.1" {
		t.Fatalf("version %q", res.Version)
	}
	if res.URL == "" {
		t.Fatal("missing download url")
	}
}

func TestXMLCompanyPortal(t *testing.T) {
	srv := serve(t, testdata(t, "company-portal.xml"))
	defer srv.Close()
	r := &recipe.Recipe{
		ID: "microsoft-company-portal",
		Check: recipe.Check{
			Kind:         "xml",
			URL:          srv.URL,
			VersionKey:   "Payload",
			VersionRegex: `CompanyPortal_([0-9]+(?:\.[0-9]+)+)-`,
			DownloadKey:  "Location",
		},
		Download: recipe.Download{
			Rewrite: []recipe.Rewrite{{From: "-Upgrade", To: "-Installer"}},
		},
	}
	res, err := Run(fetch.New(), r)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "5.2611.30" {
		t.Fatalf("version %q", res.Version)
	}
	if res.URL != "https://res.public.onecdn.static.microsoft/mro1cdnstorage/C1297A47-86C4-4C1F-97FA-950631F94777/MacAutoupdate/CompanyPortal_5.2611.30-Installer.pkg" {
		t.Fatalf("url %q", res.URL)
	}
}

func TestSparkle(t *testing.T) {
	srv := serve(t, testdata(t, "sparkle.xml"))
	defer srv.Close()
	r := &recipe.Recipe{
		ID: "demo",
		Check: recipe.Check{
			Kind: "sparkle",
			URL:  srv.URL,
		},
	}
	res, err := Run(fetch.New(), r)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "2.4.1" {
		t.Fatalf("version %q", res.Version)
	}
	if res.URL != "https://example.com/App-2.4.1.dmg" {
		t.Fatalf("url %q", res.URL)
	}
	if res.PublishedAt.UTC().Format(time.RFC3339) != "2024-10-09T14:00:00Z" {
		t.Fatalf("published %s", res.PublishedAt)
	}
}

func TestGitHubReleases(t *testing.T) {
	body := testdata(t, "github-releases.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/northpolesec/santa/releases" {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	defer srv.Close()
	client := fetch.New()
	client.GitHubAPI = srv.URL
	r := &recipe.Recipe{
		ID: "santa",
		Check: recipe.Check{
			Kind:  "github-releases",
			Repo:  "northpolesec/santa",
			Asset: `^santa-[0-9.]+\.dmg$`,
		},
	}
	res, err := Run(client, r)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "2026.11" {
		t.Fatalf("version %q", res.Version)
	}
	if res.URL != "https://example.com/santa-2026.11.dmg" {
		t.Fatalf("url %q", res.URL)
	}
	if res.PublishedAt.UTC().Format(time.RFC3339) != "2026-11-20T12:00:00Z" {
		t.Fatalf("published %s", res.PublishedAt)
	}
}

func TestTrackMajorSelectsGitHubRelease(t *testing.T) {
	body := []byte(`[
  {"tag_name":"2027.1","name":"2027.1","draft":false,"prerelease":false,"assets":[{"name":"santa-2027.1.dmg","browser_download_url":"https://example.com/santa-2027.1.dmg"}]},
  {"tag_name":"2026.11","name":"2026.11","draft":false,"prerelease":false,"assets":[{"name":"santa-2026.11.dmg","browser_download_url":"https://example.com/santa-2026.11.dmg"}]}
]`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(body)
	}))
	defer srv.Close()
	client := fetch.New()
	client.GitHubAPI = srv.URL
	r := &recipe.Recipe{
		ID: "santa",
		Check: recipe.Check{
			Kind:  "github-releases",
			Repo:  "northpolesec/santa",
			Asset: `^santa-[0-9.]+\.dmg$`,
		},
		Track: recipe.Track{Within: "major", Line: "2026"},
	}
	res, err := RunAt(client, r, "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Held || res.Version != "2026.11" || res.UpstreamVersion != "2027.1" {
		t.Fatalf("got %#v", res)
	}
	if res.URL != "https://example.com/santa-2026.11.dmg" {
		t.Fatalf("url %q", res.URL)
	}
}

func TestTrackMajorHoldsLatestOnlyFeed(t *testing.T) {
	srv := serve(t, []byte(`{"currentRelease":"2.0.0"}`))
	defer srv.Close()
	r := &recipe.Recipe{
		ID: "demo",
		Check: recipe.Check{
			Kind:    "json",
			URL:     srv.URL,
			Version: "currentRelease",
		},
		Download: recipe.Download{URL: "https://example.com/latest.dmg"},
		Track:    recipe.Track{Within: "major", Line: "1"},
	}
	res, err := RunAt(fetch.New(), r, "1.4.0")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Held || res.Version != "" || res.UpstreamVersion != "2.0.0" {
		t.Fatalf("got %#v", res)
	}
}

func TestHTTPRedirectVersion(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/App-3.2.1.dmg", http.StatusFound)
	})
	mux.HandleFunc("/App-3.2.1.dmg", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("dmg"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	r := &recipe.Recipe{
		ID: "demo",
		Check: recipe.Check{
			Kind:         "http",
			URL:          srv.URL + "/latest",
			VersionRegex: `App-([0-9.]+)\.dmg`,
		},
	}
	res, err := Run(fetch.New(), r)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "3.2.1" {
		t.Fatalf("version %q", res.Version)
	}
}

func TestHTTPBodyVersion(t *testing.T) {
	srv := serve(t, []byte("<html>Latest version 4.8.1</html>"))
	defer srv.Close()
	r := &recipe.Recipe{
		ID: "demo",
		Check: recipe.Check{
			Kind:         "http",
			URL:          srv.URL,
			VersionRegex: `version ([0-9.]+)`,
		},
	}
	res, err := Run(fetch.New(), r)
	if err != nil {
		t.Fatal(err)
	}
	if res.Version != "4.8.1" {
		t.Fatalf("version %q", res.Version)
	}
}
