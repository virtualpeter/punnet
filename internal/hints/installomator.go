package hints

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"punnet/internal/fetch"
)

const DefaultInstallomatorURL = "https://github.com/Installomator/Installomator/archive/refs/heads/main.tar.gz"

var (
	labelStart    = regexp.MustCompile(`(?m)^([A-Za-z0-9][A-Za-z0-9._-]*)\)\s*$`)
	assignString  = regexp.MustCompile(`(?m)^[ \t]*([A-Za-z][A-Za-z0-9_]*)="([^"]*)"`)
	assignAny     = regexp.MustCompile(`(?m)^[ \t]*([A-Za-z][A-Za-z0-9_]*)=(.*)$`)
	httpURL       = regexp.MustCompile(`https?://[^"' \t<>]+`)
	plistKey      = regexp.MustCompile(`\b(CFBundleShortVersionString|CFBundleVersion)\b`)
	jsonValuePath = regexp.MustCompile(`getJSONValue\s+(?:"[^"]*"|'[^']*'|\$\{?[A-Za-z0-9_]+\}?|"\$\([^"]*\)")\s+"([^"]+)"`)
	jsonIndex     = regexp.MustCompile(`\[(\d+)\]`)
	sedExpr       = regexp.MustCompile(`sed(?:\s+-[A-Za-z]+)*\s+['"]s/(.+)/([^/]*)/[g0-9]*['"]`)
)

// ImportInstallomator reads label fragments from a tarball URL, tarball file, or directory.
func ImportInstallomator(client *fetch.Client, from string) (*Index, error) {
	if from == "" {
		from = envOr("PUNNET_INSTALLOMATOR_URL", DefaultInstallomatorURL)
	}
	idx := &Index{
		Source:    SourceInstallomator,
		FetchedAt: time.Now().UTC(),
		Items:     map[string]Item{},
	}
	err := walkSource(client, from, func(name string, body []byte) error {
		if !strings.HasSuffix(name, ".sh") {
			return nil
		}
		if !strings.Contains(filepath.ToSlash(name), "fragments/labels/") && filepath.Ext(name) == ".sh" {
			// Allow a flat fixture directory of label files.
			if strings.Contains(filepath.ToSlash(name), "/") && !strings.Contains(filepath.ToSlash(name), "labels/") {
				return nil
			}
		}
		item, ok := ParseInstallomatorLabel(body)
		if !ok {
			return nil
		}
		idx.Items[item.ID] = item
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(idx.Items) == 0 {
		return nil, fmt.Errorf("installomator: no labels found in %s", from)
	}
	return idx, nil
}

// ParseInstallomatorLabel extracts static fields from one label fragment.
// It never executes the shell.
func ParseInstallomatorLabel(body []byte) (Item, bool) {
	text := string(body)
	id := ""
	if m := labelStart.FindStringSubmatch(text); m != nil {
		id = m[1]
	}
	fields := map[string]string{}
	raw := map[string]string{}
	for _, m := range assignString.FindAllStringSubmatch(text, -1) {
		fields[m[1]] = m[2]
	}
	for _, m := range assignAny.FindAllStringSubmatch(text, -1) {
		raw[m[1]] = strings.TrimSpace(m[2])
	}
	if id == "" {
		return Item{}, false
	}
	item := Item{
		Source: SourceInstallomator,
		ID:     id,
		Name:   fields["name"],
		Type:   fields["type"],
		TeamID: fields["expectedTeamID"],
	}
	if item.Name == "" {
		item.Name = id
	}
	if u, ok := fields["downloadURL"]; ok {
		item.URL = templateAppVersion(u)
		if strings.Contains(u, "${") || strings.Contains(u, "$appNewVersion") {
			item.Computed = true
		}
	} else if rawURL, ok := raw["downloadURL"]; ok {
		item.Computed = true
		item.Notes = "downloadURL is computed"
		if found := firstHTTPURL(rawURL); found != "" {
			item.CheckURL = found
		}
	}
	for _, key := range []string{"MAUSource", "appcast", "appcastURL", "sparkleFeed"} {
		if u, ok := fields[key]; ok {
			item.CheckURL = cleanURL(u)
			item.Computed = true
		}
	}
	if strings.Contains(text, "downloadURLFromGit") || strings.Contains(text, "versionFromGit") {
		item.CheckKind = "github-releases"
		item.Computed = true
		if repo := gitHubRepoFromLabel(text); repo != "" {
			item.Repo = repo
		}
	}
	if strings.Contains(strings.ToLower(text), "sparkle") || strings.Contains(text, "appcast") {
		if item.CheckKind == "" {
			item.CheckKind = "sparkle"
		}
	}
	if item.CheckKind != "github-releases" {
		applyVersionFeed(&item, text, raw, fields)
	}
	if item.CheckURL == "" {
		if found := firstFeedURL(text); found != "" {
			item.CheckURL = found
		}
	}
	if item.CheckURL != "" && (item.CheckKind == "" || item.CheckKind == "feed") {
		item.CheckKind = classifyCheckURL(item.CheckURL)
	}
	return item, true
}

func applyVersionFeed(item *Item, text string, raw, fields map[string]string) {
	feedURL := versionURLFromLabel(text, raw, item.URL)
	if feedURL == "" {
		return
	}
	item.CheckURL = feedURL
	if item.CheckKind == "" || item.CheckKind == "feed" {
		item.CheckKind = classifyCheckURL(feedURL)
	}
	switch item.CheckKind {
	case "xml":
		if key := inferPlistKey(text, fields); key != "" {
			item.VersionKey = key
		}
	case "json":
		if path := inferJSONPath(text, raw["appNewVersion"]); path != "" {
			item.VersionPath = path
		}
	case "http":
		if re := inferVersionRegex(raw["appNewVersion"], text); re != "" {
			item.VersionRegex = re
		}
	}
}

func versionURLFromLabel(text string, raw map[string]string, downloadURL string) string {
	var urls []string
	add := func(s string) {
		for _, u := range httpURLs(s) {
			urls = appendUnique(urls, u)
		}
	}
	add(raw["appNewVersion"])
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "appNewVersion") || strings.Contains(line, "curl") {
			add(line)
		}
	}
	if strings.Contains(raw["appNewVersion"], "downloadURL") && downloadURL != "" {
		urls = appendUnique(urls, cleanURL(downloadURL))
	}
	return pickVersionURL(urls, downloadURL)
}

