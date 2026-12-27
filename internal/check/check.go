package check

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"punnet/internal/fetch"
	"punnet/internal/recipe"
)

// Result is the current upstream version and download URL.
type Result struct {
	Version string
	URL     string
}

type githubRelease struct {
	TagName    string        `json:"tag_name"`
	Name       string        `json:"name"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	Assets     []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Run executes the recipe check.
func Run(client *fetch.Client, r *recipe.Recipe) (Result, error) {
	if r.Check.Kind == "" {
		return Result{}, fmt.Errorf("%s: no check configured", r.ID)
	}
	var (
		res Result
		err error
	)
	switch r.Check.Kind {
	case "github-releases":
		res, err = checkGitHub(client, r)
	case "sparkle":
		res, err = checkSparkle(client, r)
	case "xml":
		res, err = checkXML(client, r)
	case "json":
		res, err = checkJSON(client, r)
	case "http":
		res, err = checkHTTP(client, r)
	default:
		return Result{}, fmt.Errorf("%s: unknown check kind %q", r.ID, r.Check.Kind)
	}
	if err != nil {
		return Result{}, err
	}
	res.URL = r.ResolveDownload(res.Version, res.URL)
	if res.Version == "" {
		return Result{}, fmt.Errorf("%s: check returned an empty version", r.ID)
	}
	return res, nil
}

func checkGitHub(client *fetch.Client, r *recipe.Recipe) (Result, error) {
	repo := r.Check.Repo
	if repo == "" {
		return Result{}, fmt.Errorf("github-releases needs repo")
	}
	api := client.GitHubAPI
	if api == "" {
		api = "https://api.github.com"
	}
	endpoint := api + "/repos/" + repo + "/releases?per_page=20"
	body, _, err := client.Get(endpoint)
	if err != nil {
		return Result{}, err
	}
	var releases []githubRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return Result{}, err
	}
	var assetRe *regexp.Regexp
	if r.Check.Asset != "" {
		assetRe, err = regexp.Compile(r.Check.Asset)
		if err != nil {
			return Result{}, err
		}
	}
	for _, rel := range releases {
		if rel.Draft {
			continue
		}
		if rel.Prerelease && !r.Check.IncludePrerelease {
			continue
		}
		version := strings.TrimPrefix(rel.TagName, "v")
		if r.Check.VersionRegex != "" {
			version, err = applyRegex(rel.TagName+" "+rel.Name, r.Check.VersionRegex, "github version")
			if err != nil {
				continue
			}
		}
		download := ""
		if assetRe != nil {
			for _, a := range rel.Assets {
				if assetRe.MatchString(a.Name) {
					download = a.BrowserDownloadURL
					break
				}
			}
			if download == "" {
				continue
			}
		} else if len(rel.Assets) > 0 {
			download = rel.Assets[0].BrowserDownloadURL
		}
		return Result{Version: version, URL: download}, nil
	}
	return Result{}, fmt.Errorf("no matching GitHub release for %s", repo)
}

func checkSparkle(client *fetch.Client, r *recipe.Recipe) (Result, error) {
	if r.Check.URL == "" {
		return Result{}, fmt.Errorf("sparkle needs url")
	}
	body, _, err := client.Get(r.Check.URL)
	if err != nil {
		return Result{}, err
	}
	res, err := parseSparkle(body)
	if err != nil {
		return Result{}, err
	}
	if r.Check.VersionRegex != "" {
		res.Version, err = applyRegex(res.Version, r.Check.VersionRegex, "sparkle version")
		if err != nil {
			return Result{}, err
		}
	}
	return res, nil
}

func checkJSON(client *fetch.Client, r *recipe.Recipe) (Result, error) {
	if r.Check.URL == "" {
		return Result{}, fmt.Errorf("json check needs url")
	}
	if r.Check.Version == "" {
		return Result{}, fmt.Errorf("json check needs version path")
	}
	body, _, err := client.Get(r.Check.URL)
	if err != nil {
		return Result{}, err
	}
	version, err := lookupJSON(body, r.Check.Version)
	if err != nil {
		return Result{}, err
	}
	if r.Check.VersionRegex != "" {
		version, err = applyRegex(version, r.Check.VersionRegex, "json version")
		if err != nil {
			return Result{}, err
		}
	}
	download := ""
	if r.Check.Download != "" {
		download, err = lookupJSON(body, r.Check.Download)
		if err != nil {
			return Result{}, err
		}
	}
	return Result{Version: version, URL: download}, nil
}

func checkXML(client *fetch.Client, r *recipe.Recipe) (Result, error) {
	if r.Check.URL == "" {
		return Result{}, fmt.Errorf("xml check needs url")
	}
	body, _, err := client.Get(r.Check.URL)
	if err != nil {
		return Result{}, err
	}
	dict, err := plistDict(body)
	if err != nil {
		return Result{}, fmt.Errorf("xml plist: %w", err)
	}
	versionKey := r.Check.VersionKey
	if versionKey == "" {
		versionKey = r.Check.Version
	}
	if versionKey == "" {
		return Result{}, fmt.Errorf("xml check needs version_key")
	}
	versionVal, ok := dict[versionKey]
	if !ok {
		return Result{}, fmt.Errorf("xml key %q not found", versionKey)
	}
	version := versionVal.Text
	if r.Check.VersionRegex != "" {
		version, err = applyRegex(version, r.Check.VersionRegex, "xml version")
		if err != nil {
			return Result{}, err
		}
	}
	download := ""
	downloadKey := r.Check.DownloadKey
	if downloadKey == "" {
		downloadKey = r.Check.Download
	}
	if downloadKey != "" {
		downloadVal, ok := dict[downloadKey]
		if !ok {
			return Result{}, fmt.Errorf("xml key %q not found", downloadKey)
		}
		download = downloadVal.Text
		if r.Check.DownloadRegex != "" {
			download, err = applyRegex(download, r.Check.DownloadRegex, "xml download")
			if err != nil {
				return Result{}, err
			}
		}
	}
	return Result{Version: version, URL: download}, nil
}

func checkHTTP(client *fetch.Client, r *recipe.Recipe) (Result, error) {
	u := r.Check.URL
	if u == "" {
		u = r.Download.URL
	}
	if u == "" {
		return Result{}, fmt.Errorf("http check needs url")
	}
	header, final, err := client.Head(u)
	if err != nil {
		_, getHeader, getFinal, getErr := client.GetFinal(u)
		if getErr != nil {
			return Result{}, err
		}
		header = getHeader
		final = getFinal
	}
	candidates := []string{final, u}
	if cd := header.Get("Content-Disposition"); cd != "" {
		candidates = append(candidates, cd)
	}
	if loc := header.Get("Location"); loc != "" {
		candidates = append(candidates, loc)
	}
	pattern := r.Check.VersionRegex
	if pattern == "" {
		pattern = r.Check.Version
	}
	if pattern == "" {
		return Result{}, fmt.Errorf("http check needs version_regex")
	}
	var version string
	for _, c := range candidates {
		v, err := applyRegex(c, pattern, "http version")
		if err == nil {
			version = v
			break
		}
	}
	if version == "" {
		decoded, _ := url.QueryUnescape(final)
		v, err := applyRegex(decoded, pattern, "http version")
		if err != nil {
			return Result{}, fmt.Errorf("http check found no version in %s", final)
		}
		version = v
	}
	return Result{Version: version, URL: final}, nil
}
