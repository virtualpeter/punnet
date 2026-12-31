package httpapi

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"punnet/internal/artifact"
	"punnet/internal/auth"
	"punnet/internal/config"
	"punnet/internal/hints"
	"punnet/internal/productlog"
	"punnet/internal/state"
	"punnet/internal/store"
)

func testServer(t *testing.T, authOn bool) (*Server, string, string) {
	t.Helper()
	home := t.TempDir()
	lib := t.TempDir()
	product := filepath.Join(lib, "demo")
	if err := os.Mkdir(product, 0o755); err != nil {
		t.Fatal(err)
	}
	recipeJSON := `{"id":"demo","name":"Demo","check":{"kind":"json","url":"https://example.com","version":"v"}}`
	if err := os.WriteFile(filepath.Join(product, "recipe.json"), []byte(recipeJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(product, "crate.json"), []byte(`{"com.example.demo":{"app":"{url}"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(home, "pkgs")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(pkgDir, "demo-1.2.3.pkg")
	payload := bytes.Repeat([]byte("PKGDATA-"), 64)
	if err := os.WriteFile(pkg, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	sum, size, err := artifact.HashFile(pkg)
	if err != nil {
		t.Fatal(err)
	}
	man := &artifact.Manifest{ID: "demo", Version: "1.2.3", Pkg: pkg, Origin: "vendor", SHA256: sum, Size: size}
	if err := man.Save(); err != nil {
		t.Fatal(err)
	}
	st := &state.File{Products: map[string]state.Record{
		"demo": {Version: "1.2.3", BuiltVersion: "1.2.3", BuiltPath: pkg},
	}}
	if err := st.Save(home); err != nil {
		t.Fatal(err)
	}
	if authOn {
		hash, err := auth.HashPassword("secret")
		if err != nil {
			t.Fatal(err)
		}
		users := &auth.File{}
		users.Upsert(auth.User{Username: "admin", PasswordHash: hash, Role: auth.RoleAdmin})
		ro, _ := auth.HashPassword("reader")
		users.Upsert(auth.User{Username: "reader", PasswordHash: ro, Role: auth.RoleReadonly})
		if err := users.Save(home); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Defaults()
	cfg.Library = lib
	cfg.Home = home
	cfg.Auth.Enabled = authOn
	cfg.Auth.SigningKey = "0123456789abcdef0123456789abcdef"
	cfg.Server.ListenAddr = "127.0.0.1:0"
	srv, err := New(cfg, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	return srv, home, string(payload)
}

func TestHealthAndPublicRepo(t *testing.T) {
	srv, _, payload := testServer(t, true)
	h := srv.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != 200 {
		t.Fatalf("health %d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/repo/catalog.json", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("catalog %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip catalog, headers %v", rec.Header())
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(zr)
	if !strings.Contains(string(body), `"demo"`) {
		t.Fatalf("catalog body %s", body)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/repo/pkgs/demo-1.2.3.pkg", nil))
	if rec.Code != 200 {
		t.Fatalf("pkg %d", rec.Code)
	}
	if rec.Header().Get("ETag") == "" || rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("missing etag/ranges: %v", rec.Header())
	}
	if rec.Header().Get("Content-Encoding") == "gzip" {
		t.Fatal("pkg must not be gzipped")
	}
	etag := rec.Header().Get("ETag")

	req = httptest.NewRequest(http.MethodGet, "/repo/pkgs/demo-1.2.3.pkg", nil)
	req.Header.Set("Range", "bytes=0-6")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("range status %d", rec.Code)
	}
	if rec.Body.String() != payload[:7] {
		t.Fatalf("range body %q", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/repo/demo/latest.pkg", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("if-none-match %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/repo/pkgs/demo-1.2.3.pkg", nil))
	if rec.Code != 200 {
		t.Fatalf("head %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/repo/demo/latest.json", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("sidecar %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip sidecar, headers %v", rec.Header())
	}
	if rec.Header().Get("ETag") == "" {
		t.Fatal("sidecar missing etag")
	}
}

func TestAuthRoles(t *testing.T) {
	srv, _, _ := testServer(t, true)
	h := srv.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status %d", rec.Code)
	}

	login := func(user, pass string) *http.Cookie {
		body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("login %s: %d %s", user, rec.Code, rec.Body.String())
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == auth.CookieName {
				return c
			}
		}
		t.Fatal("missing cookie")
		return nil
	}

	admin := login("admin", "secret")
	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.AddCookie(admin)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("admin status %d %s", rec.Code, rec.Body.String())
	}

	reader := login("reader", "reader")
	req = httptest.NewRequest(http.MethodPost, "/api/jobs/check", bytes.NewReader([]byte(`{}`)))
	req.AddCookie(reader)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("readonly mutate %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/ui/", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Punnet") {
		t.Fatalf("ui %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `/ui/icon.png`) {
		t.Fatal("ui missing icon")
	}
	if strings.Contains(rec.Body.String(), `data-route="library"`) {
		t.Fatal("ui still has library tab")
	}
	if !strings.Contains(rec.Body.String(), `#/products/new`) {
		t.Fatal("ui missing add product on products")
	}
	if !strings.Contains(rec.Body.String(), `<h3>Logs</h3>`) {
		t.Fatal("ui missing product logs")
	}

	req = httptest.NewRequest(http.MethodGet, "/ui/icon.png", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || rec.Body.Len() < 8 {
		t.Fatalf("icon %d %s %d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}

	req = httptest.NewRequest(http.MethodGet, "/favicon.ico", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("favicon %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}

	body, _ := json.Marshal(map[string]string{"username": "admin", "password": "secret"})
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("bearer login %d", rec.Code)
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &loginResp); err != nil || loginResp.AccessToken == "" {
		t.Fatalf("token %s", rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("bearer status %d %s", rec.Code, rec.Body.String())
	}
}

func TestScheduleAPI(t *testing.T) {
	srv, _, _ := testServer(t, false)
	h := srv.Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/schedule", nil))
	if rec.Code != 200 {
		t.Fatalf("schedule %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"auto_build"`) {
		t.Fatalf("schedule body %s", rec.Body.String())
	}
}

func TestLibraryAPI(t *testing.T) {
	srv, _, _ := testServer(t, false)
	h := srv.Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/library", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "demo") {
		t.Fatalf("library %d %s", rec.Code, rec.Body.String())
	}
}

func TestProductPackages(t *testing.T) {
	srv, home, _ := testServer(t, true)
	h := srv.Handler()
	pkgDir := filepath.Join(home, "pkgs")
	older := filepath.Join(pkgDir, "demo-1.2.2.pkg")
	if err := os.WriteFile(older, []byte("older"), 0o644); err != nil {
		t.Fatal(err)
	}
	man := &artifact.Manifest{ID: "demo", Version: "1.2.2", Pkg: older, Origin: "vendor", BuiltAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Size: 5}
	if err := man.Save(); err != nil {
		t.Fatal(err)
	}

	login := func(user, pass string) *http.Cookie {
		body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("login %s: %d %s", user, rec.Code, rec.Body.String())
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == auth.CookieName {
				return c
			}
		}
		t.Fatal("missing cookie")
		return nil
	}

	admin := login("admin", "secret")
	req := httptest.NewRequest(http.MethodGet, "/api/products/demo", nil)
	req.AddCookie(admin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("product %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"url":"/repo/pkgs/demo-1.2.3.pkg"`) {
		t.Fatalf("missing repo url %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"name":"demo-1.2.2.pkg"`) {
		t.Fatalf("missing older package %s", rec.Body.String())
	}

	reader := login("reader", "reader")
	req = httptest.NewRequest(http.MethodDelete, "/api/products/demo/packages/demo-1.2.2.pkg", nil)
	req.AddCookie(reader)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("readonly delete %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/products/demo/packages/demo-1.2.3.pkg", nil)
	req.AddCookie(admin)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete latest %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(pkgDir, "demo-1.2.3.pkg")); !os.IsNotExist(err) {
		t.Fatal("deleted pkg still present")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/repo/demo/latest.pkg", nil))
	if rec.Code != 200 {
		t.Fatalf("latest after delete %d", rec.Code)
	}
	if rec.Body.String() != "older" {
		t.Fatalf("latest body %q", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/products/demo", nil)
	req.AddCookie(admin)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("product after delete %d %s", rec.Code, rec.Body.String())
	}
	var after struct {
		Packages []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"packages"`
		Product struct {
			BuiltVersion string `json:"built_version"`
		} `json:"product"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &after); err != nil {
		t.Fatal(err)
	}
	if len(after.Packages) != 1 || after.Packages[0].Name != "demo-1.2.2.pkg" || after.Packages[0].URL != "/repo/pkgs/demo-1.2.2.pkg" {
		t.Fatalf("packages after delete %+v", after.Packages)
	}
	if after.Product.BuiltVersion != "1.2.2" {
		t.Fatalf("built version not retargeted %s", rec.Body.String())
	}
}

func TestProductPackageReveal(t *testing.T) {
	srv, home, _ := testServer(t, false)
	h := srv.Handler()
	var revealed string
	prev := revealLocalFile
	revealLocalFile = func(path string) error {
		revealed = path
		return nil
	}
	t.Cleanup(func() { revealLocalFile = prev })

	req := httptest.NewRequest(http.MethodPost, "/api/products/demo/packages/demo-1.2.3.pkg/reveal", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("reveal %d %s", rec.Code, rec.Body.String())
	}
	want := filepath.Join(home, "pkgs", "demo-1.2.3.pkg")
	if revealed != want {
		t.Fatalf("revealed %q want %q", revealed, want)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/products/demo/packages/demo-1.2.3.pkg/reveal?sidecar=1", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("reveal sidecar %d %s", rec.Code, rec.Body.String())
	}
	if revealed != filepath.Join(home, "pkgs", "demo-1.2.3.json") {
		t.Fatalf("revealed sidecar %q", revealed)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/products/demo/packages/missing-1.0.0.pkg/reveal", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing reveal %d", rec.Code)
	}
}

func TestJobsPersistAcrossRestart(t *testing.T) {
	srv, home, _ := testServer(t, false)
	h := srv.Handler()
	req := httptest.NewRequest(http.MethodPost, "/api/jobs/prune", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start prune %d %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/jobs", nil))
		if rec.Code != 200 {
			t.Fatalf("jobs %d %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `"status":"ok"`) || strings.Contains(rec.Body.String(), `"status":"error"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job still running: %s", rec.Body.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	cfg := config.Defaults()
	cfg.Library = srv.cfg().Library
	cfg.Home = home
	cfg.Auth.Enabled = false
	restarted, err := New(cfg, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	restarted.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/jobs", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"kind":"prune"`) {
		t.Fatalf("restart jobs %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(store.Path(home)); err != nil {
		t.Fatal(err)
	}
	logs, err := productlog.Load(home, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(logs.Runs) == 0 {
		t.Fatal("missing product logs")
	}
}

func TestJobQueueAcceptsWhileRunning(t *testing.T) {
	srv, home, _ := testServer(t, false)
	started := make(chan struct{})
	release := make(chan struct{})
	if _, err := srv.jobs.Start("check", "hold", func(log func(string)) error {
		close(started)
		<-release
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	<-started

	h := srv.Handler()
	req := httptest.NewRequest(http.MethodPost, "/api/jobs/prune", bytes.NewReader([]byte(`{"id":"demo"}`)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("prune while running %d %s", rec.Code, rec.Body.String())
	}
	close(release)

	deadline := time.Now().Add(2 * time.Second)
	for {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/products/demo", nil))
		if rec.Code != 200 {
			t.Fatalf("product %d %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), `"kind":"prune"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("product logs missing: %s", rec.Body.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	logs, err := productlog.Load(home, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(logs.Runs) == 0 {
		t.Fatal("missing product logs")
	}
}

func TestHintPreviewAndProbeAPI(t *testing.T) {
	srv, home, _ := testServer(t, false)
	for _, source := range []string{hints.SourceHomebrew, hints.SourceInstallomator, hints.SourceAutoPkg} {
		idx := &hints.Index{Source: source, FetchedAt: time.Now().UTC(), Items: map[string]hints.Item{}}
		if source == hints.SourceInstallomator {
			idx.Items["santa"] = hints.Item{
				Source:    source,
				ID:        "santa",
				Name:      "Santa",
				Repo:      "northpolesec/santa",
				CheckKind: "github-releases",
				URL:       "https://github.com/northpolesec/santa",
			}
		}
		if source == hints.SourceHomebrew {
			idx.Items["mystery"] = hints.Item{Source: source, ID: "mystery", Name: "Mystery App", URL: "https://example.com/mystery.dmg"}
		}
		if err := idx.Save(home); err != nil {
			t.Fatal(err)
		}
	}

	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"tag_name": "v2026.11",
				"assets": []map[string]string{
					{"name": "santa-2026.11.dmg", "browser_download_url": "https://example.com/santa-2026.11.dmg"},
				},
			},
		})
	}))
	defer gh.Close()
	t.Setenv("PUNNET_GITHUB_API", gh.URL)

	h := srv.Handler()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/hints/preview", bytes.NewReader([]byte(`{"from_hint":"installomator:santa"}`)))
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"repo":"northpolesec/santa"`) {
		t.Fatalf("preview %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/hints/preview", bytes.NewReader([]byte(`{"from_hint":"homebrew:mystery"}`)))
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"incomplete":true`) {
		t.Fatalf("incomplete preview %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/library/probe", bytes.NewReader([]byte(`{"step":"release","recipe":{"id":"santa","name":"Santa","check":{"kind":"github-releases","repo":"northpolesec/santa"}}}`)))
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"version":"2026.11"`) {
		t.Fatalf("probe %d %s", rec.Code, rec.Body.String())
	}
}
