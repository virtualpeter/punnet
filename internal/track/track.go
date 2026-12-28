package track

import (
	"regexp"
	"strconv"
	"strings"

	"punnet/internal/recipe"
)

var number = regexp.MustCompile(`[0-9]+`)

// Parts returns the numeric components of a version string.
func Parts(version string) []int {
	raw := number.FindAllString(version, -1)
	out := make([]int, 0, len(raw))
	for _, p := range raw {
		n, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	return out
}

// Depth is how many version components a track policy holds.
func Depth(within string) int {
	switch within {
	case "major":
		return 1
	case "minor":
		return 2
	case "patch":
		return 3
	default:
		return 0
	}
}

// Line truncates a version to the tracked components.
func Line(version, within string) string {
	parts := Parts(version)
	depth := Depth(within)
	if depth == 0 || len(parts) == 0 {
		return version
	}
	if depth > len(parts) {
		depth = len(parts)
	}
	out := make([]string, depth)
	for i := 0; i < depth; i++ {
		out[i] = strconv.Itoa(parts[i])
	}
	return strings.Join(out, ".")
}

// Same reports whether version stays inside the tracked line.
func Same(version, line, within string) bool {
	depth := Depth(within)
	if depth == 0 {
		return true
	}
	got := Parts(version)
	want := Parts(line)
	if len(got) == 0 || len(want) == 0 {
		return false
	}
	if depth > len(want) {
		depth = len(want)
	}
	if len(got) < depth {
		return false
	}
	for i := 0; i < depth; i++ {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// Current is the line a recipe should stay on.
func Current(r *recipe.Recipe, accepted string) string {
	if r.Track.Line != "" {
		return r.Track.Line
	}
	return accepted
}
