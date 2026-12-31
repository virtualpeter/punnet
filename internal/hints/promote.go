package hints

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	"punnet/internal/fetch"
	"punnet/internal/plist"
	"punnet/internal/recipe"
)

var githubRepo = regexp.MustCompile(`(?i)github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)`)

// Promotion is a library product inferred from one hint.
type Promotion struct {
	Recipe     *recipe.Recipe
	AppName    string
	Incomplete bool
	Reason     string
}

// Promote turns a community hint into a recipe. Homebrew is never used as
// the runtime version check.
func Promote(client *fetch.Client, item Item, id string) (Promotion, error) {
	if id == "" {
		id = LibraryID(item)
	}
	r := &recipe.Recipe{
		ID:       id,
		Name:     item.Name,
		TeamID:   item.TeamID,
		Homepage: item.Homepage,
	}
	if r.Name == "" {
		r.Name = item.ID
	}
	if promo, ok, err := promoteMAU(client, r, item); err != nil {
		return Promotion{}, err
	} else if ok {
		return promo, nil
	}
	if repo := firstRepo(item); repo != "" {
		r.Check = recipe.Check{Kind: "github-releases", Repo: repo}
		if asset := assetRegex(item.URL); asset != "" {
			r.Check.Asset = asset
		}
		return Promotion{Recipe: r}, nil
	}
	if item.CheckKind == "sparkle" && item.CheckURL != "" {
		r.Check = recipe.Check{Kind: "sparkle", URL: item.CheckURL}
		applyHintDownload(r, item)
		return Promotion{Recipe: r}, nil
	}
	if item.CheckKind == "github-releases" && item.Repo != "" {
		r.Check = recipe.Check{Kind: "github-releases", Repo: item.Repo}
		return Promotion{Recipe: r}, nil
	}
	if promo, ok := promoteNativeCheck(r, item); ok {
		return promo, nil
	}
	if promo, ok := promoteVendorHTTP(r, item); ok {
		return promo, nil
	}
	applyHintDownload(r, item)
	reason := "hint has no native version check"
	if item.Source == SourceHomebrew {
		reason = "Homebrew is a hint, not a version source"
	}
	if item.Computed && item.CheckURL != "" {
		reason = "hint points at a vendor feed that still needs a native check"
	}
	return Promotion{Recipe: r, Incomplete: true, Reason: reason}, nil
}

func applyHintDownload(r *recipe.Recipe, item Item) {
	if item.URL == "" {
		return
	}
	if !item.Computed || strings.Contains(item.URL, "{version}") {
		r.Download.URL = item.URL
	}
}

func promoteNativeCheck(r *recipe.Recipe, item Item) (Promotion, bool) {
	checkURL := item.CheckURL
	if checkURL == "" {
		return Promotion{}, false
	}
	kind := item.CheckKind
	if kind == "" || kind == "feed" {
		kind = classifyCheckURL(checkURL)
	}
	switch kind {
	case "sparkle":
		r.Check = recipe.Check{Kind: "sparkle", URL: checkURL}
		applyHintDownload(r, item)
		return Promotion{Recipe: r}, true
	case "xml":
		r.Check = recipe.Check{
			Kind:         "xml",
			URL:          checkURL,
			VersionKey:   item.VersionKey,
			VersionRegex: item.VersionRegex,
		}
		applyHintDownload(r, item)
		if r.Check.VersionKey == "" {
			return Promotion{Recipe: r, Incomplete: true, Reason: "hint points at a vendor feed that still needs a native check"}, true
		}
		return Promotion{Recipe: r}, true
	case "json":
		r.Check = recipe.Check{
			Kind:         "json",
			URL:          checkURL,
			Version:      item.VersionPath,
			VersionRegex: item.VersionRegex,
		}
		applyHintDownload(r, item)
		if r.Check.Version == "" {
			return Promotion{Recipe: r, Incomplete: true, Reason: "hint points at a vendor feed that still needs a native check"}, true
		}
		return Promotion{Recipe: r}, true
	case "http":
		r.Check = recipe.Check{
			Kind:         "http",
			URL:          checkURL,
			VersionRegex: item.VersionRegex,
		}
		applyHintDownload(r, item)
		if r.Check.VersionRegex == "" {
			return Promotion{Recipe: r, Incomplete: true, Reason: "hint points at a vendor feed that still needs a native check"}, true
		}
		return Promotion{Recipe: r}, true
	default:
		return Promotion{}, false
	}
}

