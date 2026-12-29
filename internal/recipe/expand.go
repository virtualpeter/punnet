package recipe

import "strings"

// ExpandAll turns recipes with several tracked lines into one instance per line.
func ExpandAll(recs []*Recipe) []*Recipe {
	var out []*Recipe
	for _, r := range recs {
		out = append(out, r.Expand()...)
	}
	return out
}

// Expand returns the buildable instances of a recipe.
func (r *Recipe) Expand() []*Recipe {
	if len(r.Track.Lines) == 0 {
		return []*Recipe{r}
	}
	out := make([]*Recipe, 0, len(r.Track.Lines))
	for _, line := range r.Track.Lines {
		out = append(out, r.ForLine(line))
	}
	return out
}

// ForLine returns a copy of the recipe pinned to one tracked line.
func (r *Recipe) ForLine(line string) *Recipe {
	cp := *r
	cp.Parent = r.ID
	cp.ID = r.ID + "-" + LineID(line)
	cp.Name = strings.TrimSpace(r.Name + " " + line)
	cp.Track.Line = line
	cp.Track.Lines = nil
	cp.BundleID = renderLine(r.BundleID, line)
	cp.Homepage = renderLine(r.Homepage, line)
	cp.Check.URL = renderLine(r.Check.URL, line)
	cp.Check.Repo = renderLine(r.Check.Repo, line)
	cp.Check.Asset = renderLine(r.Check.Asset, line)
	cp.Check.Version = renderLine(r.Check.Version, line)
	cp.Check.Download = renderLine(r.Check.Download, line)
	cp.Check.Published = renderLine(r.Check.Published, line)
	cp.Download.URL = renderLine(r.Download.URL, line)
	return &cp
}

// Matches reports whether id names this recipe or its family.
func (r *Recipe) Matches(id string) bool {
	return id == "" || r.ID == id || r.Parent == id
}

// LineID makes a kebab-case suffix from a tracked line.
func LineID(line string) string {
	s := strings.ToLower(strings.TrimSpace(line))
	s = strings.ReplaceAll(s, ".", "-")
	return s
}

func renderLine(s, line string) string {
	return strings.ReplaceAll(s, "{line}", line)
}
