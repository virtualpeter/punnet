package build

import (
	"os"
	"path/filepath"
	"testing"

	"punnet/internal/recipe"
)

func TestFindCrateFromEnv(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "crate")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CRATE", bin)
	got, err := FindCrate()
	if err != nil {
		t.Fatal(err)
	}
	if got != bin {
		t.Fatalf("got %s want %s", got, bin)
	}
}

func TestOutputName(t *testing.T) {
	if got := OutputName(&recipe.Recipe{ID: "claude"}, "20.3155.1"); got != "claude-20.3155.1.pkg" {
		t.Fatalf("got %s", got)
	}
	if got := OutputName(&recipe.Recipe{ID: "claude", BundleID: "com.anthropic.claudefordesktop"}, "20.3155.1"); got != "com.anthropic.claudefordesktop-20.3155.1.pkg" {
		t.Fatalf("bundle name %s", got)
	}
}

func TestRunWithFakeCrate(t *testing.T) {
	dir := t.TempDir()
	product := filepath.Join(dir, "demo")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(product, "crate.json"), []byte(`{"com.example.demo":{"app":"{url}"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	crate := filepath.Join(dir, "crate")
	script := `#!/bin/sh
out=""
config=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) out="$2"; shift 2 ;;
    --config) config="$2"; shift 2 ;;
    *) shift ;;
  esac
done
if [ -z "$out" ] || [ -z "$config" ]; then
  echo "missing args" >&2
  exit 1
fi
if ! grep -q "https://example.com/demo.pkg" "$config"; then
  echo "url not rendered" >&2
  exit 1
fi
case "$out" in
  *.pkg) ;;
  *) out="$out.pkg" ;;
esac
printf 'pkg' > "$out"
`
	if err := os.WriteFile(crate, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &recipe.Recipe{ID: "demo", BundleID: "com.example.demo", Dir: product}
	outDir := filepath.Join(dir, "pkgs")
	res, err := Run(crate, r, "1.2.3", "https://example.com/demo.pkg", outDir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != filepath.Join(outDir, "com.example.demo-1.2.3.pkg") {
		t.Fatalf("path %s", res.Path)
	}
	data, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "pkg" {
		t.Fatalf("pkg contents %q", data)
	}
	if _, err := os.Stat(filepath.Join(outDir, ".building", "com.example.demo-1.2.3.pkg")); !os.IsNotExist(err) {
		t.Fatal("staging pkg should be renamed away")
	}
	ents, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range ents {
		if ent.Name() == ".building" {
			continue
		}
		if ent.Name() != "com.example.demo-1.2.3.pkg" {
			t.Fatalf("unexpected output %s", ent.Name())
		}
	}
}
