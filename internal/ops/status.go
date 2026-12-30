package ops

import (
	"os"
	"time"

	"punnet/internal/recipe"
	"punnet/internal/state"
)

// Product is one expanded library app and its watch state.
type Product struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Parent       string         `json:"parent,omitempty"`
	BundleID     string         `json:"bundle_id,omitempty"`
	Version      string         `json:"version,omitempty"`
	CheckedAt    time.Time      `json:"checked_at,omitzero"`
	BuiltVersion string         `json:"built_version,omitempty"`
	BuiltPath    string         `json:"built_path,omitempty"`
	State        string         `json:"state"`
	Held         bool           `json:"held,omitempty"`
	Error        string         `json:"error,omitempty"`
	BuildError   string         `json:"build_error,omitempty"`
	Recipe       *recipe.Recipe `json:"recipe,omitempty"`
	Record       state.Record   `json:"record"`
}

func ProductState(r *recipe.Recipe, rec state.Record) string {
	if rec.BuildError != "" {
		return "build error"
	}
	if rec.Error != "" {
		return "check error"
	}
	if r.Check.Kind == "" {
		return "needs check"
	}
	if rec.Version == "" {
		if rec.Held {
			return "held"
		}
		return "unchecked"
	}
	if rec.Held {
		return "held"
	}
	if rec.BuiltVersion == rec.Version && rec.BuiltPath != "" {
		return "built"
	}
	return "ready"
}

func (e *Engine) Status() ([]Product, error) {
	lib, err := e.loadLibrary()
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if err := e.withLock(func() error {
		return e.BackfillLibrary(lib, e.PkgDir())
	}); err != nil {
		return nil, err
	}
	st, err := state.Load(e.Home)
	if err != nil {
		return nil, err
	}
	var out []Product
	for _, r := range recipe.ExpandAll(lib) {
		rec, _ := st.Get(r.ID)
		out = append(out, Product{
			ID:           r.ID,
			Name:         r.Name,
			Parent:       r.Parent,
			BundleID:     r.BundleID,
			Version:      rec.Version,
			CheckedAt:    rec.CheckedAt,
			BuiltVersion: rec.BuiltVersion,
			BuiltPath:    rec.BuiltPath,
			State:        ProductState(r, rec),
			Held:         rec.Held,
			Error:        rec.Error,
			BuildError:   rec.BuildError,
			Recipe:       r,
			Record:       rec,
		})
	}
	return out, nil
}

func FindRecipe(lib []*recipe.Recipe, id string) (found, family *recipe.Recipe) {
	for _, r := range lib {
		if r.ID == id {
			return r, r
		}
		for _, inst := range r.Expand() {
			if inst.ID == id {
				return inst, r
			}
		}
	}
	return nil, nil
}
