package hints

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"punnet/internal/fetch"
)

const DefaultInstallomatorURL = "https://github.com/Installomator/Installomator/archive/refs/heads/main.tar.gz"

var (
	labelStart   = regexp.MustCompile(`(?m)^([A-Za-z0-9][A-Za-z0-9._-]*)\)\s*$`)
	assignString = regexp.MustCompile(`(?m)^[ \t]*([A-Za-z][A-Za-z0-9_]*)="([^"]*)"`)
	assignAny    = regexp.MustCompile(`(?m)^[ \t]*([A-Za-z][A-Za-z0-9_]*)=(.*)$`)
	httpURL      = regexp.MustCompile(`https?://[^"' \t]+`)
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
		item.URL = u
		if strings.Contains(u, "${") {
			item.Computed = true
		}
	} else if rawURL, ok := raw["downloadURL"]; ok {
		item.Computed = true
		item.Notes = "downloadURL is computed"
		if found := httpURL.FindString(rawURL); found != "" {
			item.CheckURL = found
		}
	}
	for _, key := range []string{"MAUSource", "appcast", "appcastURL", "sparkleFeed"} {
		if u, ok := fields[key]; ok {
			item.CheckURL = u
			item.Computed = true
		}
	}
	if item.CheckURL == "" {
		if found := firstFeedURL(text); found != "" && item.Computed {
			item.CheckURL = found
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
	if item.CheckURL != "" && item.CheckKind == "" {
		item.CheckKind = "feed"
	}
	return item, true
}

func firstFeedURL(text string) string {
	for _, u := range httpURL.FindAllString(text, -1) {
		lu := strings.ToLower(u)
		if strings.Contains(lu, "appcast") || strings.Contains(lu, "macautoupdate") || strings.HasSuffix(lu, ".xml") || strings.HasSuffix(lu, ".json") {
			return strings.TrimRight(u, ".,);")
		}
	}
	return ""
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
