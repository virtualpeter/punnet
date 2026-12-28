package drift

import (
	"testing"

	"punnet/internal/hints"
	"punnet/internal/recipe"
	"punnet/internal/state"
)

func TestHomebrewURLDrift(t *testing.T) {
	r := &recipe.Recipe{
		ID: "google-chrome",
		Download: recipe.Download{
			URL: "https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg",
		},
		Hints: map[string]string{"homebrew": "google-chrome"},
	}
	idx := &hints.Index{
		Source: hints.SourceHomebrew,
		Items: map[string]hints.Item{
			"google-chrome": {
				ID:      "google-chrome",
				URL:     "https://example.com/chrome-moved.dmg",
				Version: "160.0.0.0",
			},
		},
	}
	findings := Compare(r, map[string]*hints.Index{hints.SourceHomebrew: idx}, state.Record{Version: "159.0.8154.113"})
	if len(findings) < 2 {
		t.Fatalf("expected url and version drift, got %#v", findings)
	}
}

func TestMatchLibraryAppWithoutStoredHint(t *testing.T) {
	r := &recipe.Recipe{
		ID:     "santa",
		Name:   "Santa",
		TeamID: "ZMCG7MLDV9",
		Check:  recipe.Check{Kind: "github-releases", Repo: "northpolesec/santa"},
	}
	idx := &hints.Index{
		Source: hints.SourceInstallomator,
		Items: map[string]hints.Item{
			"santa": {
				ID:     "santa",
				Name:   "Santa",
				TeamID: "EQHXZ8M8AV",
				Repo:   "northpolesec/santa",
			},
		},
	}
	findings := Compare(r, map[string]*hints.Index{hints.SourceInstallomator: idx}, state.Record{})
	if len(findings) != 1 || findings[0].Field != "team_id" {
		t.Fatalf("expected team drift without stored hint, got %#v", findings)
	}
}

func TestInstallomatorTeamDrift(t *testing.T) {
	r := &recipe.Recipe{
		ID:     "santa",
		TeamID: "ZMCG7MLDV9",
		Check:  recipe.Check{Kind: "github-releases", Repo: "northpolesec/santa"},
		Hints:  map[string]string{"installomator": "santa"},
	}
	idx := &hints.Index{
		Source: hints.SourceInstallomator,
		Items: map[string]hints.Item{
			"santa": {
				ID:     "santa",
				TeamID: "EQHXZ8M8AV",
				Repo:   "northpolesec/santa",
			},
		},
	}
	findings := Compare(r, map[string]*hints.Index{hints.SourceInstallomator: idx}, state.Record{})
	if len(findings) != 1 || findings[0].Field != "team_id" {
		t.Fatalf("expected team drift, got %#v", findings)
	}
}
