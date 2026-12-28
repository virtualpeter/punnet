package build

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"punnet/internal/recipe"
)

// Result is one successful crate build.
type Result struct {
	Path    string
	Version string
	URL     string
}

// FindCrate locates the crate binary from CRATE, then PATH.
func FindCrate() (string, error) {
	if v := os.Getenv("CRATE"); v != "" {
		if err := executable(v); err != nil {
			return "", fmt.Errorf("CRATE=%s: %w", v, err)
		}
		return v, nil
	}
	path, err := exec.LookPath("crate")
	if err != nil {
		return "", fmt.Errorf("crate not found; set CRATE or put crate on PATH")
	}
	return path, nil
}

func executable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("is a directory")
	}
	return nil
}

// OutputName is the Jamf-friendly pkg filename for a product build.
func OutputName(id, version string) string {
	return id + "-" + version + ".pkg"
}

// Run renders crate.json and invokes crate build.
func Run(crateBin string, r *recipe.Recipe, version, url, outDir string) (Result, error) {
	if version == "" {
		return Result{}, fmt.Errorf("%s: missing version", r.ID)
	}
	if url == "" {
		return Result{}, fmt.Errorf("%s: missing download URL", r.ID)
	}
	manifest, err := r.LoadCrateJSON(version, url)
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", r.ID, err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return Result{}, err
	}
	tmp, err := os.MkdirTemp("", "punnet-build-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmp)
	config := filepath.Join(tmp, "crate.json")
	if err := os.WriteFile(config, manifest, 0o644); err != nil {
		return Result{}, err
	}
	out := filepath.Join(outDir, OutputName(r.ID, version))
	cmd := exec.Command(crateBin, "build", "--config", config, "--output", out)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if r.Dir != "" {
		cmd.Dir = r.Dir
	}
	if err := cmd.Run(); err != nil {
		return Result{}, fmt.Errorf("%s: crate build: %w", r.ID, err)
	}
	if _, err := os.Stat(out); err != nil {
		return Result{}, fmt.Errorf("%s: crate did not write %s", r.ID, out)
	}
	return Result{Path: out, Version: version, URL: url}, nil
}

// HasUnresolved reports leftover template markers after rendering.
func HasUnresolved(manifest []byte) bool {
	s := string(manifest)
	return strings.Contains(s, "{url}") || strings.Contains(s, "{version}") || strings.Contains(s, "{line}")
}
