package recipe

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Save writes recipe.json into library/<id>/.
func (r *Recipe) Save(library string) error {
	if err := r.Validate(); err != nil {
		return err
	}
	dir := filepath.Join(library, r.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	r.Dir = dir
	return writeJSON(filepath.Join(dir, "recipe.json"), r)
}

// WriteCrateJSON writes crate.json beside the recipe.
func WriteCrateJSON(dir string, manifest any) error {
	return writeJSON(filepath.Join(dir, "crate.json"), manifest)
}

// PassthroughManifest copies a vendor pkg, or a dmg that contains one.
func PassthroughManifest(packageID string) map[string]any {
	return map[string]any{
		"$comment": "Vendor pkg, or a disk image that contains one. crate copies the installer through.",
		packageID: map[string]any{
			"app": "{url}",
		},
	}
}

// AppManifest rebuilds a component pkg from an app inside the downloaded archive.
func AppManifest(packageID, appName string) map[string]any {
	src := "{url}"
	if appName != "" {
		src = "{url}:" + appName
	}
	return map[string]any{
		"$comment": "Rebuild a component pkg from the app in the downloaded archive.",
		packageID: map[string]any{
			"app": map[string]any{
				"src":  src,
				"dest": "/Applications",
			},
		},
	}
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Exists reports whether library/<id>/recipe.json is already present.
func Exists(library, id string) bool {
	_, err := os.Stat(filepath.Join(library, id, "recipe.json"))
	return err == nil
}
