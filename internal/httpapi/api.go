package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"strings"

	"punnet/internal/artifact"
	"punnet/internal/auth"
	"punnet/internal/config"
	"punnet/internal/history"
	"punnet/internal/ops"
	"punnet/internal/productlog"
	"punnet/internal/recipe"
	"punnet/internal/state"
)

var revealLocalFile = revealInFinder

func revealInFinder(path string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("opening Finder is only supported on macOS")
	}
	return exec.Command("open", "-R", path).Run()
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	products, err := s.engine().Status()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"products":        products,
		"schedule":        s.sched.Snapshot(),
		"job":             s.jobs.Current(),
		"library_managed": libraryManaged(),
	})
}

func libraryManaged() bool {
	ok, err := recipe.LibraryManaged()
	return err == nil && ok
}

func (s *Server) handleProduct(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	eng := s.engine()
	lib, err := eng.Recipes()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	found, family := ops.FindRecipe(lib, id)
	if found == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown product"})
		return
	}
	if _, err := eng.Status(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	pkgs, err := eng.Packages(found.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	st, err := state.Load(eng.Home)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	rec, _ := st.Get(found.ID)
	hist, err := history.Load(eng.Home, found.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var man *artifact.Manifest
	if rec.BuiltPath != "" {
		man, _ = artifact.Load(rec.BuiltPath)
	}
	item, _ := eng.GetLibrary(family.ID)
	logs, err := productlog.Load(eng.Home, found.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"product": ops.Product{
			ID:           found.ID,
			Name:         found.Name,
			Parent:       found.Parent,
			BundleID:     found.BundleID,
			Version:      rec.Version,
			CheckedAt:    rec.CheckedAt,
			BuiltVersion: rec.BuiltVersion,
			BuiltPath:    rec.BuiltPath,
			State:        ops.ProductState(found, rec),
			Held:         rec.Held,
			Error:        rec.Error,
			BuildError:   rec.BuildError,
			Recipe:       found,
			Record:       rec,
		},
		"family":          family,
		"library":         item,
		"manifest":        man,
		"history":         hist.LatestFirst(),
		"packages":        packageViews(pkgs),
		"logs":            logs.LatestFirst(),
		"library_managed": libraryManaged(),
	})
}

type packageView struct {
	ops.Package
	URL         string `json:"url"`
	ManifestURL string `json:"manifest_url"`
}

func packageViews(pkgs []ops.Package) []packageView {
	out := make([]packageView, 0, len(pkgs))
	for _, p := range pkgs {
		out = append(out, packageView{
			Package:     p,
			URL:         "/repo/pkgs/" + p.Name,
			ManifestURL: "/repo/pkgs/" + strings.TrimSuffix(p.Name, ".pkg") + ".json",
		})
	}
	return out
}

func (s *Server) handlePackageReveal(w http.ResponseWriter, r *http.Request) {
	sidecar := r.URL.Query().Get("sidecar") == "1"
	path, err := s.engine().PackageFile(r.PathValue("id"), r.PathValue("name"), sidecar)
	if err != nil {
		msg := err.Error()
		status := http.StatusInternalServerError
		if strings.Contains(msg, "unknown") || strings.Contains(msg, "invalid") {
			status = http.StatusNotFound
			if strings.Contains(msg, "invalid") {
				status = http.StatusBadRequest
			}
		}
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	if err := revealLocalFile(path); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}

func (s *Server) handlePackageDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	if err := s.engine().DeletePackage(id, name); err != nil {
		msg := err.Error()
		status := http.StatusInternalServerError
		if strings.Contains(msg, "unknown") || strings.Contains(msg, "invalid") {
			status = http.StatusNotFound
			if strings.Contains(msg, "invalid") {
				status = http.StatusBadRequest
			}
		}
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	rows, err := s.engine().History(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"history": rows})
}

func (s *Server) handleSchedule(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.sched.Snapshot())
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"jobs": s.jobs.List(), "current": s.jobs.Current()})
}

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.jobs.Get(r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown job"})
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleJobStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "stream unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch := s.jobs.Subscribe()
	defer s.jobs.Unsubscribe(ch)
	fmt.Fprintf(w, "event: hello\ndata: {}\n\n")
	flusher.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case job, ok := <-ch:
			if !ok {
				return
			}
			data, _ := json.Marshal(job)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}

