package main

import (
	"runtime/debug"
	"strings"
)

// version is set by the linker: -X main.version=<tag-or-commit>.
var version string

func punnetVersion() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "devel"
	}
	if rel := releaseVersion(info.Main.Version); rel != "" {
		if strings.HasSuffix(info.Main.Version, "+dirty") {
			rel += "-dirty"
		}
		return rel
	}
	var rev, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if rev == "" {
		return "devel"
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if modified == "true" {
		rev += "-dirty"
	}
	return rev
}

func releaseVersion(v string) string {
	v = strings.TrimSuffix(v, "+dirty")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	if v == "" || v == "(devel)" {
		return ""
	}
	return v
}
