package hints

import (
	"sort"
	"strconv"
	"strings"
)

// Group is one search result, possibly covering several majors of the same product.
type Group struct {
	Key     string
	Name    string
	Lines   []string
	Best    Item
	Members []Item
}

// FamilyKey is the product identity after dropping version and JDK labels.
func FamilyKey(item Item) string {
	raw := item.Name
	if raw == "" || raw == item.ID {
		raw = item.ID
	}
	joined := strings.ToLower(item.Name + " " + item.ID + " " + item.URL + " " + item.Homepage)
	if strings.Contains(joined, "corretto") {
		return "amazon-corretto"
	}
	tokens := splitIdent(raw)
	var keep []string
	for _, tok := range tokens {
		switch tok {
		case "microsoft", "ms", "com", "github", "autopkg", "download", "mac", "macos",
			"app", "pkg", "installer", "jdk", "jre", "aws", "amazon":
			if tok == "amazon" {
				keep = append(keep, tok)
			}
			continue
		}
		if tok == "reset" {
			return ""
		}
		if isDigits(tok) {
			continue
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

// LineOf returns the major or tracked line advertised by a hint.
func LineOf(item Item) string {
	for _, raw := range []string{item.Name, item.ID, item.URL, item.Version} {
		if line := firstLine(raw); line != "" {
			return line
		}
	}
	return ""
}

// FamilyMembers returns hints that belong to the same product family.
func FamilyMembers(indexes map[string]*Index, item Item) []Item {
	key := FamilyKey(item)
	if key == "" {
		return []Item{item}
	}
	var out []Item
	seen := map[string]bool{}
	for _, source := range []string{SourceHomebrew, SourceInstallomator, SourceAutoPkg} {
		idx := indexes[source]
		if idx == nil {
			continue
		}
		for _, other := range idx.Sorted() {
			if FamilyKey(other) != key {
				continue
			}
			ref := other.Source + ":" + other.ID
			if seen[ref] {
				continue
			}
			seen[ref] = true
			out = append(out, other)
		}
	}
	if len(out) == 0 {
		return []Item{item}
	}
	return out
}

// FamilyLines returns the distinct tracked lines in a family.
func FamilyLines(items []Item) []string {
	seen := map[string]bool{}
	var out []string
	for _, item := range items {
		line := LineOf(item)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	sort.Slice(out, func(i, j int) bool {
		ai, aerr := strconv.Atoi(out[i])
		bi, berr := strconv.Atoi(out[j])
		if aerr == nil && berr == nil {
			return ai < bi
		}
		return out[i] < out[j]
	})
	return out
}

// GroupMatches collapses versioned siblings into one search result.
func GroupMatches(matches []Item) []Group {
	familyLines := map[string]map[string]bool{}
	for _, item := range matches {
		key := FamilyKey(item)
		line := LineOf(item)
		if key == "" || line == "" {
			continue
		}
		if familyLines[key] == nil {
			familyLines[key] = map[string]bool{}
		}
		familyLines[key][line] = true
	}
	var out []Group
	index := map[string]int{}
	for _, item := range matches {
		key := FamilyKey(item)
		collapse := key != "" && len(familyLines[key]) > 1
		groupKey := item.Source + ":" + item.ID
		name := item.Name
		if name == "" {
			name = item.ID
		}
		if collapse {
			groupKey = key
			name = familyName(item)
		}
		if i, ok := index[groupKey]; ok {
			out[i].Members = append(out[i].Members, item)
			if betterFamilyHint(item, out[i].Best) {
				out[i].Best = item
			}
			if line := LineOf(item); line != "" && !contains(out[i].Lines, line) {
				out[i].Lines = append(out[i].Lines, line)
			}
			continue
		}
		g := Group{
			Key:     groupKey,
			Name:    name,
			Best:    item,
			Members: []Item{item},
		}
		if collapse {
			g.Key = key
		}
		if line := LineOf(item); line != "" {
			g.Lines = []string{line}
		}
		index[groupKey] = len(out)
		out = append(out, g)
	}
	for i := range out {
		sort.Slice(out[i].Lines, func(a, b int) bool {
			ai, aerr := strconv.Atoi(out[i].Lines[a])
			bi, berr := strconv.Atoi(out[i].Lines[b])
			if aerr == nil && berr == nil {
				return ai < bi
			}
			return out[i].Lines[a] < out[i].Lines[b]
		})
	}
	return out
}

func betterFamilyHint(cand, best Item) bool {
	return familyHintScore(cand) > familyHintScore(best)
}

func familyHintScore(item Item) int {
	s := 0
	if strings.Contains(item.URL, "/downloads/latest/") {
		s += 20
	}
	if item.Source == SourceInstallomator {
		s += 5
	}
	if strings.Contains(item.URL, "${") || strings.Contains(item.URL, "{arch}") {
		s += 3
	}
	return s
}

// DefaultLines chooses the majors to keep when the user does not pass --track-lines.
func DefaultLines(g Group) []string {
	if g.Key == "amazon-corretto" || FamilyKey(g.Best) == "amazon-corretto" {
		var lts []string
		for _, line := range g.Lines {
			switch line {
			case "8", "11", "17", "21", "25":
				lts = append(lts, line)
			}
		}
		if len(lts) > 0 {
			return lts
		}
	}
	if len(g.Lines) > 0 {
		return append([]string{}, g.Lines...)
	}
	return nil
}

func familyName(item Item) string {
	if FamilyKey(item) == "amazon-corretto" {
		return "Amazon Corretto"
	}
	name := item.Name
	if name == "" {
		name = item.ID
	}
	line := LineOf(item)
	if line != "" {
		name = strings.ReplaceAll(name, line, "")
	}
	name = strings.ReplaceAll(name, "JDK", "")
	name = strings.ReplaceAll(name, "JRE", "")
	return strings.Join(strings.Fields(name), " ")
}

func firstLine(raw string) string {
	tokens := splitIdent(raw)
	for _, tok := range tokens {
		if isDigits(tok) && len(tok) <= 2 {
			return tok
		}
	}
	return ""
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func contains(vals []string, want string) bool {
	for _, v := range vals {
		if v == want {
			return true
		}
	}
	return false
}