func promoteMAU(client *fetch.Client, r *recipe.Recipe, item Item) (Promotion, bool, error) {
	feed := item.CheckURL
	if feed == "" && strings.Contains(item.URL, "MacAutoupdate") && strings.HasSuffix(item.URL, ".xml") {
		feed = item.URL
	}
	if feed == "" || !strings.Contains(feed, "MacAutoupdate") {
		return Promotion{}, false, nil
	}
	r.Check = recipe.Check{Kind: "xml", URL: feed}
	if client != nil {
		body, _, err := client.Get(feed)
		if err != nil {
			return Promotion{}, false, err
		}
		dict, err := mauDict(body)
		if err != nil {
			return Promotion{}, false, err
		}
		switch {
		case dict["FullUpdaterLocation"].Text != "":
			r.Check.DownloadKey = "FullUpdaterLocation"
			r.Check.VersionKey = "Update Version"
			if payload := dict["FullUpdaterLocation"].Text; payload != "" {
				if ver := versionFromName(payload); ver != "" {
					r.Check.VersionKey = "FullUpdaterLocation"
					r.Check.VersionRegex = `([0-9]+(?:\.[0-9]+)+)`
				}
			}
			r.Download.Rewrite = append(r.Download.Rewrite, recipe.Rewrite{From: "_Updater", To: "_Installer"})
		case dict["Payload"].Text != "":
			r.Check.VersionKey = "Payload"
			r.Check.VersionRegex = `([0-9]+(?:\.[0-9]+)+)`
			if dict["Location"].Text != "" {
				r.Check.DownloadKey = "Location"
			}
			r.Download.Rewrite = append(r.Download.Rewrite,
				recipe.Rewrite{From: "-Upgrade", To: "-Installer"},
				recipe.Rewrite{From: "_Updater", To: "_Installer"},
			)
		case dict["Location"].Text != "":
			r.Check.DownloadKey = "Location"
			r.Check.VersionKey = "Update Version"
		default:
			return Promotion{}, false, nil
		}
	} else {
		r.Check.VersionKey = "Update Version"
		r.Check.DownloadKey = "Location"
	}
	return Promotion{Recipe: r}, true, nil
}

func mauDict(data []byte) (map[string]plist.Value, error) {
	root, err := plist.Parse(data)
	if err != nil {
		return nil, err
	}
	switch root.Kind {
	case "dict":
		return root.Dict, nil
	case "array":
		if len(root.Array) == 0 || root.Array[0].Kind != "dict" {
			return nil, fmt.Errorf("mau xml has no dict")
		}
		return root.Array[0].Dict, nil
	default:
		return nil, fmt.Errorf("mau xml root is %s", root.Kind)
	}
}

func versionFromName(s string) string {
	re := regexp.MustCompile(`[0-9]+(?:\.[0-9]+)+`)
	return re.FindString(s)
}

// PromoteFamily turns a versioned product family into one multi-line recipe.
func PromoteFamily(item Item, members []Item, id string, lines []string) (Promotion, bool) {
	key := FamilyKey(item)
	if key == "" {
		return Promotion{}, false
	}
	familyLines := FamilyLines(members)
	if len(familyLines) < 2 && LineOf(item) == "" {
		return Promotion{}, false
	}
	if id == "" {
		id = key
	}
	if len(lines) == 0 {
		if line := LineOf(item); line != "" {
			lines = []string{line}
		} else {
			lines = familyLines
		}
	}
	url := familyDownloadURL(key, item, members)
	if url == "" {
		return Promotion{}, false
	}
	r := &recipe.Recipe{
		ID:       id,
		Name:     familyName(item),
		TeamID:   item.TeamID,
		Homepage: item.Homepage,
		Check: recipe.Check{
			Kind:         "http",
			URL:          url,
			VersionRegex: familyVersionRegex(key, url),
		},
		Download: recipe.Download{URL: url},
		Track: recipe.Track{
			Within: "major",
			Lines:  lines,
		},
	}
	if r.Name == "" {
		r.Name = item.Name
	}
	if r.Homepage == "" && key == "amazon-corretto" {
		r.Homepage = "https://corretto.aws/"
	}
	if key == "amazon-corretto" {
		r.BundleID = "com.amazon.corretto.{line}"
	}
	return Promotion{Recipe: r}, true
}

// TemplateFamilyURL replaces the hint line and CPU arch with recipe markers.
func TemplateFamilyURL(raw, line string) string {
	if raw == "" {
		return ""
	}
	out := raw
	out = strings.ReplaceAll(out, "${cpu_arch}", "{arch}")
	out = strings.ReplaceAll(out, "aarch64", "{arch}")
	out = strings.ReplaceAll(out, "x64", "{arch}")
	if line != "" {
		for _, old := range []string{"-" + line + "-", "-" + line + ".", "@" + line, "/" + line + "/"} {
			if strings.Contains(out, old) {
				out = strings.Replace(out, old, strings.Replace(old, line, "{line}", 1), 1)
				break
			}
		}
	}
	return out
}

