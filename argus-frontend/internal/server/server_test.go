package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"argus-frontend/internal/config"
)

const indexHTML = `<!doctype html><html><body><div id="app"></div><script src="/assets/app-abc.js"></script></body></html>`

func testHandler(t *testing.T, backendURL string) http.Handler {
	t.Helper()
	dist := fstest.MapFS{
		"index.html":        {Data: []byte(indexHTML)},
		"assets/app-abc.js": {Data: []byte("console.log('argus');")},
		"fonts/inter.woff2": {Data: []byte("font")},
		"img/logo.png":      {Data: []byte("png")},
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{Backend: config.Backend{BaseURL: backendURL, TimeoutSeconds: 1}}
	h, err := newHandler(dist, cfg, log)
	if err != nil {
		t.Fatalf("newHandler: %v", err)
	}

	return h
}

func TestSPAFallbackAndAssetCaching(t *testing.T) {
	h := testHandler(t, "http://127.0.0.1:1")

	cases := []struct {
		path       string
		status     int
		body       string
		cache      string
		contentSub string
	}{
		{"/", 200, indexHTML, "no-cache", "text/html"},
		{"/uptime/minio", 200, indexHTML, "no-cache", "text/html"},
		{"/containers/web-frontend", 200, indexHTML, "no-cache", "text/html"},
		{"/assets/app-abc.js", 200, "console.log('argus');", "public, max-age=31536000, immutable", "javascript"},
		{"/fonts/inter.woff2", 200, "font", "public, max-age=86400", "font/woff2"},
		{"/img/logo.png", 200, "png", "public, max-age=86400", "image/png"},
		{"/assets/missing.js", 404, "", "", ""},
		{"/fonts/missing.woff2", 404, "", "", ""},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, http.NoBody)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != tc.status {
			t.Errorf("%s: status %d, want %d", tc.path, rec.Code, tc.status)
		}
		if tc.body != "" && rec.Body.String() != tc.body {
			t.Errorf("%s: body %q, want %q", tc.path, rec.Body.String(), tc.body)
		}
		if tc.cache != "" && rec.Header().Get("Cache-Control") != tc.cache {
			t.Errorf("%s: cache %q, want %q", tc.path, rec.Header().Get("Cache-Control"), tc.cache)
		}
		if tc.contentSub != "" && !strings.Contains(rec.Header().Get("Content-Type"), tc.contentSub) {
			t.Errorf("%s: content type %q, want substring %q", tc.path, rec.Header().Get("Content-Type"), tc.contentSub)
		}
	}
}

func TestProxyAllowlist(t *testing.T) {
	var calls atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"backend":true}`))
	}))
	defer backend.Close()
	h := testHandler(t, backend.URL)

	allowedCases := []struct{ method, path string }{
		{http.MethodGet, "/v1/api/status"},
		{http.MethodGet, "/v1/api/incidents?since=24h"},
		{http.MethodGet, "/v1/api/timeline"},
		{http.MethodGet, "/v1/api/latency"},
		{http.MethodGet, "/v1/api/uptime/daily?days=7"},
		{http.MethodGet, "/v1/api/stream"},
		{http.MethodGet, "/v1/api/targets"},
		{http.MethodGet, "/v1/api/probes"},
		{http.MethodGet, "/v1/api/events"},
		{http.MethodGet, "/v1/api/log-matches"},
		{http.MethodGet, "/v1/api/alerts"},
		{http.MethodGet, "/v1/api/host"},
		{http.MethodGet, "/v1/api/settings"},
		{http.MethodPost, "/v1/api/targets"},
		{http.MethodDelete, "/v1/api/targets/11111111-1111-4111-8111-111111111111"},
	}
	for _, tc := range allowedCases {
		before := calls.Load()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, http.NoBody))
		if rec.Code != http.StatusOK {
			t.Errorf("%s %s: status %d, want 200 proxied", tc.method, tc.path, rec.Code)
		}
		if calls.Load() != before+1 {
			t.Errorf("%s %s: backend was not called", tc.method, tc.path)
		}
	}

	forbidden := []struct{ method, path string }{
		{http.MethodGet, "/v1/api/nope"},
		{http.MethodGet, "/v1/api/targets/abc"},
		{http.MethodDelete, "/v1/api/probes/1"},
		{http.MethodDelete, "/v1/api/events/1"},
		{http.MethodDelete, "/v1/api/log-matches/1"},
		{http.MethodDelete, "/v1/api/targets/"},
		{http.MethodDelete, "/v1/api/targets/a/b"},
		{http.MethodPost, "/v1/api/alerts"},
		{http.MethodPost, "/v1/api/targets/abc/status"},
		{http.MethodPatch, "/v1/api/targets/abc/status"},
	}
	for _, tc := range forbidden {
		before := calls.Load()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, http.NoBody))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: status %d, want 404", tc.method, tc.path, rec.Code)
		}
		if calls.Load() != before {
			t.Errorf("%s %s: forbidden request reached the backend", tc.method, tc.path)
		}
	}
}

func TestHealthz(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/api/settings" {
			t.Errorf("healthz probed %s, want /v1/api/settings", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer up.Close()

	rec := httptest.NewRecorder()
	testHandler(t, up.URL).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", http.NoBody))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Errorf("healthz up: %d %q", rec.Code, rec.Body.String())
	}

	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer down.Close()

	rec = httptest.NewRecorder()
	testHandler(t, down.URL).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", http.NoBody))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("healthz down: status %d, want 503", rec.Code)
	}
}

func TestProxyErrorIs502(t *testing.T) {
	rec := httptest.NewRecorder()
	testHandler(t, "http://127.0.0.1:1").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/api/status", http.NoBody))
	if rec.Code != http.StatusBadGateway {
		t.Errorf("proxy error: status %d, want 502", rec.Code)
	}
}