type jobRequest struct {
	ID         string `json:"id"`
	ForceCheck bool   `json:"force_check"`
	Force      bool   `json:"force"`
}

func (s *Server) startJob(w http.ResponseWriter, kind string, req jobRequest) {
	job, err := s.enqueueJob(kind, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func decodeJob(r *http.Request) jobRequest {
	var req jobRequest
	_ = decodeJSON(io.LimitReader(r.Body, 1<<20), &req)
	return req
}

func (s *Server) handleJobCheck(w http.ResponseWriter, r *http.Request) {
	s.startJob(w, "check", decodeJob(r))
}

func (s *Server) handleJobBuild(w http.ResponseWriter, r *http.Request) {
	s.startJob(w, "build", decodeJob(r))
}

func (s *Server) handleJobInspect(w http.ResponseWriter, r *http.Request) {
	s.startJob(w, "inspect", decodeJob(r))
}

func (s *Server) handleJobPrune(w http.ResponseWriter, r *http.Request) {
	s.startJob(w, "prune", decodeJob(r))
}

func (s *Server) handleLibraryList(w http.ResponseWriter, r *http.Request) {
	items, err := s.engine().ListLibrary()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"library": items})
}

func (s *Server) handleLibraryGet(w http.ResponseWriter, r *http.Request) {
	item, err := s.engine().GetLibrary(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleLibraryAdd(w http.ResponseWriter, r *http.Request) {
	var opts ops.AddOpts
	if err := decodeJSON(io.LimitReader(r.Body, 1<<20), &opts); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	rec, err := s.engine().Add(opts)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleLibrarySet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ops.SetOpts
		Recipe    *recipe.Recipe  `json:"recipe"`
		CrateJSON json.RawMessage `json:"crate_json"`
	}
	if err := decodeJSON(io.LimitReader(r.Body, 2<<20), &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	opts := body.SetOpts
	if body.Recipe != nil {
		opts.Recipe = body.Recipe
	}
	if len(body.CrateJSON) > 0 {
		opts.CrateJSON = body.CrateJSON
	}
	rec, err := s.engine().Set(r.PathValue("id"), opts)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleLibraryDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.engine().Delete(r.PathValue("id")); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeLibraryError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, ops.ErrLibraryManaged) {
		status = http.StatusForbidden
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "q is required"})
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	hits, err := s.engine().Search(q, refresh)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
}

func (s *Server) handleHintPreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FromHint   string   `json:"from_hint"`
		ID         string   `json:"id"`
		TrackLines []string `json:"track_lines"`
	}
	if err := decodeJSON(io.LimitReader(r.Body, 1<<20), &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if strings.TrimSpace(body.FromHint) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "from_hint is required"})
		return
	}
	preview, err := s.engine().PreviewHint(body.ID, body.FromHint, body.TrackLines)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleLibraryProbe(w http.ResponseWriter, r *http.Request) {
	var opts ops.ProbeOpts
	if err := decodeJSON(io.LimitReader(r.Body, 1<<20), &opts); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	result, err := s.engine().Probe(opts)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleHintImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"`
	}
	_ = decodeJSON(io.LimitReader(r.Body, 1<<20), &body)
	if body.Source == "" {
		var first error
		counts := map[string]int{}
		for _, source := range []string{"homebrew", "installomator", "autopkg"} {
			n, err := s.engine().Import(source, "")
			if err != nil && first == nil {
				first = err
			}
			counts[source] = n
		}
		if first != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": first.Error(), "imported": counts})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"imported": counts})
		return
	}
	n, err := s.engine().Import(body.Source, "")
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": n, "source": body.Source})
}

func (s *Server) handleConfigGet(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg()
	redacted := cfg.Redacted()
	writeJSON(w, http.StatusOK, map[string]any{
		"config":           redacted,
		"github_token_set": cfg.GitHubToken != "",
		"managed":          cfg.Managed(),
		"library_managed":  libraryManaged(),
		"managed_domain":   config.ManagedPrefsDomain,
		"restart_fields":   []string{"server.listen_addr", "tls"},
		"schedule":         s.sched.Snapshot(),
	})
}

