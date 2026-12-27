package paths

import (
	"os"
	"path/filepath"
)

// Library is the curated recipe directory.
func Library() string {
	if v := os.Getenv("PUNNET_LIBRARY"); v != "" {
		return v
	}
	if _, err := os.Stat("library"); err == nil {
		return "library"
	}
	exe, err := os.Executable()
	if err == nil {
		cand := filepath.Join(filepath.Dir(exe), "library")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "library"
}

// Home is the writable data directory for state and hint indexes.
func Home() string {
	if v := os.Getenv("PUNNET_HOME"); v != "" {
		return v
	}
	base, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".punnet")
	}
	return filepath.Join(base, ".local", "share", "punnet")
}
