package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
  "curation": "wanted",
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
	if !strings.Contains(out, "version=159.0.8154.113") {
		t.Fatalf("show missing chrome hint version:\n%s", out)
	}
	if !strings.Contains(out, "googlechrome.dmg") {
		t.Fatalf("show missing chrome hint url:\n%s", out)
	}

	hintOut := capture(t, func() {
		if err := Run([]string{"show", "microsoftcompanyportal"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(hintOut, "0409IMCP01.xml") {
		t.Fatalf("company portal hint missing MAU feed:\n%s", hintOut)
	}

	driftOut := capture(t, func() {
		if err := Run([]string{"hints"}, "test"); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(driftOut, "santa") || !strings.Contains(driftOut, "team_id") {
		t.Fatalf("expected santa team drift from stale Installomator hint:\n%s", driftOut)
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
