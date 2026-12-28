package drift

import (
	"fmt"
	"strings"

	"punnet/internal/hints"
	"punnet/internal/recipe"
	"punnet/internal/state"
)

// Finding is one difference between our recipe and a community hint.
type Finding struct {
	Product string
	Source  string
	Field   string
	Ours    string
	Hint    string
	Message string
}

func (f Finding) String() string {
	if f.Message != "" {
		return fmt.Sprintf("%s  %s  %s", f.Product, f.Source, f.Message)
	}
	return fmt.Sprintf("%s  %s  %s  ours=%s  hint=%s", f.Product, f.Source, f.Field, empty(f.Ours), empty(f.Hint))
}

func empty(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Compare reports hint drift for one recipe against imported indexes.
func Compare(r *recipe.Recipe, indexes map[string]*hints.Index, rec state.Record) []Finding {
	var out []Finding
	for _, token := range hintTokens(r, hints.SourceHomebrew, indexes[hints.SourceHomebrew]) {
		out = append(out, compareHomebrew(r, indexes[hints.SourceHomebrew], token, rec)...)
	}
	for _, label := range hintTokens(r, hints.SourceInstallomator, indexes[hints.SourceInstallomator]) {
		out = append(out, compareInstallomator(r, indexes[hints.SourceInstallomator], label, rec)...)
	}
	for _, id := range hintTokens(r, hints.SourceAutoPkg, indexes[hints.SourceAutoPkg]) {
		out = append(out, compareAutoPkg(r, indexes[hints.SourceAutoPkg], id)...)
	}
	return out
}

func hintTokens(r *recipe.Recipe, source string, idx *hints.Index) []string {
	if token := r.Hint(source); token != "" {
		return []string{token}
	}
	if idx == nil || len(idx.Items) == 0 {
		return nil
	}
	if _, ok := idx.Get(r.ID); ok {
		return []string{r.ID}
	}
	wantKey := hints.ProductKey(hints.Item{ID: r.ID, Name: r.Name})
	var out []string
	seen := map[string]bool{}
	for _, item := range idx.Sorted() {
		if hints.LibraryID(item) != r.ID && (wantKey == "" || hints.ProductKey(item) != wantKey) {
			continue
		}
		if seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		out = append(out, item.ID)
	}
	return out
}

func compareHomebrew(r *recipe.Recipe, idx *hints.Index, token string, rec state.Record) []Finding {
	if idx == nil || len(idx.Items) == 0 {
		return []Finding{{Product: r.ID, Source: hints.SourceHomebrew, Message: "hint index missing; run punnet import homebrew"}}
	}
	item, ok := idx.Get(token)
	if !ok {
		return []Finding{{Product: r.ID, Source: hints.SourceHomebrew, Message: fmt.Sprintf("cask %s not found", token)}}
	}
	var out []Finding
	oursURL := r.Download.URL
	if oursURL == "" {
		oursURL = rec.URL
	}
	if item.URL != "" && oursURL != "" && !urlRelated(oursURL, item.URL) {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceHomebrew, Field: "url", Ours: oursURL, Hint: item.URL})
	}
	if rec.Version != "" && item.Version != "" && !versionRelated(rec.Version, item.Version) {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceHomebrew, Field: "version", Ours: rec.Version, Hint: item.Version})
	}
	return out
}

func compareInstallomator(r *recipe.Recipe, idx *hints.Index, label string, rec state.Record) []Finding {
	if idx == nil || len(idx.Items) == 0 {
		return []Finding{{Product: r.ID, Source: hints.SourceInstallomator, Message: "hint index missing; run punnet import installomator"}}
	}
	item, ok := idx.Get(label)
	if !ok {
		return []Finding{{Product: r.ID, Source: hints.SourceInstallomator, Message: fmt.Sprintf("label %s not found", label)}}
	}
	var out []Finding
	if item.TeamID != "" && r.TeamID != "" && item.TeamID != r.TeamID {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceInstallomator, Field: "team_id", Ours: r.TeamID, Hint: item.TeamID})
	}
	if item.CheckURL != "" && r.Check.URL != "" && !urlRelated(r.Check.URL, item.CheckURL) {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceInstallomator, Field: "check_url", Ours: r.Check.URL, Hint: item.CheckURL})
	}
	oursURL := r.Download.URL
	if oursURL == "" {
		oursURL = rec.URL
	}
	if !item.Computed && item.URL != "" && oursURL != "" && !urlRelated(oursURL, item.URL) {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceInstallomator, Field: "url", Ours: oursURL, Hint: item.URL})
	}
	if item.Repo != "" && r.Check.Repo != "" && item.Repo != r.Check.Repo {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceInstallomator, Field: "repo", Ours: r.Check.Repo, Hint: item.Repo})
	}
	return out
}

func compareAutoPkg(r *recipe.Recipe, idx *hints.Index, id string) []Finding {
	if idx == nil || len(idx.Items) == 0 {
		return []Finding{{Product: r.ID, Source: hints.SourceAutoPkg, Message: "hint index missing; run punnet import autopkg"}}
	}
	item, ok := idx.Get(id)
	if !ok {
		return []Finding{{Product: r.ID, Source: hints.SourceAutoPkg, Message: fmt.Sprintf("recipe %s not found", id)}}
	}
	var out []Finding
	if item.Repo != "" && r.Check.Repo != "" && item.Repo != r.Check.Repo {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceAutoPkg, Field: "repo", Ours: r.Check.Repo, Hint: item.Repo})
	}
	if item.CheckURL != "" && r.Check.URL != "" && !urlRelated(r.Check.URL, item.CheckURL) {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceAutoPkg, Field: "check_url", Ours: r.Check.URL, Hint: item.CheckURL})
	}
	if item.URL != "" && r.Download.URL != "" && !strings.Contains(item.URL, "%") && !urlRelated(r.Download.URL, item.URL) {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceAutoPkg, Field: "url", Ours: r.Download.URL, Hint: item.URL})
	}
	if item.CheckKind != "" && r.Check.Kind != "" && item.CheckKind != r.Check.Kind {
		out = append(out, Finding{Product: r.ID, Source: hints.SourceAutoPkg, Field: "check_kind", Ours: r.Check.Kind, Hint: item.CheckKind})
	}
	return out
}

func urlRelated(a, b string) bool {
	a = strings.TrimRight(strings.ToLower(a), "/")
	b = strings.TrimRight(strings.ToLower(b), "/")
	if a == b {
		return true
	}
	if strings.Contains(a, b) || strings.Contains(b, a) {
		return true
	}
	return stripVersionish(a) == stripVersionish(b)
}

func versionRelated(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == b {
		return true
	}
	// Homebrew sometimes stores "version,build".
	if strings.HasPrefix(b, a+",") || strings.HasPrefix(a, b+",") {
		return true
	}
	return false
}

func stripVersionish(u string) string {
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c >= '0' && c <= '9' {
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}
