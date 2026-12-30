package httpapi

import (
	"os"
	"path/filepath"
	"testing"

	"punnet/internal/config"
)

func TestMain(m *testing.M) {
	_ = os.Setenv(config.EnvManagedPlist, filepath.Join(os.TempDir(), "punnet-httpapi-no-managed.plist"))
	os.Exit(m.Run())
}
