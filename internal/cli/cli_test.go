package cli

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"punnet/internal/history"
	"punnet/internal/recipe"
)

func TestMain(m *testing.M) {
	_ = os.Setenv("PUNNET_MANAGED_PLIST", filepath.Join(os.TempDir(), "punnet-cli-no-managed.plist"))
	os.Exit(m.Run())
}

func TestCheckWanted(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	product := filepath.Join(lib, "demo")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"currentRelease":"1.2.3"}`))
	}))
	defer srv.Close()
	recipeJSON := `{
  "id": "demo",
  "name": "Demo",
  "check": {
    "kind": "json",
    "url": "` + srv.URL + `",
    "version": "currentRelease"
  }
}`
	if err := os.WriteFile(filepath.Join(product, "recipe.json"), []byte(recipeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)
	out := capture(t, func() {
		if err := Run([]string{"check"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "1.2.3") || !strings.Contains(out, "new") {
		t.Fatalf("check output:\n%s", out)
	}
	wanted := capture(t, func() {
		if err := Run([]string{"wanted"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(wanted, "1.2.3") {
		t.Fatalf("wanted output:\n%s", wanted)
	}
	status := capture(t, func() {
		if err := Run([]string{"status"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(status, "demo") || !strings.Contains(status, "1.2.3") {
		t.Fatalf("status output:\n%s", status)
	}
}

func TestBuildWithFakeCrate(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	product := filepath.Join(lib, "demo")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"currentRelease":"1.2.3","url":"https://example.com/Demo.zip"}`))
	}))
	defer srv.Close()
	recipeJSON := `{
  "id": "demo",
  "name": "Demo",
  "bundle_id": "com.example.demo",
  "check": {
    "kind": "json",
    "url": "` + srv.URL + `",
    "version": "currentRelease",
    "download": "url"
  },
  "download": {
    "rewrite": [{ "from": ".zip", "to": ".pkg" }]
  }
}`
	if err := os.WriteFile(filepath.Join(product, "recipe.json"), []byte(recipeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(product, "crate.json"), []byte(`{"com.example.demo":{"app":"{url}"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	crate := filepath.Join(t.TempDir(), "crate")
	script := `#!/bin/sh
out=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
printf 'pkg' > "$out"
`
	if err := os.WriteFile(crate, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)
	t.Setenv("CRATE", crate)
	out := capture(t, func() {
		if err := Run([]string{"build", "--id", "demo"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "built") || !strings.Contains(out, "com.example.demo-1.2.3.pkg") {
		t.Fatalf("build output:\n%s", out)
	}
	skip := capture(t, func() {
		if err := Run([]string{"build", "--id", "demo"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(skip, "skipped") {
		t.Fatalf("expected skip on second build:\n%s", skip)
	}
	force := capture(t, func() {
		if err := Run([]string{"build", "--id", "demo", "--force"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(force, "built") {
		t.Fatalf("expected force rebuild:\n%s", force)
	}
	if _, err := os.Stat(filepath.Join(home, "pkgs", "com.example.demo-1.2.3.json")); err != nil {
		t.Fatalf("missing sidecar: %v", err)
	}
	hist, err := history.Load(home, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(hist.Versions) == 0 {
		t.Fatal("missing history")
	}
}

func TestHistoryKeepsFirstSeenAndPublished(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	product := filepath.Join(lib, "santa")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte(`[
  {"tag_name":"2026.11","name":"2026.11","draft":false,"prerelease":false,"published_at":"2026-11-20T12:00:00Z","assets":[{"name":"santa-2026.11.dmg","browser_download_url":"https://example.com/santa-2026.11.dmg"}]}
]`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(body)
	}))
	defer srv.Close()
	recipeJSON := `{
  "id": "santa",
  "name": "Santa",
  "check": {
    "kind": "github-releases",
    "repo": "northpolesec/santa",
    "asset": "^santa-[0-9.]+\\.dmg$"
  }
}`
	if err := os.WriteFile(filepath.Join(product, "recipe.json"), []byte(recipeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)
	t.Setenv("PUNNET_GITHUB_API", srv.URL)
	if err := Run([]string{"check", "--id", "santa"}, "test"); err != nil {
		t.Fatal(err)
	}
	first, err := history.Load(home, "santa")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Versions) != 1 || first.Versions[0].FirstSeenAt.IsZero() {
		t.Fatalf("first history %#v", first.Versions)
	}
	if err := Run([]string{"check", "--id", "santa"}, "test"); err != nil {
		t.Fatal(err)
	}
	histOut := capture(t, func() {
		if err := Run([]string{"history", "santa"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(histOut, "2026.11") || !strings.Contains(histOut, "2026-11-20T12:00:00Z") {
		t.Fatalf("history output:\n%s", histOut)
	}
	second, err := history.Load(home, "santa")
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Versions) != 1 || second.Versions[0].Version != "2026.11" {
		t.Fatalf("duplicate version rows: %#v", second.Versions)
	}
	if !second.Versions[0].FirstSeenAt.Equal(first.Versions[0].FirstSeenAt) {
		t.Fatalf("first_seen changed: %s vs %s", first.Versions[0].FirstSeenAt, second.Versions[0].FirstSeenAt)
	}
}

func TestPruneKeepsHistoryAfterCleanup(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	product := filepath.Join(lib, "demo")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	recipeJSON := `{
  "id": "demo",
  "name": "Demo",
  "retain": 1,
  "check": {
    "kind": "json",
    "url": "https://example.com/version.json",
    "version": "currentRelease"
  }
}`
	if err := os.WriteFile(filepath.Join(product, "recipe.json"), []byte(recipeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(product, "crate.json"), []byte(`{"com.example.demo":{"app":"{url}"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(home, "pkgs")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"1.0.0", "1.1.0"} {
		pkg := filepath.Join(pkgDir, "demo-"+version+".pkg")
		if err := os.WriteFile(pkg, []byte(version), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)
	if err := Run([]string{"inspect", "--id", "demo"}, "test"); err != nil {
		t.Fatal(err)
	}
	out := capture(t, func() {
		if err := Run([]string{"prune", "--id", "demo"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "demo") {
		t.Fatalf("prune output:\n%s", out)
	}
	left, err := filepath.Glob(filepath.Join(pkgDir, "demo-*.pkg"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 {
		t.Fatalf("kept %v", left)
	}
	histOut := capture(t, func() {
		if err := Run([]string{"history", "demo"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(histOut, "1.0.0") || !strings.Contains(histOut, "1.1.0") {
		t.Fatalf("history lost pruned version:\n%s", histOut)
	}
}

func TestSetRetain(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)
	if err := Run([]string{
		"add", "demo",
		"--name", "Demo",
		"--check", "github-releases",
		"--repo", "example/demo",
		"--asset", `\.dmg$`,
	}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"set", "demo", "--retain", "2"}, "test"); err != nil {
		t.Fatal(err)
	}
	r, err := recipe.Load(filepath.Join(lib, "demo", "recipe.json"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Retain != 2 {
		t.Fatalf("retain %d", r.Retain)
	}
}

func TestTrackMajorHoldsAndAdopts(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	product := filepath.Join(lib, "demo")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	version := "1.4.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"currentRelease":"%s"}`, version)
	}))
	defer srv.Close()
	recipeJSON := `{
  "id": "demo",
  "name": "Demo",
  "check": {
    "kind": "json",
    "url": "` + srv.URL + `",
    "version": "currentRelease"
  },
  "download": {
    "url": "https://example.com/demo-{version}.dmg"
  },
  "track": {
    "within": "major"
  }
}`
	if err := os.WriteFile(filepath.Join(product, "recipe.json"), []byte(recipeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)
	if err := Run([]string{"check", "--id", "demo"}, "test"); err != nil {
		t.Fatal(err)
	}
	version = "2.0.0"
	held := capture(t, func() {
		if err := Run([]string{"check", "--id", "demo"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(held, "held") || !strings.Contains(held, "1.4.0") {
		t.Fatalf("held check output:\n%s", held)
	}
	status := capture(t, func() {
		if err := Run([]string{"status"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(status, "held") {
		t.Fatalf("status output:\n%s", status)
	}
	if err := Run([]string{"set", "demo", "--adopt"}, "test"); err != nil {
		t.Fatal(err)
	}
	r, err := recipe.Load(filepath.Join(product, "recipe.json"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Track.Line != "2" {
		t.Fatalf("adopted line %q", r.Track.Line)
	}
	adopted := capture(t, func() {
		if err := Run([]string{"check", "--id", "demo"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(adopted, "2.0.0") || strings.Contains(adopted, "held") {
		t.Fatalf("adopted check output:\n%s", adopted)
	}
}

func TestTrackLinesBuildSeparately(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	product := filepath.Join(lib, "amazon-corretto")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/17":
			w.Write([]byte(`{"currentRelease":"17.0.13"}`))
		case "/21":
			w.Write([]byte(`{"currentRelease":"21.0.5"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	recipeJSON := `{
  "id": "amazon-corretto",
  "name": "Amazon Corretto",
  "bundle_id": "com.amazon.corretto.{line}",
  "check": {
    "kind": "json",
    "url": "` + srv.URL + `/{line}",
    "version": "currentRelease"
  },
  "download": {
    "url": "https://example.com/corretto-{line}-{version}.pkg"
  },
  "track": {
    "within": "major",
    "lines": ["17", "21"]
  }
}`
	if err := os.WriteFile(filepath.Join(product, "recipe.json"), []byte(recipeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(product, "crate.json"), []byte(`{"com.amazon.corretto.{line}":{"app":"{url}"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	crate := filepath.Join(t.TempDir(), "crate")
	script := `#!/bin/sh
out=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
printf 'pkg' > "$out"
`
	if err := os.WriteFile(crate, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)
	t.Setenv("CRATE", crate)
	checked := capture(t, func() {
		if err := Run([]string{"check", "--id", "amazon-corretto"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(checked, "amazon-corretto-17") || !strings.Contains(checked, "17.0.13") || !strings.Contains(checked, "21.0.5") {
		t.Fatalf("check output:\n%s", checked)
	}
	status := capture(t, func() {
		if err := Run([]string{"status"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(status, "amazon-corretto-17") || !strings.Contains(status, "amazon-corretto-21") {
		t.Fatalf("status output:\n%s", status)
	}
	built := capture(t, func() {
		if err := Run([]string{"build", "--id", "amazon-corretto"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(built, "com.amazon.corretto.17-17.0.13.pkg") || !strings.Contains(built, "com.amazon.corretto.21-21.0.5.pkg") {
		t.Fatalf("build output:\n%s", built)
	}
}

func TestSearchAndAddCorrettoFamily(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)
	if err := Run([]string{"import", "homebrew", "--from", filepath.Join("..", "..", "testdata", "homebrew", "cask.json")}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"import", "installomator", "--from", filepath.Join("..", "..", "testdata", "installomator")}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"import", "autopkg", "--from", filepath.Join("..", "..", "testdata", "autopkg")}, "test"); err != nil {
		t.Fatal(err)
	}
	out := capture(t, func() {
		if err := Run([]string{"search", "amazon", "corretto"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "amazon-corretto") || !strings.Contains(out, "17,21") || !strings.Contains(out, "punnet add amazon-corretto") {
		t.Fatalf("search output:\n%s", out)
	}
	if err := Run([]string{"add", "amazon-corretto", "--track-lines", "17,21"}, "test"); err != nil {
		t.Fatal(err)
	}
	r, err := recipe.Load(filepath.Join(lib, "amazon-corretto", "recipe.json"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Check.Kind != "http" || strings.Join(r.Track.Lines, ",") != "17,21" {
		t.Fatalf("recipe %#v", r)
	}
}

func TestAddHelpSucceeds(t *testing.T) {
	if err := Run([]string{"add", "--help"}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"set", "--help"}, "test"); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyLibraryMentionsManualAdd(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)
	out := capture(t, func() {
		if err := Run([]string{"status"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "punnet add") || !strings.Contains(out, "punnet search") {
		t.Fatalf("empty library output:\n%s", out)
	}
}

func TestAddAndSetProduct(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)

	if err := Run([]string{
		"add", "demo",
		"--name", "Demo",
		"--check", "github-releases",
		"--repo", "example/demo",
		"--asset", `\.dmg$`,
		"--bundle-id", "com.example.demo",
	}, "test"); err != nil {
		t.Fatal(err)
	}
	r, err := recipe.Load(filepath.Join(lib, "demo", "recipe.json"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Check.Repo != "example/demo" {
		t.Fatalf("recipe %#v", r)
	}
	crateJSON, err := os.ReadFile(filepath.Join(lib, "demo", "crate.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(crateJSON), `"{url}"`) {
		t.Fatalf("crate.json:\n%s", crateJSON)
	}

	if err := Run([]string{"set", "demo", "--app-name", "Demo.app"}, "test"); err != nil {
		t.Fatal(err)
	}
	crateJSON, err = os.ReadFile(filepath.Join(lib, "demo", "crate.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(crateJSON), "Demo.app") {
		t.Fatalf("crate.json after set:\n%s", crateJSON)
	}
	if err := Run([]string{"add", "demo", "--name", "Demo", "--check", "github-releases", "--repo", "example/demo"}, "test"); err == nil {
		t.Fatal("expected duplicate add to fail")
	}
}

func TestSearchAndAddFromHint(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)

	if err := Run([]string{"import", "homebrew", "--from", filepath.Join("..", "..", "testdata", "homebrew", "cask.json")}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"import", "installomator", "--from", filepath.Join("..", "..", "testdata", "installomator")}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"import", "autopkg", "--from", filepath.Join("..", "..", "testdata", "autopkg")}, "test"); err != nil {
		t.Fatal(err)
	}

	out := capture(t, func() {
		if err := Run([]string{"search", "santa"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "installomator:santa") || !strings.Contains(out, "homebrew:santa") {
		t.Fatalf("search output:\n%s", out)
	}
	if !strings.Contains(out, "punnet add --from-hint") {
		t.Fatalf("search missing add instruction:\n%s", out)
	}
	phrase := capture(t, func() {
		if err := Run([]string{"search", "standalone", "santa", "installer"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(phrase, "santa") {
		t.Fatalf("phrase search missed santa:\n%s", phrase)
	}

	if err := Run([]string{"add", "--from-hint", "installomator:santa"}, "test"); err != nil {
		t.Fatal(err)
	}
	r, err := recipe.Load(filepath.Join(lib, "santa", "recipe.json"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Check.Kind != "github-releases" || r.Check.Repo != "northpolesec/santa" {
		t.Fatalf("promoted recipe %#v", r)
	}

	missing := capture(t, func() {
		if err := Run([]string{"search", "no-such-product"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(missing, "Add it manually") {
		t.Fatalf("missing manual instructions:\n%s", missing)
	}
}

func TestImportCatalogShowHints(t *testing.T) {
	home := t.TempDir()
	lib := filepath.Join("..", "..", "library")
	t.Setenv("PUNNET_HOME", home)
	t.Setenv("PUNNET_LIBRARY", lib)

	if err := Run([]string{"import", "homebrew", "--from", filepath.Join("..", "..", "testdata", "homebrew", "cask.json")}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"import", "installomator", "--from", filepath.Join("..", "..", "testdata", "installomator")}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"import", "autopkg", "--from", filepath.Join("..", "..", "testdata", "autopkg")}, "test"); err != nil {
		t.Fatal(err)
	}

	out := capture(t, func() {
		if err := Run([]string{"show", "google-chrome"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "Google Chrome") {
		t.Fatalf("show missing chrome:\n%s", out)
	}
	searchOut := capture(t, func() {
		if err := Run([]string{"search", "chrome"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(searchOut, "googlechrome.dmg") {
		t.Fatalf("search missing chrome hint url:\n%s", searchOut)
	}

	hintOut := capture(t, func() {
		if err := Run([]string{"show", "microsoftcompanyportal"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(hintOut, "0409IMCP01.xml") {
		t.Fatalf("company portal hint missing MAU feed:\n%s", hintOut)
	}

	hintDrift := capture(t, func() {
		if err := Run([]string{"hints"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if strings.Contains(hintDrift, "hint index missing") {
		t.Fatalf("hints output:\n%s", hintDrift)
	}
}

func TestCLIOverridesHomeAndLibrary(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	otherHome := t.TempDir()
	otherLib := t.TempDir()
	product := filepath.Join(lib, "demo")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(product, "recipe.json"), []byte(`{"id":"demo","name":"Demo","check":{"kind":"json","url":"https://example.com","version":"v"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PUNNET_HOME", otherHome)
	t.Setenv("PUNNET_LIBRARY", otherLib)
	out := capture(t, func() {
		if err := Run([]string{"--library", lib, "--home", home, "status"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "demo") {
		t.Fatalf("status output:\n%s", out)
	}
}

func TestUserAddAndManagedLibrary(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	out := capture(t, func() {
		if err := Run([]string{"--library", lib, "--home", home, "user", "add", "admin", "--password", "secret"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "created admin admin") {
		t.Fatalf("user add output:\n%s", out)
	}

	plistPath := filepath.Join(t.TempDir(), "managed.plist")
	xml := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>products</key>
  <dict>
    <key>santa</key>
    <dict>
      <key>name</key>
      <string>Santa</string>
      <key>bundle_id</key>
      <string>com.northpolesec.santa</string>
      <key>check</key>
      <dict>
        <key>kind</key>
        <string>github-releases</string>
        <key>repo</key>
        <string>northpolesec/santa</string>
        <key>asset</key>
        <string>^santa-[0-9.]+\.dmg$</string>
      </dict>
      <key>crate</key>
      <dict>
        <key>com.northpolesec.santa</key>
        <dict>
          <key>app</key>
          <string>{url}</string>
        </dict>
      </dict>
    </dict>
  </dict>
</dict>
</plist>`
	if err := os.WriteFile(plistPath, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PUNNET_MANAGED_PLIST", plistPath)
	status := capture(t, func() {
		if err := Run([]string{"--library", lib, "--home", home, "status"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(status, "santa") {
		t.Fatalf("managed status:\n%s", status)
	}
	if err := Run([]string{"--library", lib, "--home", home, "add", "demo", "--name", "Demo", "--check", "json", "--url", "https://example.com", "--version-path", "v"}, "test"); err == nil {
		t.Fatal("expected managed library add to fail")
	}
}

func capture(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}
