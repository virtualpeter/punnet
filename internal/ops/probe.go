package ops

import (
	"fmt"
	"strings"
	"time"

	"punnet/internal/check"
	"punnet/internal/recipe"
)

// ProbeOpts is an unsaved recipe check.
type ProbeOpts struct {
	Step   string         `json:"step"`
	Recipe *recipe.Recipe `json:"recipe"`
}

// ProbeResult is a live check of unsaved recipe settings.
type ProbeResult struct {
	Step          string    `json:"step"`
	Version       string    `json:"version,omitempty"`
	URL           string    `json:"url,omitempty"`
	PublishedAt   time.Time `json:"published_at,omitempty"`
	Assets        []string  `json:"assets,omitempty"`
	MatchedAssets []string  `json:"matched_assets,omitempty"`
}

// Probe runs release detection or asset lookup without writing library state.
func (e *Engine) Probe(opts ProbeOpts) (*ProbeResult, error) {
	if opts.Recipe == nil {
		return nil, fmt.Errorf("recipe is required")
	}
	step := strings.TrimSpace(opts.Step)
	if step == "" {
		step = "release"
	}
	if step != "release" && step != "asset" {
		return nil, fmt.Errorf("step must be release or asset")
	}
	r := *opts.Recipe
	if r.ID == "" {
		r.ID = "probe"
	}
	if r.Name == "" {
		r.Name = r.ID
	}
	if err := ValidateCheck(&r); err != nil {
		return nil, err
	}
	run := r
	if step == "release" && run.Check.Kind == "github-releases" {
		run.Check.Asset = ""
	}
	res, err := check.Run(e.client(), &run)
	if err != nil {
		return nil, err
	}
	out := &ProbeResult{
		Step:        step,
		Version:     res.Version,
		PublishedAt: res.PublishedAt,
	}
	if step == "asset" {
		out.URL = r.ResolveDownload(res.Version, res.URL)
	} else {
		out.URL = res.URL
	}
	if r.Check.Kind == "github-releases" {
		all, matched, err := check.GitHubAssets(e.client(), r.Check.Repo, res.Version, r.Check.Asset)
		if err != nil {
			return nil, err
		}
		out.Assets = all
		out.MatchedAssets = matched
		if step == "asset" && r.Check.Asset != "" && len(matched) == 0 {
			return nil, fmt.Errorf("no GitHub asset matched %s", r.Check.Asset)
		}
	}
	if step == "asset" && out.URL == "" {
		return nil, fmt.Errorf("check did not resolve a download URL")
	}
	return out, nil
}
