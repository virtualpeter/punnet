package httpapi

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"punnet/internal/artifact"
	"punnet/internal/ops"
	"punnet/internal/recipe"
	"punnet/internal/state"
)

type catalogItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version,omitempty"`
	Size     int64  `json:"size,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
	Origin   string `json:"origin,omitempty"`
	Signed   string `json:"signed,omitempty"`
	Latest   string `json:"latest_pkg"`
	LatestJS string `json:"latest_json"`
	Pkg      string `json:"pkg,omitempty"`
	Manifest string `json:"manifest,omitempty"`
}

type catalog struct {
	Packages []catalogItem `json:"packages"`
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	items, err := s.catalogItems()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=0, must-revalidate")
	writeJSON(w, http.StatusOK, catalog{Packages: items})
}

func (s *Server) catalogItems() ([]catalogItem, error) {
	products, err := s.engine().Status()
	if err != nil {
		return nil, err
	}
	base := s.cfg().PublicBase()
	var out []catalogItem
	for _, p := range products {
		item := catalogItem{
			ID:       p.ID,
			Name:     p.Name,
			Version:  p.BuiltVersion,
			Latest:   base + "/repo/" + p.ID + "/latest.pkg",
			LatestJS: base + "/repo/" + p.ID + "/latest.json",
		}
		if p.BuiltPath != "" {
			if man, err := artifact.Load(p.BuiltPath); err == nil {
				item.Size = man.Size
				item.SHA256 = man.SHA256
				item.Origin = man.Origin
				item.Signed = ops.SignedLabel(man.Inspect)
				name := filepath.Base(p.BuiltPath)
				item.Pkg = base + "/repo/pkgs/" + name
				item.Manifest = base + "/repo/pkgs/" + strings.TrimSuffix(name, ".pkg") + ".json"
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Server) handleRepoPkg(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := r.PathValue("name")
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	if !strings.HasSuffix(name, ".pkg") && !strings.HasSuffix(name, ".json") {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(name, ".") || strings.Contains(name, ".building.") || strings.Contains(name, ".tmp.") {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(s.engine().PkgDir(), name)
	immutable := true
	s.serveRepoFile(w, r, path, name, immutable)
}

func (s *Server) handleLatest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := r.PathValue("id")
	kind := r.PathValue("kind")
	if id == "" || (kind != "latest.pkg" && kind != "latest.json") {
		http.NotFound(w, r)
		return
	}
	path, name, err := s.latestPath(id, kind == "latest.json")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.serveRepoFile(w, r, path, name, false)
}

func (s *Server) latestPath(id string, sidecar bool) (string, string, error) {
	st, err := state.Load(s.engine().Home)
	if err != nil {
		return "", "", err
	}
	rec, ok := st.Get(id)
	if !ok || rec.BuiltPath == "" {
		lib, err := recipe.LoadLibrary(s.engine().Library)
		if err != nil {
			return "", "", err
		}
		found, _ := ops.FindRecipe(lib, id)
		if found == nil {
			return "", "", fmt.Errorf("unknown product")
		}
		rec, _ = st.Get(found.ID)
	}
	if rec.BuiltPath == "" {
		return "", "", fmt.Errorf("no pkg")
	}
	if _, err := os.Stat(rec.BuiltPath); err != nil {
		return "", "", err
	}
	path := rec.BuiltPath
	name := filepath.Base(path)
	if sidecar {
		path = artifact.SidecarPath(path)
		name = strings.TrimSuffix(name, ".pkg") + ".json"
	}
	return path, name, nil
}

func (s *Server) serveRepoFile(w http.ResponseWriter, r *http.Request, path, name string, immutable bool) {
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	etag := fileETag(path)
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	w.Header().Set("Accept-Ranges", "bytes")
	if immutable {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=0, must-revalidate")
	}
	if strings.HasSuffix(name, ".json") {
		w.Header().Set("Content-Type", "application/json")
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func fileETag(path string) string {
	pkg := path
	if strings.HasSuffix(path, ".json") {
		pkg = strings.TrimSuffix(path, ".json") + ".pkg"
	}
	if man, err := artifact.Load(pkg); err == nil && man.SHA256 != "" {
		return `"` + man.SHA256 + `"`
	}
	sum, _, err := artifact.HashFile(path)
	if err != nil {
		return ""
	}
	return `"` + sum + `"`
}
