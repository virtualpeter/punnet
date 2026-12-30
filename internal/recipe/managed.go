package recipe

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"punnet/internal/config"
)

// LibraryManaged reports whether MDM products replace the on-disk library.
func LibraryManaged() (bool, error) {
	_, ok, err := config.LoadManagedProducts()
	return ok, err
}

// ActiveRoot is the library directory to read. When MDM products are present,
// they are written under the home library cache.
func ActiveRoot(library, home string) (string, error) {
	products, managed, err := config.LoadManagedProducts()
	if err != nil {
		return "", err
	}
	if !managed {
		return library, nil
	}
	root := libraryCache(home, library)
	if err := MaterializeManaged(root, products); err != nil {
		return "", err
	}
	return root, nil
}

// LoadActive reads MDM products when present, otherwise the library directory.
func LoadActive(library, home string) ([]*Recipe, error) {
	root, err := ActiveRoot(library, home)
	if err != nil {
		return nil, err
	}
	return LoadLibrary(root)
}

func libraryCache(home, library string) string {
	if home != "" {
		return filepath.Join(home, "library")
	}
	return library
}

// MaterializeManaged writes MDM products as library/<id>/recipe.json and crate.json.
func MaterializeManaged(root string, products map[string]any) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	keep := map[string]bool{}
	for id, raw := range products {
		if !idPattern.MatchString(id) {
			return fmt.Errorf("managed product id %q must be lowercase kebab-case", id)
		}
		item, ok := asStringMap(raw)
		if !ok {
			return fmt.Errorf("managed product %s must be a dictionary", id)
		}
		if err := writeManagedProduct(root, id, item); err != nil {
			return err
		}
		keep[id] = true
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || keep[e.Name()] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func writeManagedProduct(root, id string, item map[string]any) error {
	recipeMap := map[string]any{}
	var crate any
	hasCrate := false
	for k, v := range item {
		if k == "crate" {
			crate = v
			hasCrate = true
			continue
		}
		recipeMap[k] = v
	}
	recipeMap["id"] = id
	data, err := json.Marshal(recipeMap)
	if err != nil {
		return fmt.Errorf("managed product %s: %w", id, err)
	}
	var r Recipe
	if err := json.Unmarshal(data, &r); err != nil {
		return fmt.Errorf("managed product %s: %w", id, err)
	}
	r.ID = id
	if err := r.Validate(); err != nil {
		return fmt.Errorf("managed product %s: %w", id, err)
	}
	if err := r.Save(root); err != nil {
		return err
	}
	if !hasCrate {
		return fmt.Errorf("managed product %s needs crate", id)
	}
	crateMap, ok := asStringMap(crate)
	if !ok {
		return fmt.Errorf("managed product %s crate must be a dictionary", id)
	}
	return WriteCrateJSON(r.Dir, crateMap)
}

// ProductsFromLibrary encodes the current library as an MDM products dictionary.
func ProductsFromLibrary(library, home string) (map[string]any, error) {
	lib, err := LoadActive(library, home)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	out := make(map[string]any, len(lib))
	for _, r := range lib {
		item, err := recipeMap(r)
		if err != nil {
			return nil, err
		}
		delete(item, "id")
		if data, err := os.ReadFile(r.CratePath()); err == nil {
			var crate any
			if err := json.Unmarshal(data, &crate); err != nil {
				return nil, fmt.Errorf("%s: %w", r.CratePath(), err)
			}
			item["crate"] = crate
		}
		out[r.ID] = item
	}
	return out, nil
}

func recipeMap(r *Recipe) (map[string]any, error) {
	data, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	var item map[string]any
	if err := json.Unmarshal(data, &item); err != nil {
		return nil, err
	}
	if item == nil {
		item = map[string]any{}
	}
	return item, nil
}

func asStringMap(v any) (map[string]any, bool) {
	switch m := v.(type) {
	case map[string]any:
		return m, true
	case map[any]any:
		out := make(map[string]any, len(m))
		for k, val := range m {
			out[fmt.Sprint(k)] = val
		}
		return out, true
	default:
		return nil, false
	}
}