func (s *Server) handleConfigPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		config.Config
		GitHubToken *string `json:"github_token"`
	}
	if err := decodeJSON(io.LimitReader(r.Body, 1<<20), &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	s.mu.Lock()
	if s.conf.Managed() {
		s.mu.Unlock()
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "config is forced by managed preferences " + config.ManagedPrefsDomain})
		return
	}
	next := s.conf
	if body.Server.PublicURL != "" || body.Server.ListenAddr != "" {
		if body.Server.PublicURL != "" {
			next.Server.PublicURL = body.Server.PublicURL
		}
		if body.Server.ListenAddr != "" {
			next.Server.ListenAddr = body.Server.ListenAddr
		}
		next.Server.InsecureAllowWithoutAuth = body.Server.InsecureAllowWithoutAuth
	} else {
		next.Server.PublicURL = body.Server.PublicURL
		next.Server.InsecureAllowWithoutAuth = body.Server.InsecureAllowWithoutAuth
	}
	if body.Library != "" {
		next.Library = body.Library
	}
	if body.Home != "" {
		next.Home = body.Home
	}
	next.Crate = body.Crate
	if body.GitHubToken != nil {
		next.GitHubToken = *body.GitHubToken
	}
	if body.Schedule.CheckInterval != "" {
		next.Schedule.CheckInterval = body.Schedule.CheckInterval
	}
	next.Schedule.AutoBuild = body.Schedule.AutoBuild
	next.TLS = body.TLS
	if body.TLS.CertFile == "" && body.TLS.KeyFile == "" && !body.TLS.Enabled {
		next.TLS = s.conf.TLS
	}
	if err := next.Validate(); err != nil {
		s.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	restart := next.Server.ListenAddr != s.conf.Server.ListenAddr || next.TLS != s.conf.TLS
	homeChanged := next.Home != s.conf.Home
	s.conf = next
	s.mu.Unlock()
	if err := config.SaveRuntime(next.Home, next); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if homeChanged {
		if err := s.jobs.UseHome(next.Home); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.jobs.Bind(s.dispatchJob)
	}
	interval, _ := next.CheckInterval()
	s.sched.Update(interval, next.Schedule.AutoBuild)
	writeJSON(w, http.StatusOK, map[string]any{"config": next.Redacted(), "restart_required": restart})
}

type userView struct {
	Username string `json:"username"`
	Role     string `json:"role"`
	Disabled bool   `json:"disabled,omitempty"`
}

func (s *Server) handleUsersList(w http.ResponseWriter, r *http.Request) {
	users, err := auth.LoadUsers(s.cfg().Home)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var out []userView
	for _, u := range users.Users {
		out = append(out, userView{Username: u.Username, Role: u.Role, Disabled: u.Disabled})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

func (s *Server) handleUsersCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := decodeJSON(io.LimitReader(r.Body, 1<<20), &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if body.Username == "" || body.Password == "" || !auth.ValidRole(body.Role) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "username, password, and role admin|readonly are required"})
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	users, err := auth.LoadUsers(s.cfg().Home)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if _, ok := users.Get(body.Username); ok {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "user exists"})
		return
	}
	users.Upsert(auth.User{Username: body.Username, PasswordHash: hash, Role: body.Role})
	if err := users.Save(s.cfg().Home); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, userView{Username: body.Username, Role: body.Role})
}

func (s *Server) handleUsersUpdate(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	var body struct {
		Password string `json:"password"`
		Role     string `json:"role"`
		Disabled *bool  `json:"disabled"`
	}
	if err := decodeJSON(io.LimitReader(r.Body, 1<<20), &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	users, err := auth.LoadUsers(s.cfg().Home)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	u, ok := users.Get(username)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown user"})
		return
	}
	if body.Password != "" {
		hash, err := auth.HashPassword(body.Password)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		u.PasswordHash = hash
	}
	if body.Role != "" {
		if !auth.ValidRole(body.Role) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "role must be admin or readonly"})
			return
		}
		u.Role = body.Role
	}
	if body.Disabled != nil {
		u.Disabled = *body.Disabled
	}
	users.Upsert(u)
	if err := users.Save(s.cfg().Home); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, userView{Username: u.Username, Role: u.Role, Disabled: u.Disabled})
}

func (s *Server) handleUsersDelete(w http.ResponseWriter, r *http.Request) {
	users, err := auth.LoadUsers(s.cfg().Home)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if !users.Delete(r.PathValue("username")) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown user"})
		return
	}
	if err := users.Save(s.cfg().Home); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
