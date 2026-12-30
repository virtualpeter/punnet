package build

import (
	"fmt"
	"io"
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
	return FindCrateAt("")
}

// FindCrateAt locates crate from an explicit path, then CRATE, then PATH.
func FindCrateAt(path string) (string, error) {
	if path != "" {
		if err := executable(path); err != nil {
			return "", fmt.Errorf("crate %s: %w", path, err)
		}
		return path, nil
	}
	if v := os.Getenv("CRATE"); v != "" {
		if err := executable(v); err != nil {
			return "", fmt.Errorf("CRATE=%s: %w", v, err)
		}
		return v, nil
	}
	found, err := exec.LookPath("crate")
	if err == nil {
		return found, nil
	}
	for _, cand := range []string{"/usr/local/bin/crate", "/opt/homebrew/bin/crate", "/usr/bin/crate"} {
		if executable(cand) == nil {
			return cand, nil
		}
	}
	return "", fmt.Errorf("crate not found; set crate in config, pass --crate, set CRATE, or put crate on PATH")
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

// OutputName is {bundle-id}-{version}.pkg, or {id}-{version}.pkg when a recipe has no bundle ID.
func OutputName(r *recipe.Recipe, version string) string {
	stem := r.ID
	if r.BundleID != "" {
		stem = r.BundleID
	}
	return stem + "-" + version + ".pkg"
}

// Run renders crate.json and invokes crate build.
func Run(crateBin string, r *recipe.Recipe, version, url, outDir string) (Result, error) {
	return RunLog(crateBin, r, version, url, outDir, nil)
}

// RunLog is Run with crate stdout/stderr copied to log. A nil log uses the process streams.
// The PKG is written to a temporary name and renamed into place.
func RunLog(crateBin string, r *recipe.Recipe, version, url, outDir string, log io.Writer) (Result, error) {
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
	name := OutputName(r, version)
	final := filepath.Join(outDir, name)
	stagingDir := filepath.Join(outDir, ".building")
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return Result{}, err
	}
	staging := filepath.Join(stagingDir, name)
	_ = os.Remove(staging)
	cmd := exec.Command(crateBin, "build", "--config", config, "--output", staging)
	if log == nil {
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
	} else {
		cmd.Stdout = log
		cmd.Stderr = log
	}
	if r.Dir != "" {
		cmd.Dir = r.Dir
	}
	if err := cmd.Run(); err != nil {
		_ = os.Remove(staging)
		_ = os.Remove(filepath.Join(stagingDir, strings.TrimSuffix(name, ".pkg")+".json"))
		return Result{}, fmt.Errorf("%s: crate build: %w", r.ID, err)
	}
	if _, err := os.Stat(staging); err != nil {
		return Result{}, fmt.Errorf("%s: crate did not write %s", r.ID, staging)
	}
	if err := os.Rename(staging, final); err != nil {
		_ = os.Remove(staging)
		return Result{}, err
	}
	return Result{Path: final, Version: version, URL: url}, nil
}

// HasUnresolved reports leftover template markers after rendering.
func HasUnresolved(manifest []byte) bool {
	s := string(manifest)
	return strings.Contains(s, "{url}") || strings.Contains(s, "{version}") || strings.Contains(s, "{line}")
}
