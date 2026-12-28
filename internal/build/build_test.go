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
	if got := OutputName("claude", "20.3155.1"); got != "claude-20.3155.1.pkg" {
		t.Fatalf("got %s", got)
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
printf 'pkg' > "$out"
`
	if err := os.WriteFile(crate, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &recipe.Recipe{ID: "demo", Dir: product}
	outDir := filepath.Join(dir, "pkgs")
	res, err := Run(crate, r, "1.2.3", "https://example.com/demo.pkg", outDir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != filepath.Join(outDir, "demo-1.2.3.pkg") {
		t.Fatalf("path %s", res.Path)
	}
	data, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "pkg" {
		t.Fatalf("pkg contents %q", data)
	}
}
