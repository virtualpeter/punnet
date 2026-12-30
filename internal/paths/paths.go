package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// Defaults are the OS-specific config and data locations.
type Defaults struct {
	ConfigFile       string
	ConfigDir        string
	UserConfigFile   string
	UserConfigDir    string
	SystemConfigFile string
	SystemConfigDir  string
	Library          string
	Home             string
	SystemHome       string
	Crate            string
}

// For returns path defaults for goos. An empty goos uses runtime.GOOS.
func For(goos string) Defaults {
	if goos == "" {
		goos = runtime.GOOS
	}
	home, _ := os.UserHomeDir()
	switch goos {
	case "darwin":
		userHome := filepath.Join(home, "Library", "Application Support", "punnet")
		return Defaults{
			ConfigFile:       filepath.Join(userHome, "config.yaml"),
			ConfigDir:        filepath.Join(userHome, "config.d"),
			UserConfigFile:   filepath.Join(userHome, "config.yaml"),
			UserConfigDir:    filepath.Join(userHome, "config.d"),
			SystemConfigFile: "/Library/Application Support/punnet/config.yaml",
			SystemConfigDir:  "/Library/Application Support/punnet/config.d",
			Library:          libraryDefault(filepath.Join(userHome, "library")),
			Home:             homeDefault(userHome, filepath.Join(home, ".local", "share", "punnet")),
			SystemHome:       "/Library/Application Support/punnet",
			Crate:            firstExisting("/usr/local/bin/crate", "/opt/homebrew/bin/crate"),
		}
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		roaming := os.Getenv("APPDATA")
		programData := os.Getenv("ProgramData")
		if local == "" {
			local = filepath.Join(home, "AppData", "Local")
		}
		if roaming == "" {
			roaming = filepath.Join(home, "AppData", "Roaming")
		}
		if programData == "" {
			programData = `C:\ProgramData`
		}
		userHome := filepath.Join(local, "punnet")
		return Defaults{
			ConfigFile:       filepath.Join(roaming, "punnet", "config.yaml"),
			ConfigDir:        filepath.Join(roaming, "punnet", "config.d"),
			UserConfigFile:   filepath.Join(roaming, "punnet", "config.yaml"),
			UserConfigDir:    filepath.Join(roaming, "punnet", "config.d"),
			SystemConfigFile: filepath.Join(programData, "punnet", "config.yaml"),
			SystemConfigDir:  filepath.Join(programData, "punnet", "config.d"),
			Library:          libraryDefault(filepath.Join(userHome, "library")),
			Home:             userHome,
			SystemHome:       filepath.Join(programData, "punnet"),
			Crate:            firstExisting(filepath.Join(programData, "punnet", "crate.exe"), `C:\Program Files\crate\crate.exe`),
		}
	default:
		userConfig := filepath.Join(home, ".config", "punnet")
		if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
			userConfig = filepath.Join(xdg, "punnet")
		}
		userHome := filepath.Join(home, ".local", "share", "punnet")
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			userHome = filepath.Join(xdg, "punnet")
		}
		return Defaults{
			ConfigFile:       filepath.Join(userConfig, "config.yaml"),
			ConfigDir:        filepath.Join(userConfig, "config.d"),
			UserConfigFile:   filepath.Join(userConfig, "config.yaml"),
			UserConfigDir:    filepath.Join(userConfig, "config.d"),
			SystemConfigFile: "/etc/punnet/config.yaml",
			SystemConfigDir:  "/etc/punnet/config.d",
			Library:          libraryDefault("/usr/share/punnet/library"),
			Home:             userHome,
			SystemHome:       "/var/lib/punnet",
			Crate:            firstExisting("/usr/local/bin/crate", "/usr/bin/crate"),
		}
	}
}

// Library is the curated recipe directory.
func Library() string {
	if v := os.Getenv("PUNNET_LIBRARY"); v != "" {
		return v
	}
	return For("").Library
}

// Home is the writable data directory for state and hint indexes.
func Home() string {
	if v := os.Getenv("PUNNET_HOME"); v != "" {
		return v
	}
	return For("").Home
}

func libraryDefault(fallback string) string {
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
	if fallback != "" {
		if _, err := os.Stat(fallback); err == nil {
			return fallback
		}
	}
	if _, err := os.Stat("library"); err == nil {
		return "library"
	}
	return fallback
}

func homeDefault(preferred, legacy string) string {
	if legacy != "" {
		if _, err := os.Stat(legacy); err == nil {
			return legacy
		}
	}
	return preferred
}

func firstExisting(paths ...string) string {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
