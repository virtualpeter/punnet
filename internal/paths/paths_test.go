package paths

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultsByOS(t *testing.T) {
	darwin := For("darwin")
	if !strings.Contains(darwin.SystemConfigFile, "Application Support/punnet/config.yaml") {
		t.Fatalf("darwin system config %s", darwin.SystemConfigFile)
	}
	if filepath.Base(darwin.SystemConfigDir) != "config.d" {
		t.Fatalf("darwin config.d %s", darwin.SystemConfigDir)
	}
	linux := For("linux")
	if linux.SystemConfigFile != "/etc/punnet/config.yaml" || linux.SystemHome != "/var/lib/punnet" {
		t.Fatalf("linux defaults %#v", linux)
	}
	win := For("windows")
	if !strings.Contains(win.SystemConfigDir, "config.d") {
		t.Fatalf("windows config.d %s", win.SystemConfigDir)
	}
}
