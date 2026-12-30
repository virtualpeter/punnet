package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	_ = os.Setenv(EnvManagedPlist, filepath.Join(os.TempDir(), "punnet-config-no-managed.plist"))
	os.Exit(m.Run())
}

func TestLoadConfigDirAndCLIOverride(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	drop := filepath.Join(dir, "config.d")
	if err := os.Mkdir(drop, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("library: /from-file\nhome: /home-file\ncrate: /bin/crate-file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(drop, "10-home.yaml"), []byte("home: /home-drop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvManagedPlist, filepath.Join(dir, "missing.plist"))
	t.Setenv("PUNNET_LIBRARY", "")
	t.Setenv("PUNNET_HOME", "")
	t.Setenv("CRATE", "")
	t.Setenv("PUNNET_CRATE", "")
	cfg, err := Load(Options{ConfigFile: cfgPath, ConfigDir: drop, Library: "/from-cli"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Library != "/from-cli" {
		t.Fatalf("library %s", cfg.Library)
	}
	if cfg.Home != "/home-drop" {
		t.Fatalf("home %s", cfg.Home)
	}
	if cfg.Crate != "/bin/crate-file" {
		t.Fatalf("crate %s", cfg.Crate)
	}
	if cfg.ConfigFile != cfgPath && cfg.ConfigFile == "" {
		t.Fatalf("config file %s", cfg.ConfigFile)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("library: /from-file\ncrate: /file-crate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvManagedPlist, filepath.Join(dir, "missing.plist"))
	t.Setenv("PUNNET_LIBRARY", "/from-env")
	t.Setenv("CRATE", "/env-crate")
	cfg, err := Load(Options{ConfigFile: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Library != "/from-env" || cfg.Crate != "/env-crate" {
		t.Fatalf("cfg %#v", cfg)
	}
}

func TestManagedForceThenCLI(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("library: /from-file\nhome: /home-file\ncrate: /file-crate\nschedule:\n  auto_build: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plistPath := filepath.Join(dir, "managed.plist")
	forced := Defaults()
	forced.Library = "/mdm-library"
	forced.Home = "/mdm-home"
	forced.Crate = "/mdm-crate"
	forced.Schedule.AutoBuild = false
	data, err := MarshalManagedPlist(forced)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plistPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvManagedPlist, plistPath)
	t.Setenv("PUNNET_LIBRARY", "/from-env")
	t.Setenv("PUNNET_HOME", "")
	t.Setenv("CRATE", "")
	cfg, err := Load(Options{ConfigFile: cfgPath, Crate: "/cli-crate"})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Managed() {
		t.Fatal("expected managed config")
	}
	if cfg.Library != "/mdm-library" || cfg.Home != "/mdm-home" {
		t.Fatalf("mdm paths %#v", cfg)
	}
	if cfg.Schedule.AutoBuild {
		t.Fatal("mdm should force auto_build false")
	}
	if cfg.Crate != "/cli-crate" {
		t.Fatalf("cli crate %s", cfg.Crate)
	}
}

func TestManagedPlistRoundTrip(t *testing.T) {
	cfg := Defaults()
	cfg.Library = "/Library/Application Support/punnet/library"
	cfg.Home = "/Library/Application Support/punnet"
	cfg.Crate = "/usr/local/bin/crate"
	cfg.ConfigFile = "/Library/Application Support/punnet/config.yaml"
	cfg.ConfigDir = "/Library/Application Support/punnet/config.d"
	cfg.Server.ListenAddr = "0.0.0.0:8080"
	cfg.Server.PublicURL = "https://pkgs.example"
	cfg.Schedule.AutoBuild = false
	data, err := MarshalManagedPlist(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseManagedPlist(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Library != cfg.Library || got.Home != cfg.Home || got.Crate != cfg.Crate {
		t.Fatalf("paths %#v", got)
	}
	if got.ConfigFile != cfg.ConfigFile || got.ConfigDir != cfg.ConfigDir {
		t.Fatalf("config paths %#v", got)
	}
	if got.Server.ListenAddr != cfg.Server.ListenAddr || got.Schedule.AutoBuild {
		t.Fatalf("server/schedule %#v", got)
	}
}

func TestManagedProductsOnlyUnwrap(t *testing.T) {
	dir := t.TempDir()
	plistPath := filepath.Join(dir, "products.plist")
	xml := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Forced</key><array><dict>
<key>mcx_preference_settings</key><dict>
<key>products</key><dict>
<key>santa</key><dict>
<key>name</key><string>Santa</string>
</dict>
</dict>
</dict></dict></array>
</dict></plist>`
	if err := os.WriteFile(plistPath, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvManagedPlist, plistPath)
	products, ok, err := LoadManagedProducts()
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected managed products")
	}
	if _, exists := products["santa"]; !exists {
		t.Fatalf("products %#v", products)
	}
}

func TestForcedMCXUnwrap(t *testing.T) {
	dir := t.TempDir()
	plistPath := filepath.Join(dir, "forced.plist")
	xml := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Forced</key><array><dict>
<key>mcx_preference_settings</key><dict>
<key>library</key><string>/forced-library</string>
<key>crate</key><string>/forced-crate</string>
</dict></dict></array>
</dict></plist>`
	if err := os.WriteFile(plistPath, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvManagedPlist, plistPath)
	t.Setenv("PUNNET_LIBRARY", "")
	t.Setenv("CRATE", "")
	cfg, err := Load(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Library != "/forced-library" || cfg.Crate != "/forced-crate" {
		t.Fatalf("forced %#v", cfg)
	}
}

func TestRuntimeOverlayFromStore(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("library: /from-file\nhome: "+home+"\ncrate: /file-crate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvManagedPlist, filepath.Join(dir, "missing.plist"))
	t.Setenv("PUNNET_LIBRARY", "")
	t.Setenv("PUNNET_HOME", "")
	t.Setenv("CRATE", "")
	t.Setenv("PUNNET_CRATE", "")
	cfg, err := Load(Options{ConfigFile: cfgPath, Runtime: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Crate = "/runtime-crate"
	cfg.Schedule.AutoBuild = false
	if err := SaveRuntime(home, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(Options{ConfigFile: cfgPath, Runtime: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.Crate != "/runtime-crate" || got.Schedule.AutoBuild {
		t.Fatalf("runtime %#v", got)
	}
	plain, err := Load(Options{ConfigFile: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Crate != "/file-crate" {
		t.Fatalf("cli load should ignore runtime overlay: %#v", plain)
	}
}
