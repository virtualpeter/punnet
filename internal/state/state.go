package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Record is the last successful or failed check for one product.
type Record struct {
	Version         string    `json:"version,omitempty"`
	URL             string    `json:"url,omitempty"`
	UpstreamVersion string    `json:"upstream_version,omitempty"`
	UpstreamURL     string    `json:"upstream_url,omitempty"`
	Held            bool      `json:"held,omitempty"`
	CheckedAt       time.Time `json:"checked_at"`
	Error           string    `json:"error,omitempty"`
	BuiltVersion    string    `json:"built_version,omitempty"`
	BuiltURL        string    `json:"built_url,omitempty"`
	BuiltPath       string    `json:"built_path,omitempty"`
	BuiltAt         time.Time `json:"built_at,omitempty"`
	BuildError      string    `json:"build_error,omitempty"`
}

// AlreadyBuilt reports whether this version and URL already produced a pkg.
func (r Record) AlreadyBuilt(version, url string) bool {
	if r.BuiltVersion == "" || r.BuiltPath == "" {
		return false
	}
	if r.BuiltVersion != version || r.BuiltURL != url {
		return false
	}
	_, err := os.Stat(r.BuiltPath)
	return err == nil
}

// File is the on-disk watch state.
type File struct {
	Products map[string]Record `json:"products"`
}

func Path(home string) string {
	return filepath.Join(home, "state.json")
}

func Load(home string) (*File, error) {
	path := Path(home)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &File{Products: map[string]Record{}}, nil
		}
		return nil, err
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if f.Products == nil {
		f.Products = map[string]Record{}
	}
	return &f, nil
}

func (f *File) Save(home string) error {
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	if f.Products == nil {
		f.Products = map[string]Record{}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := Path(home) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, Path(home))
}

func (f *File) Get(id string) (Record, bool) {
	rec, ok := f.Products[id]
	return rec, ok
}

func (f *File) Put(id string, rec Record) {
	if f.Products == nil {
		f.Products = map[string]Record{}
	}
	f.Products[id] = rec
}
