package ops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"punnet/internal/config"
)

func TestManagedLibraryRefusesEdits(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	lib := t.TempDir()
	plistPath := filepath.Join(dir, "managed.plist")
	xml := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>products</key>
  <dict>
    <key>santa</key>
    <dict>
      <key>name</key>
      <string>Santa</string>
      <key>check</key>
      <dict>
        <key>kind</key>
        <string>github-releases</string>
        <key>repo</key>
        <string>northpolesec/santa</string>
      </dict>
      <key>crate</key>
      <dict>
        <key>com.northpolesec.santa</key>
        <dict>
          <key>app</key>
          <string>{url}</string>
        </dict>
      </dict>
    </dict>
  </dict>
</dict>
</plist>`
	if err := os.WriteFile(plistPath, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvManagedPlist, plistPath)

	e := New(lib, home)
	recs, err := e.Recipes()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].ID != "santa" {
		t.Fatalf("recipes %#v", recs)
	}
	if _, err := e.Add(AddOpts{ID: "demo", Name: "Demo", CheckKind: "json", CheckURL: "https://example.com", VersionPath: "v"}); !errors.Is(err, ErrLibraryManaged) {
		t.Fatalf("add err %v", err)
	}
	if _, err := e.Set("santa", SetOpts{Name: "Other"}); !errors.Is(err, ErrLibraryManaged) {
		t.Fatalf("set err %v", err)
	}
	if err := e.Delete("santa"); !errors.Is(err, ErrLibraryManaged) {
		t.Fatalf("delete err %v", err)
	}
}
