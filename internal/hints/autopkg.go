package hints

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"punnet/internal/fetch"
	"punnet/internal/plist"
)

const DefaultAutoPkgURL = "https://github.com/autopkg/recipes/archive/refs/heads/master.tar.gz"

// ImportAutoPkg reads download recipes from a tarball URL, tarball file, or directory.
func ImportAutoPkg(client *fetch.Client, from string) (*Index, error) {
	if from == "" {
		from = envOr("PUNNET_AUTOPKG_URL", DefaultAutoPkgURL)
	}
	idx := &Index{
		Source:    SourceAutoPkg,
		FetchedAt: time.Now().UTC(),
		Items:     map[string]Item{},
	}
	var yamlSkipped int
	err := walkSource(client, from, func(name string, body []byte) error {
		base := filepath.Base(name)
		if strings.HasSuffix(base, ".download.recipe.yaml") || strings.HasSuffix(base, ".download.recipe.yml") {
			yamlSkipped++
			return nil
		}
		if !strings.HasSuffix(base, ".download.recipe") {
			return nil
		}
		item, err := ParseAutoPkgRecipe(body)
		if err != nil {
			return nil
		}
		if item.ID == "" {
			return nil
		}
		idx.Items[item.ID] = item
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(idx.Items) == 0 {
		return nil, fmt.Errorf("autopkg: no download recipes found in %s", from)
	}
	if yamlSkipped > 0 {
		// YAML recipes are recorded as a catalog note on a synthetic item only if needed.
		_ = yamlSkipped
	}
	return idx, nil
}

// ParseAutoPkgRecipe extracts download hints from an XML plist recipe.
func ParseAutoPkgRecipe(body []byte) (Item, error) {
	root, err := plist.Parse(body)
	if err != nil {
		return Item{}, err
	}
	if root.Kind != "dict" {
		return Item{}, fmt.Errorf("autopkg recipe root is %s", root.Kind)
	}
	id := root.String("Identifier")
	item := Item{
		Source: SourceAutoPkg,
		ID:     id,
		Name:   root.String("Identifier"),
	}
	if input, ok := root.Dict["Input"]; ok && input.Kind == "dict" {
		if name := input.String("NAME"); name != "" {
			item.Name = name
		}
		if u := firstNonEmpty(input.String("DOWNLOAD_URL"), input.String("DOWNLOADURL"), input.String("url")); u != "" {
			item.URL = u
		}
		if repo := input.String("GITHUB_REPO"); repo != "" {
			item.Repo = repo
			item.CheckKind = "github-releases"
		}
		if feed := firstNonEmpty(input.String("APPCAST_URL"), input.String("SPARKLE_FEED_URL")); feed != "" {
			item.CheckURL = feed
			item.CheckKind = "sparkle"
		}
	}
	if proc, ok := root.Dict["Process"]; ok && proc.Kind == "array" {
		for _, step := range proc.Array {
			if step.Kind != "dict" {
				continue
			}
			processor := step.String("Processor")
			args := step.Dict["Arguments"]
			switch processor {
			case "URLDownloader":
				if u := args.String("url"); u != "" && !strings.Contains(u, "%") {
					item.URL = u
				} else if item.URL == "" {
					item.URL = u
					if strings.Contains(u, "%") {
						item.Computed = true
					}
				}
			case "GitHubReleasesInfoProvider":
				item.CheckKind = "github-releases"
				if repo := args.String("github_repo"); repo != "" {
					item.Repo = repo
				}
			case "SparkleUpdateInfoProvider":
				item.CheckKind = "sparkle"
				if feed := args.String("appcast_url"); feed != "" && !strings.Contains(feed, "%") {
					item.CheckURL = feed
				}
			}
		}
	}
	if item.Name == "" {
		item.Name = id
	}
	return item, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
