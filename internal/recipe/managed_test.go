package recipe

import (
	"os"
	"path/filepath"
	"testing"

	"punnet/internal/config"
)

func TestMain(m *testing.M) {
	_ = os.Setenv(config.EnvManagedPlist, filepath.Join(os.TempDir(), "punnet-recipe-no-managed.plist"))
	os.Exit(m.Run())
}

func TestLoadActiveManagedSanta(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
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
      <key>bundle_id</key>
      <string>com.northpolesec.santa</string>
      <key>check</key>
      <dict>
        <key>kind</key>
        <string>github-releases</string>
        <key>repo</key>
        <string>northpolesec/santa</string>
        <key>asset</key>
        <string>^santa-[0-9.]+\.dmg$</string>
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

	recs, err := LoadActive(filepath.Join(dir, "missing-library"), home)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].ID != "santa" || recs[0].Name != "Santa" {
		t.Fatalf("library %#v", recs)
	}
	if recs[0].Check.Repo != "northpolesec/santa" {
		t.Fatalf("check %#v", recs[0].Check)
	}
	if recs[0].Check.Asset != `^santa-[0-9.]+\.dmg$` {
		t.Fatalf("asset %q", recs[0].Check.Asset)
	}
	cratePath := filepath.Join(home, "library", "santa", "crate.json")
	if _, err := os.Stat(cratePath); err != nil {
		t.Fatal(err)
	}
	data, err := recs[0].LoadCrateJSON("2026.11", "https://example.com/santa.dmg")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" {
		t.Fatal("empty crate json")
	}
}

func TestLoadActiveFallsBackToLibrary(t *testing.T) {
	home := t.TempDir()
	lib := t.TempDir()
	product := filepath.Join(lib, "demo")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(product, "recipe.json"), []byte(`{"id":"demo","name":"Demo","check":{"kind":"json","url":"https://example.com","version":"v"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvManagedPlist, filepath.Join(t.TempDir(), "missing.plist"))
	recs, err := LoadActive(lib, home)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].ID != "demo" {
		t.Fatalf("library %#v", recs)
	}
}