func pickVersionURL(urls []string, downloadURL string) string {
	var fallback, other string
	for _, u := range urls {
		if sameURL(u, downloadURL) {
			if fallback == "" {
				fallback = u
			}
			continue
		}
		switch classifyCheckURL(u) {
		case "xml", "json", "sparkle":
			return u
		}
		if other == "" {
			other = u
		}
	}
	if other != "" {
		return other
	}
	return fallback
}

func classifyCheckURL(raw string) string {
	u := strings.ToLower(raw)
	parsed, err := url.Parse(raw)
	ext := ""
	if err == nil {
		ext = strings.ToLower(path.Ext(parsed.Path))
	}
	switch {
	case strings.Contains(u, "appcast") || strings.Contains(u, "sparkle"):
		return "sparkle"
	case strings.Contains(u, "macautoupdate") || ext == ".plist" || ext == ".xml":
		return "xml"
	case ext == ".json" || strings.Contains(u, ".json"):
		return "json"
	default:
		return "http"
	}
}

func inferPlistKey(text string, fields map[string]string) string {
	if key := fields["versionKey"]; key != "" {
		return key
	}
	if m := plistKey.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

func inferJSONPath(text, appNewVersion string) string {
	src := appNewVersion
	if src == "" {
		src = text
	}
	if m := jsonValuePath.FindStringSubmatch(src); m != nil {
		return simpleJSONPath(m[1])
	}
	if m := jsonValuePath.FindStringSubmatch(text); m != nil {
		return simpleJSONPath(m[1])
	}
	return ""
}

func simpleJSONPath(p string) string {
	if p == "" || strings.Contains(p, "filter(") || strings.Contains(p, "=>") || strings.Contains(p, " ") {
		return ""
	}
	p = jsonIndex.ReplaceAllString(p, ".$1")
	return strings.TrimPrefix(p, ".")
}

func inferVersionRegex(appNewVersion, text string) string {
	if re := regexFromSed(appNewVersion); re != "" {
		return re
	}
	return regexFromSed(text)
}

func regexFromSed(text string) string {
	m := sedExpr.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	pat := m[1]
	repl := m[2]
	if !strings.Contains(repl, `\1`) && !strings.Contains(repl, "$1") {
		return ""
	}
	pat = strings.ReplaceAll(pat, `\/`, `/`)
	pat = strings.ReplaceAll(pat, `\(`, `(`)
	pat = strings.ReplaceAll(pat, `\)`, `)`)
	if _, err := regexp.Compile(pat); err != nil || !strings.Contains(pat, "(") {
		return ""
	}
	return pat
}

func firstFeedURL(text string) string {
	for _, u := range httpURLs(text) {
		switch classifyCheckURL(u) {
		case "xml", "json", "sparkle":
			return u
		}
	}
	return ""
}

func firstHTTPURL(text string) string {
	urls := httpURLs(text)
	if len(urls) == 0 {
		return ""
	}
	return urls[0]
}

func httpURLs(text string) []string {
	var out []string
	for _, raw := range httpURL.FindAllString(text, -1) {
		u := cleanURL(raw)
		if realHTTPURL(u) {
			out = append(out, u)
		}
	}
	return out
}

func cleanURL(raw string) string {
	return strings.TrimRight(raw, ".,);'\"\\")
}

func realHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	if strings.Contains(raw, ".*") || strings.Contains(raw, `\`) || strings.ContainsAny(raw, "[](){}|^$") {
		return false
	}
	return true
}

func templateAppVersion(s string) string {
	s = strings.ReplaceAll(s, "${appNewVersion}", "{version}")
	s = strings.ReplaceAll(s, "$appNewVersion", "{version}")
	return s
}

func sameURL(a, b string) bool {
	return strings.TrimRight(a, "/") == strings.TrimRight(b, "/") && a != "" && b != ""
}

func appendUnique(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

func gitHubRepoFromLabel(text string) string {
	re := regexp.MustCompile(`(?:downloadURLFromGit|versionFromGit)\s+([A-Za-z0-9_.-]+)\s+([A-Za-z0-9_.-]+)`)
	if m := re.FindStringSubmatch(text); m != nil {
		return m[1] + "/" + m[2]
	}
	return ""
}

func walkSource(client *fetch.Client, from string, fn func(name string, body []byte) error) error {
	if isHTTP(from) {
		body, _, err := client.Get(from)
		if err != nil {
			return err
		}
		if strings.HasSuffix(from, ".tar.gz") || strings.HasSuffix(from, ".tgz") || bytes.HasPrefix(body, []byte{0x1f, 0x8b}) {
			return walkTarGz(bytes.NewReader(body), fn)
		}
		return fn(from, body)
	}
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return walkDir(from, fn)
	}
	if strings.HasSuffix(from, ".tar.gz") || strings.HasSuffix(from, ".tgz") {
		f, err := os.Open(from)
		if err != nil {
			return err
		}
		defer f.Close()
		return walkTarGz(f, fn)
	}
	body, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return fn(from, body)
}
