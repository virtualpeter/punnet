package check

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"punnet/internal/fetch"
	"punnet/internal/recipe"
	"punnet/internal/track"
)

// Result is the accepted version and download URL after track policy.
type Result struct {
	Version         string
	URL             string
	UpstreamVersion string
	UpstreamURL     string
	Held            bool
	PublishedAt     time.Time
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	PublishedAt string        `json:"published_at"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Run executes the recipe check and follows the latest upstream version.
func Run(client *fetch.Client, r *recipe.Recipe) (Result, error) {
	return RunAt(client, r, "")
}

// RunAt executes the recipe check and applies track policy against current.
func RunAt(client *fetch.Client, r *recipe.Recipe, current string) (Result, error) {
	if r.Check.Kind == "" {
		return Result{}, fmt.Errorf("%s: no check configured", r.ID)
	}
	resolved := *r
	resolved.Check.URL = recipe.ResolveArch(r.Check.URL)
	resolved.Download.URL = recipe.ResolveArch(r.Download.URL)
	r = &resolved
	candidates, err := checkCandidates(client, r)
	if err != nil {
		return Result{}, err
	}
	if len(candidates) == 0 || candidates[0].Version == "" {
		return Result{}, fmt.Errorf("%s: check returned an empty version", r.ID)
	}
	for i := range candidates {
		candidates[i].URL = r.ResolveDownload(candidates[i].Version, candidates[i].URL)
	}
	latest := candidates[0]
	out := Result{
		Version:         latest.Version,
		URL:             latest.URL,
		UpstreamVersion: latest.Version,
		UpstreamURL:     latest.URL,
		PublishedAt:     latest.PublishedAt,
	}
	if !r.Track.Active() {
		return out, nil
	}
	line := track.Current(r, current)
	if line == "" || track.Same(latest.Version, line, r.Track.Within) {
		return out, nil
	}
	out.Held = true
	for _, cand := range candidates {
		if !track.Same(cand.Version, line, r.Track.Within) {
			continue
		}
		if cand.Version != latest.Version && !strings.Contains(cand.URL, cand.Version) {
			continue
		}
		out.Version = cand.Version
		out.URL = cand.URL
		out.PublishedAt = cand.PublishedAt
		return out, nil
	}
	out.Version = ""
	out.URL = ""
	return out, nil
}

func checkCandidates(client *fetch.Client, r *recipe.Recipe) ([]Result, error) {
	switch r.Check.Kind {
	case "github-releases":
		return listGitHub(client, r)
	case "sparkle":
		return listSparkle(client, r)
	case "xml":
		res, err := checkXML(client, r)
		if err != nil {
			return nil, err
		}
		return []Result{res}, nil
	case "json":
		return listJSON(client, r)
	case "http":
		res, err := checkHTTP(client, r)
		if err != nil {
			return nil, err
		}
		return []Result{res}, nil
	default:
		return nil, fmt.Errorf("%s: unknown check kind %q", r.ID, r.Check.Kind)
	}
}

func listGitHub(client *fetch.Client, r *recipe.Recipe) ([]Result, error) {
	repo := r.Check.Repo
	if repo == "" {
		return nil, fmt.Errorf("github-releases needs repo")
	}
	api := client.GitHubAPI
	if api == "" {
		api = "https://api.github.com"
	}
	perPage := "20"
	if r.Track.Active() {
		perPage = "100"
	}
	endpoint := api + "/repos/" + repo + "/releases?per_page=" + perPage
	body, _, err := client.Get(endpoint)
	if err != nil {
		return nil, err
	}
	var releases []githubRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return nil, err
	}
	var assetRe *regexp.Regexp
	if r.Check.Asset != "" {
		assetRe, err = regexp.Compile(r.Check.Asset)
		if err != nil {
			return nil, err
		}
	}
	var out []Result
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
		out = append(out, Result{Version: version, URL: download, PublishedAt: parsePublished(rel.PublishedAt)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no matching GitHub release for %s", repo)
	}
	return out, nil
}

// GitHubAssets lists asset names on the GitHub release for version.
// matched is the subset whose names match assetPattern when it is set.
func GitHubAssets(client *fetch.Client, repo, version, assetPattern string) (all, matched []string, err error) {
	if repo == "" {
		return nil, nil, fmt.Errorf("github-releases needs repo")
	}
	api := client.GitHubAPI
	if api == "" {
		api = "https://api.github.com"
	}
	endpoint := api + "/repos/" + repo + "/releases?per_page=20"
	body, _, err := client.Get(endpoint)
	if err != nil {
		return nil, nil, err
	}
	var releases []githubRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return nil, nil, err
	}
	want := strings.TrimPrefix(version, "v")
	var assetRe *regexp.Regexp
	if assetPattern != "" {
		assetRe, err = regexp.Compile(assetPattern)
		if err != nil {
			return nil, nil, err
		}
	}
	for _, rel := range releases {
		got := strings.TrimPrefix(rel.TagName, "v")
		if version != "" && got != want && rel.TagName != version {
			continue
		}
		for _, a := range rel.Assets {
			all = append(all, a.Name)
			if assetRe == nil || assetRe.MatchString(a.Name) {
				matched = append(matched, a.Name)
			}
		}
		return all, matched, nil
	}
	return nil, nil, fmt.Errorf("no GitHub release %s for %s", version, repo)
}

func listSparkle(client *fetch.Client, r *recipe.Recipe) ([]Result, error) {
	if r.Check.URL == "" {
		return nil, fmt.Errorf("sparkle needs url")
	}
	body, _, err := client.Get(r.Check.URL)
	if err != nil {
		return nil, err
	}
	items, err := parseSparkleItems(body)
	if err != nil {
		return nil, err
	}
	if r.Check.VersionRegex != "" {
		var filtered []Result
		for _, item := range items {
			version, err := applyRegex(item.Version, r.Check.VersionRegex, "sparkle version")
			if err != nil {
				continue
			}
			item.Version = version
			filtered = append(filtered, item)
		}
		items = filtered
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("sparkle appcast has no versioned items")
	}
	return items, nil
}

func listJSON(client *fetch.Client, r *recipe.Recipe) ([]Result, error) {
	if r.Check.URL == "" {
		return nil, fmt.Errorf("json check needs url")
	}
	if r.Check.Version == "" {
		return nil, fmt.Errorf("json check needs version path")
	}
	body, _, err := client.Get(r.Check.URL)
	if err != nil {
		return nil, err
	}
	latest, err := jsonResult(body, r, r.Check.Version, r.Check.Download, r.Check.Published)
	if err != nil {
		return nil, err
	}
	out := []Result{latest}
	if !r.Track.Active() {
		return out, nil
	}
	for _, cand := range scanJSONArray(body, r) {
		if cand.Version == latest.Version {
			continue
		}
		out = append(out, cand)
	}
	return out, nil
}

func jsonResult(body []byte, r *recipe.Recipe, versionPath, downloadPath, publishedPath string) (Result, error) {
	version, err := lookupJSON(body, versionPath)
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
	if downloadPath != "" {
		download, err = lookupJSON(body, downloadPath)
		if err != nil {
			return Result{}, err
		}
	}
	published := time.Time{}
	if publishedPath != "" {
		if raw, err := lookupJSON(body, publishedPath); err == nil {
			published = parsePublished(raw)
		}
	}
	return Result{Version: version, URL: download, PublishedAt: published}, nil
}

func scanJSONArray(body []byte, r *recipe.Recipe) []Result {
	prefix, _, suffix, ok := splitIndexedPath(r.Check.Version)
	if !ok {
		return nil
	}
	downloadPrefix, _, downloadSuffix, downloadIndexed := splitIndexedPath(r.Check.Download)
	publishedPrefix, _, publishedSuffix, publishedIndexed := splitIndexedPath(r.Check.Published)
	var out []Result
	for i := 0; i < 100; i++ {
		versionPath := joinIndexedPath(prefix, i, suffix)
		downloadPath := ""
		if downloadIndexed && downloadPrefix == prefix {
			downloadPath = joinIndexedPath(downloadPrefix, i, downloadSuffix)
		}
		publishedPath := r.Check.Published
		if publishedIndexed && publishedPrefix == prefix {
			publishedPath = joinIndexedPath(publishedPrefix, i, publishedSuffix)
		}
		cand, err := jsonResult(body, r, versionPath, downloadPath, publishedPath)
		if err != nil {
			break
		}
		if cand.Version == "" {
			break
		}
		out = append(out, cand)
	}
	return out
}

func splitIndexedPath(path string) (prefix string, index int, suffix string, ok bool) {
	if path == "" {
		return "", 0, "", false
	}
	parts := strings.Split(path, ".")
	for i, part := range parts {
		if part == "0" {
			prefix = strings.Join(parts[:i], ".")
			suffix = strings.Join(parts[i+1:], ".")
			return prefix, 0, suffix, true
		}
	}
	return "", 0, "", false
}

func joinIndexedPath(prefix string, index int, suffix string) string {
	idx := strconv.Itoa(index)
	switch {
	case prefix == "" && suffix == "":
		return idx
	case prefix == "":
		return idx + "." + suffix
	case suffix == "":
		return prefix + "." + idx
	default:
		return prefix + "." + idx + "." + suffix
	}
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
	published := time.Time{}
	if r.Check.Published != "" {
		if publishedVal, ok := dict[r.Check.Published]; ok {
			published = parsePublished(publishedVal.Text)
		}
	}
	return Result{Version: version, URL: download, PublishedAt: published}, nil
}

func parsePublished(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		time.RFC1123Z,
		time.RFC1123,
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 MST",
		"2006-01-02 15:04:05 -0700",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if ts, err := time.Parse(layout, raw); err == nil {
			return ts.UTC()
		}
	}
	return time.Time{}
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
		if v, err := applyRegex(decoded, pattern, "http version"); err == nil {
			version = v
		}
	}
	if version == "" {
		if body, _, err := client.Get(u); err == nil {
			if v, err := applyRegex(string(body), pattern, "http version"); err == nil {
				version = v
			}
		}
	}
	if version == "" {
		return Result{}, fmt.Errorf("http check found no version in %s", final)
	}
	return Result{Version: version, URL: final}, nil
}
