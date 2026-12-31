package hints

import (
	"sort"
	"strings"
	"unicode"

	"punnet/internal/store"
)

var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "for": true, "of": true,
	"standalone": true, "installer": true, "install": true, "latest": true,
	"mac": true, "macos": true, "osx": true, "pkg": true, "package": true,
	"app": true, "application": true, "download": true,
}

// Search returns hint items matching the query tokens.
func Search(indexes map[string]*Index, query string) []Item {
	tokens := queryTokens(query)
	if len(tokens) == 0 {
		return nil
	}
	wantInstaller := strings.Contains(strings.ToLower(query), "install")
	var out []Item
	for _, source := range []string{SourceHomebrew, SourceInstallomator, SourceAutoPkg} {
		idx := indexes[source]
		if idx == nil {
			continue
		}
		for _, item := range idx.Sorted() {
			if hintMatches(item, tokens) {
				if skipWeakMatch(item, tokens) {
					continue
				}
				out = append(out, item)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := score(out[i], tokens, wantInstaller), score(out[j], tokens, wantInstaller)
		if si != sj {
			return si > sj
		}
		if out[i].Source != out[j].Source {
			return sourceRank(out[i].Source) < sourceRank(out[j].Source)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func queryTokens(query string) []string {
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	var out []string
	for _, f := range fields {
		if f == "" || stopWords[f] {
			continue
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		q := strings.ToLower(strings.TrimSpace(query))
		if q != "" {
			return []string{q}
		}
	}
	return out
}

func hintMatches(item Item, tokens []string) bool {
	hay := strings.ToLower(strings.Join([]string{item.ID, item.Name, item.Homepage, item.URL, item.CheckURL}, " "))
	for _, tok := range tokens {
		if !strings.Contains(hay, tok) {
			return false
		}
	}
	return true
}

func skipWeakMatch(item Item, tokens []string) bool {
	id := strings.ToLower(item.ID)
	name := strings.ToLower(item.Name)
	query := strings.Join(tokens, " ")
	if (strings.Contains(id, "reset") || strings.Contains(name, "reset")) && !strings.Contains(query, "reset") {
		return true
	}
	if (strings.Contains(id, "2016") || strings.Contains(name, "2016")) && !strings.Contains(query, "2016") {
		return true
	}
	return false
}

func score(item Item, tokens []string, wantInstaller bool) int {
	id := strings.ToLower(item.ID)
	name := strings.ToLower(item.Name)
	s := 0
	joined := strings.Join(tokens, " ")
	if id == joined || name == joined {
		s += 50
	}
	if strings.Contains(name, joined) {
		s += 20
	}
	for _, tok := range tokens {
		if name == tok || id == tok {
			s += 15
		}
		if strings.HasPrefix(name, tok) || strings.HasPrefix(id, tok) {
			s += 5
		}
	}
	if item.URL != "" {
		s += 8
	}
	if item.CheckURL != "" || item.Repo != "" {
		s += 18
	}
	if strings.Contains(item.CheckURL, "MacAutoupdate") {
		s += 10
	}
	if wantInstaller && strings.Contains(strings.ToLower(item.URL), "installer") {
		s += 12
	}
	if strings.Contains(id, "reset") || strings.Contains(name, "reset") {
		s -= 30
	}
	if strings.Contains(id, "2016") || strings.Contains(name, "2016") {
		s -= 20
	}
	if strings.Contains(id, "2019") || strings.Contains(name, "2019") {
		s -= 8
	}
	if item.Source == SourceAutoPkg && item.URL == "" && item.Repo == "" && item.CheckURL == "" {
		s -= 15
	}
	return s
}

func sourceRank(source string) int {
	switch source {
	case SourceInstallomator:
		return 0
	case SourceHomebrew:
		return 1
	default:
		return 2
	}
}

// Empty reports whether every index has no items.
func Empty(indexes map[string]*Index) bool {
	for _, idx := range indexes {
		if idx != nil && len(idx.Items) > 0 {
			return false
		}
	}
	return true
}

// NeedsImport reports whether any catalog has never been imported, or the
// Installomator parser version stored in meta is stale.
func NeedsImport(home string, indexes map[string]*Index) bool {
	for _, source := range []string{SourceHomebrew, SourceInstallomator, SourceAutoPkg} {
		idx := indexes[source]
		if idx == nil || idx.FetchedAt.IsZero() {
			return true
		}
	}
	return InstallomatorParserStale(home)
}

// InstallomatorParserStale reports whether stored Installomator hints were
// parsed by an older parser.
func InstallomatorParserStale(home string) bool {
	if home == "" {
		return false
	}
	db, err := store.Open(home)
	if err != nil {
		return false
	}
	v, err := db.Meta(installomatorParserMeta)
	if err != nil {
		return false
	}
	return v != InstallomatorParserVersion
}

// Related returns other hints that look like the same product.
func Related(indexes map[string]*Index, item Item) []Item {
	key := ProductKey(item)
	if key == "" {
		return nil
	}
	var out []Item
	for _, source := range []string{SourceHomebrew, SourceInstallomator, SourceAutoPkg} {
		idx := indexes[source]
		if idx == nil {
			continue
		}
		for _, other := range idx.Sorted() {
			if other.Source == item.Source && other.ID == item.ID {
				continue
			}
			if ProductKey(other) == key {
				out = append(out, other)
			}
		}
	}
	return out
}

// ProductKey is a loose product identity used to join hints from different catalogs.
func ProductKey(item Item) string {
	raw := item.Name
	if raw == "" || raw == item.ID {
		raw = item.ID
		if i := strings.LastIndex(raw, "."); i >= 0 && i+1 < len(raw) {
			raw = raw[i+1:]
		}
	}
	tokens := splitIdent(raw)
	var keep []string
	for _, tok := range tokens {
		switch tok {
		case "microsoft", "ms", "com", "github", "autopkg", "download", "mac", "macos",
			"2016", "2019", "app", "pkg", "installer":
			continue
		}
		if tok == "reset" {
			return ""
		}
		if strings.HasPrefix(tok, "microsoft") && len(tok) > len("microsoft") {
			tok = strings.TrimPrefix(tok, "microsoft")
		} else if strings.HasPrefix(tok, "ms") && len(tok) > 2 {
			tok = strings.TrimPrefix(tok, "ms")
		}
		keep = append(keep, tok)
	}
	return strings.Join(keep, "-")
}

func splitIdent(s string) []string {
	var b strings.Builder
	prevClass := 0
	for _, r := range s {
		class := 0
		switch {
		case r >= 'A' && r <= 'Z':
			class = 1
		case r >= 'a' && r <= 'z':
			class = 2
		case r >= '0' && r <= '9':
			class = 3
		}
		if class == 0 {
			if b.Len() > 0 && b.String()[b.Len()-1] != ' ' {
				b.WriteByte(' ')
			}
			prevClass = 0
			continue
		}
		if prevClass == 2 && class == 1 {
			b.WriteByte(' ')
		} else if prevClass != 0 && class == 3 && prevClass != 3 {
			b.WriteByte(' ')
		} else if prevClass == 3 && class != 3 {
			b.WriteByte(' ')
		}
		if r >= 'A' && r <= 'Z' {
			r = r - 'A' + 'a'
		}
		b.WriteRune(r)
		prevClass = class
	}
	return strings.Fields(b.String())
}
