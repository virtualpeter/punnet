package httpapi

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"punnet/internal/artifact"
	"punnet/internal/auth"
	"punnet/internal/config"
	"punnet/internal/fetch"
	"punnet/internal/jobs"
	"punnet/internal/ops"
	"punnet/internal/recipe"
	"punnet/internal/schedule"
)

type Server struct {
	mu      sync.RWMutex
	conf    config.Config
	auth    *auth.Service
	jobs    *jobs.Runner
	sched   *schedule.Scheduler
	version string
	log     *slog.Logger
	http    *http.Server
}

func New(cfg config.Config, version string, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}
	ttl, err := cfg.TokenTTL()
	if err != nil {
		return nil, err
	}
	var svc *auth.Service
	if cfg.Auth.Enabled {
		key := cfg.Auth.SigningKey
		if key == "" && cfg.Home != "" {
			key, err = auth.LoadOrCreateSigningKey(cfg.Home)
			if err != nil {
				return nil, err
			}
			cfg.Auth.SigningKey = key
		}
		svc, err = auth.NewService(key, ttl)
		if err != nil {
			return nil, err
		}
	}
	runner, err := jobs.Open(cfg.Home)
	if err != nil {
		return nil, err
	}
	s := &Server{
		conf:    cfg,
		auth:    svc,
		jobs:    runner,
		version: version,
		log:     logger,
	}
	interval, err := cfg.CheckInterval()
	if err != nil {
		return nil, err
	}
	s.sched = schedule.New(interval, cfg.Schedule.AutoBuild, s.runScheduled)
	runner.Bind(s.dispatchJob)
	return s, nil
}

func (s *Server) cfg() config.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conf
}

func (s *Server) engine() *ops.Engine {
	cfg := s.cfg()
	e := ops.New(cfg.Library, cfg.Home)
	e.Crate = cfg.Crate
	client := fetch.New()
	if cfg.GitHubToken != "" {
		client.GitHubTok = cfg.GitHubToken
	}
	e.Client = client
	return e
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ui/", http.StatusFound)
	})
	mux.HandleFunc("GET /repo/catalog.json", s.handleCatalog)
	mux.HandleFunc("HEAD /repo/catalog.json", s.handleCatalog)
	mux.HandleFunc("/repo/pkgs/{name}", s.handleRepoPkg)
	mux.HandleFunc("/repo/{id}/{kind}", s.handleLatest)

	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/me", s.handleMe)

	mux.HandleFunc("GET /api/status", s.authAPI(s.handleStatus))
	mux.HandleFunc("GET /api/products/{id}", s.authAPI(s.handleProduct))
	mux.HandleFunc("POST /api/products/{id}/packages/{name}/reveal", s.authAPI(s.handlePackageReveal))
	mux.HandleFunc("DELETE /api/products/{id}/packages/{name}", s.adminAPI(s.handlePackageDelete))
	mux.HandleFunc("GET /api/products/{id}/history", s.authAPI(s.handleHistory))
	mux.HandleFunc("GET /api/schedule", s.authAPI(s.handleSchedule))
	mux.HandleFunc("GET /api/jobs", s.authAPI(s.handleJobs))
	mux.HandleFunc("GET /api/jobs/stream", s.authAPI(s.handleJobStream))
	mux.HandleFunc("GET /api/jobs/{id}", s.authAPI(s.handleJob))
	mux.HandleFunc("POST /api/jobs/check", s.adminAPI(s.handleJobCheck))
	mux.HandleFunc("POST /api/jobs/build", s.adminAPI(s.handleJobBuild))
	mux.HandleFunc("POST /api/jobs/inspect", s.adminAPI(s.handleJobInspect))
	mux.HandleFunc("POST /api/jobs/prune", s.adminAPI(s.handleJobPrune))

	mux.HandleFunc("GET /api/library", s.authAPI(s.handleLibraryList))
	mux.HandleFunc("GET /api/library/{id}", s.authAPI(s.handleLibraryGet))
	mux.HandleFunc("POST /api/library", s.adminAPI(s.handleLibraryAdd))
	mux.HandleFunc("PUT /api/library/{id}", s.adminAPI(s.handleLibrarySet))
	mux.HandleFunc("DELETE /api/library/{id}", s.adminAPI(s.handleLibraryDelete))
	mux.HandleFunc("GET /api/search", s.authAPI(s.handleSearch))
	mux.HandleFunc("POST /api/hints/preview", s.adminAPI(s.handleHintPreview))
	mux.HandleFunc("POST /api/hints/import", s.adminAPI(s.handleHintImport))
	mux.HandleFunc("POST /api/library/probe", s.adminAPI(s.handleLibraryProbe))

	mux.HandleFunc("GET /api/config", s.authAPI(s.handleConfigGet))
	mux.HandleFunc("PUT /api/config", s.adminAPI(s.handleConfigPut))
	mux.HandleFunc("GET /api/users", s.adminAPI(s.handleUsersList))
	mux.HandleFunc("POST /api/users", s.adminAPI(s.handleUsersCreate))
	mux.HandleFunc("PUT /api/users/{username}", s.adminAPI(s.handleUsersUpdate))
	mux.HandleFunc("DELETE /api/users/{username}", s.adminAPI(s.handleUsersDelete))

	mux.HandleFunc("/ui/", s.handleUI)
	mux.HandleFunc("/ui", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ui/", http.StatusFound)
	})
	mux.HandleFunc("GET /favicon.ico", s.serveIcon)

	return withGzip(mux)
}