func familyDownloadURL(key string, item Item, members []Item) string {
	if key == "amazon-corretto" {
		return "https://corretto.aws/downloads/latest/amazon-corretto-{line}-{arch}-macos-jdk.pkg"
	}
	url := TemplateFamilyURL(item.URL, LineOf(item))
	if url != "" {
		return url
	}
	for _, other := range members {
		if url = TemplateFamilyURL(other.URL, LineOf(other)); url != "" {
			return url
		}
	}
	return ""
}

func familyVersionRegex(key, url string) string {
	if key == "amazon-corretto" || strings.Contains(url, "corretto") {
		return `amazon-corretto-([0-9]+(?:\.[0-9]+)+)-`
	}
	return `([0-9]+(?:\.[0-9]+)+)`
}

func promoteVendorHTTP(r *recipe.Recipe, item Item) (Promotion, bool) {
	url := item.URL
	if url == "" {
		url = item.CheckURL
	}
	if url == "" || !strings.Contains(url, "corretto.aws/downloads/latest/") {
		return Promotion{}, false
	}
	line := LineOf(item)
	templated := TemplateFamilyURL(url, line)
	r.Check = recipe.Check{
		Kind:         "http",
		URL:          templated,
		VersionRegex: `amazon-corretto-([0-9]+(?:\.[0-9]+)+)-`,
	}
	r.Download.URL = templated
	if line != "" {
		r.Track = recipe.Track{Within: "major", Lines: []string{line}}
		if r.ID == "" || r.ID == LibraryID(item) {
			r.ID = "amazon-corretto"
		}
		r.Name = "Amazon Corretto"
		r.BundleID = "com.amazon.corretto.{line}"
		r.Homepage = "https://corretto.aws/"
	}
	return Promotion{Recipe: r}, true
}

// LibraryID makes a kebab-case product id from a hint.
func LibraryID(item Item) string {
	if key := ProductKey(item); key != "" {
		joined := strings.ToLower(item.Name + " " + item.ID)
		if strings.Contains(joined, "microsoft") || strings.Contains(joined, "msexcel") || strings.Contains(joined, "msword") {
			if !strings.HasPrefix(key, "microsoft-") {
				return "microsoft-" + key
			}
		}
		if item.Name != "" && item.Name != item.ID {
			return key
		}
	}
	s := item.ID
	if item.Source == SourceAutoPkg {
		if i := strings.LastIndex(s, "."); i >= 0 && i+1 < len(s) {
			s = s[i+1:]
		}
	}
	if item.Source == SourceInstallomator && strings.HasPrefix(strings.ToLower(item.Name), "microsoft ") {
		s = item.Name
	}
	s = strings.ToLower(s)
	var b strings.Builder
	lastDash := false
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z' || c >= '0' && c <= '9':
			b.WriteRune(c)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "product"
	}
	return out
}

func firstRepo(item Item) string {
	if item.Repo != "" {
		return item.Repo
	}
	for _, raw := range []string{item.URL, item.Homepage, item.CheckURL} {
		if repo := repoFromURL(raw); repo != "" {
			return repo
		}
	}
	return ""
}

func repoFromURL(raw string) string {
	m := githubRepo.FindStringSubmatch(raw)
	if m == nil {
		return ""
	}
	repo := m[2]
	repo = strings.TrimSuffix(repo, ".git")
	return m[1] + "/" + repo
}

func assetRegex(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	base := path.Base(u.Path)
	if base == "" || base == "." || base == "/" {
		return ""
	}
	ext := path.Ext(base)
	if ext == "" {
		return ""
	}
	return regexp.QuoteMeta(ext) + "$"
}

// ParseRef splits source:id.
func ParseRef(ref string) (string, string, error) {
	source, id, ok := strings.Cut(ref, ":")
	if !ok || source == "" || id == "" {
		return "", "", fmt.Errorf("hint %q must be source:id", ref)
	}
	switch source {
	case SourceHomebrew, SourceInstallomator, SourceAutoPkg:
		return source, id, nil
	default:
		return "", "", fmt.Errorf("unknown hint source %q", source)
	}
}

// Best returns the highest ranked match.
func Best(matches []Item) (Item, bool) {
	if len(matches) == 0 {
		return Item{}, false
	}
	return matches[0], true
}