func (s *Server) HTTPServer() *http.Server {
	return s.http
}

func (s *Server) Start() error {
	cfg := s.cfg()
	s.sched.Start()
	s.http = &http.Server{
		Addr:              cfg.Server.ListenAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	s.log.Info("listening", "addr", cfg.Server.ListenAddr, "tls", cfg.TLS.Enabled)
	if cfg.TLS.Enabled {
		return s.http.ListenAndServeTLS(cfg.TLS.CertFile, cfg.TLS.KeyFile)
	}
	return s.http.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.sched.Stop()
	if s.http == nil {
		return nil
	}
	return s.http.Shutdown(ctx)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": s.version})
}

func (s *Server) claimsFromRequest(r *http.Request) (auth.Claims, bool) {
	if s.auth == nil {
		return auth.Claims{Username: "anonymous", Role: auth.RoleAdmin}, true
	}
	token := ""
	if h := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(h), "bearer ") {
		token = strings.TrimSpace(h[7:])
	}
	if token == "" {
		if c, err := r.Cookie(auth.CookieName); err == nil {
			token = c.Value
		}
	}
	if token == "" {
		return auth.Claims{}, false
	}
	claims, err := s.auth.Parse(token)
	if err != nil {
		return auth.Claims{}, false
	}
	users, err := auth.LoadUsers(s.cfg().Home)
	if err != nil {
		return auth.Claims{}, false
	}
	u, ok := users.Get(claims.Username)
	if !ok || u.Disabled || u.Role != claims.Role {
		return auth.Claims{}, false
	}
	return claims, true
}

func (s *Server) authAPI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.auth == nil {
			next(w, r)
			return
		}
		if _, ok := s.claimsFromRequest(r); !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	}
}

func (s *Server) adminAPI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.auth == nil {
			next(w, r)
			return
		}
		claims, ok := s.claimsFromRequest(r)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		if !claims.IsAdmin() {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin required"})
			return
		}
		next(w, r)
	}
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, exp time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    token,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cfg().TLS.Enabled,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

var dummyHash []byte

func init() {
	h, err := auth.HashPassword("punnet-dummy-password")
	if err != nil {
		panic(err)
	}
	dummyHash = []byte(h)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "auth disabled"})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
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
	u, ok := users.Get(body.Username)
	hash := dummyHash
	if ok {
		hash = []byte(u.PasswordHash)
	}
	if !auth.CheckPassword(string(hash), body.Password) || !ok || u.Disabled {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}
	token, exp, err := s.auth.Mint(u.Username, u.Role)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.setSessionCookie(w, token, exp)
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_at":   exp,
		"username":     u.Username,
		"role":         u.Role,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeJSON(w, http.StatusOK, map[string]any{"username": "anonymous", "role": auth.RoleAdmin, "auth": false})
		return
	}
	claims, ok := s.claimsFromRequest(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"username": claims.Username, "role": claims.Role, "auth": true})
}

func (s *Server) runScheduled() error {
	job, err := s.enqueueJob("check", jobRequest{})
	if err != nil {
		return err
	}
	done, ok := s.jobs.Wait(job.ID)
	if !ok {
		return fmt.Errorf("scheduled check disappeared")
	}
	if done.Status == jobs.StatusError {
		return fmt.Errorf("%s", done.Error)
	}
	if !s.sched.AutoBuild() {
		return nil
	}
	build, err := s.enqueueJob("build", jobRequest{})
	if err != nil {
		return err
	}
	built, ok := s.jobs.Wait(build.ID)
	if !ok {
		return fmt.Errorf("scheduled build disappeared")
	}
	if built.Status == jobs.StatusError {
		return fmt.Errorf("%s", built.Error)
	}
	return nil
}

func (s *Server) dispatchJob(job jobs.Job) (string, func(log func(string)) error, error) {
	lane := job.Lane
	if job.Kind == "build" {
		lane = s.buildLane(job.Product)
	}
	if lane == "" {
		lane = jobs.LaneIO
	}
	return lane, func(log func(string)) error {
		return s.runLeaf(job, log)
	}, nil
}

func (s *Server) enqueueJob(kind string, req jobRequest) (jobs.Job, error) {
	products, err := s.jobProducts(kind, req.ID)
	if err != nil {
		return jobs.Job{}, err
	}
	if len(products) == 0 {
		return jobs.Job{}, fmt.Errorf("no products to %s", kind)
	}
	if req.ID != "" && len(products) == 1 && products[0].ID == req.ID {
		return s.jobs.Enqueue(jobs.Request{
			Kind:       kind,
			Product:    products[0].ID,
			Lane:       s.laneFor(kind, products[0]),
			Force:      req.Force,
			ForceCheck: req.ForceCheck,
			Fn: func(log func(string)) error {
				return s.runLeaf(jobs.Job{Kind: kind, Product: products[0].ID, Force: req.Force, ForceCheck: req.ForceCheck}, log)
			},
		})
	}
	children := make([]jobs.Leaf, 0, len(products))
	for _, product := range products {
		p := product
		children = append(children, jobs.Leaf{
			Product: p.ID,
			Lane:    s.laneFor(kind, p),
			Fn: func(log func(string)) error {
				return s.runLeaf(jobs.Job{Kind: kind, Product: p.ID, Force: req.Force, ForceCheck: req.ForceCheck}, log)
			},
		})
	}
	return s.jobs.Enqueue(jobs.Request{
		Kind:       kind,
		Product:    req.ID,
		Force:      req.Force,
		ForceCheck: req.ForceCheck,
		Children:   children,
	})
}

func (s *Server) jobProducts(kind, id string) ([]*recipe.Recipe, error) {
	products, err := s.engine().JobProducts(id)
	if err != nil {
		return nil, err
	}
	if kind != "check" && kind != "build" {
		return products, nil
	}
	var out []*recipe.Recipe
	for _, r := range products {
		if r.Check.Kind == "" {
			if id != "" {
				return nil, fmt.Errorf("%s has no version check", r.ID)
			}
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Server) laneFor(kind string, r *recipe.Recipe) string {
	if kind == "build" && artifact.Origin(r) == artifact.OriginRebuilt {
		return jobs.LaneRebuild
	}
	return jobs.LaneIO
}

func (s *Server) buildLane(id string) string {
	products, err := s.engine().JobProducts(id)
	if err != nil || len(products) == 0 {
		return jobs.LaneIO
	}
	return s.laneFor("build", products[0])
}

func (s *Server) runLeaf(job jobs.Job, log func(string)) error {
	eng := s.engine()
	eng.Log = jobs.LogWriter(log)
	switch job.Kind {
	case "check":
		_, err := eng.CheckProduct(job.Product)
		return err
	case "build":
		_, err := eng.BuildProduct(ops.BuildOpts{ID: job.Product, ForceCheck: job.ForceCheck, Force: job.Force})
		return err
	case "inspect":
		_, err := eng.InspectProduct(job.Product)
		return err
	case "prune":
		_, err := eng.PruneProduct(job.Product)
		return err
	default:
		return fmt.Errorf("unknown job kind %q", job.Kind)
	}
}
