// Package server is the whole argus-web process: the embedded Svelte build,
// a /v1/api reverse proxy with an allowlist, and /healthz.
package server

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"time"

	"argus-frontend/internal/config"
	"argus-frontend/ui"
)

// NewHandler builds the HTTP handler from the embedded Svelte build.
func NewHandler(cfg config.Config, log *slog.Logger) (http.Handler, error) {
	dist, err := fs.Sub(ui.Dist, "dist")
	if err != nil {
		return nil, fmt.Errorf("embedded ui: %w", err)
	}

	return newHandler(dist, cfg, log)
}

func newHandler(dist fs.FS, cfg config.Config, log *slog.Logger) (http.Handler, error) {
	index, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		return nil, fmt.Errorf("embedded ui index: %w", err)
	}

	backend, err := url.Parse(cfg.Backend.BaseURL)
	if err != nil || backend.Scheme == "" || backend.Host == "" {
		return nil, fmt.Errorf("backend.base_url %q: need an address like http://host:port", cfg.Backend.BaseURL)
	}

	proxy := httputil.NewSingleHostReverseProxy(backend)
	// Streams must flush immediately; ResponseHeaderTimeout stays unset so SSE lives on.
	proxy.FlushInterval = -1
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Warn("collector request failed", "path", r.URL.Path, "err", err)
		http.Error(w, "collector unavailable", http.StatusBadGateway)
	}

	return &handler{
		dist:         dist,
		index:        index,
		proxy:        proxy,
		log:          log,
		timeout:      cfg.Timeout(),
		healthClient: &http.Client{},
		healthURL:    strings.TrimRight(cfg.Backend.BaseURL, "/") + "/v1/api/settings",
	}, nil
}

type handler struct {
	dist         fs.FS
	index        []byte
	proxy        *httputil.ReverseProxy
	log          *slog.Logger
	timeout      time.Duration
	healthClient *http.Client
	healthURL    string
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path

	if p == "/healthz" {
		h.healthz(w, r)

		return
	}

	if p == "/v1/api" || strings.HasPrefix(p, "/v1/api/") {
		if !allowed(r.Method, p) {
			http.NotFound(w, r)

			return
		}

		h.proxy.ServeHTTP(w, r)

		return
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)

		return
	}

	h.static(w, r)
}

// allowed is the proxy allowlist from SPEC §12.1: read routes the SPA needs,
// plus creating and deleting uptime targets. Everything else is 404.
func allowed(method, p string) bool {
	clean := strings.TrimSuffix(p, "/")

	switch method {
	case http.MethodGet:
		switch clean {
		case "/v1/api/status",
			"/v1/api/incidents",
			"/v1/api/timeline",
			"/v1/api/latency",
			"/v1/api/uptime/daily",
			"/v1/api/stream",
			"/v1/api/targets",
			"/v1/api/probes",
			"/v1/api/events",
			"/v1/api/log-matches",
			"/v1/api/alerts",
			"/v1/api/host",
			"/v1/api/settings":
			return true
		default:
			return false
		}
	case http.MethodPost:
		return clean == "/v1/api/targets"
	case http.MethodDelete:
		const prefix = "/v1/api/targets/"

		if !strings.HasPrefix(p, prefix) {
			return false
		}

		id := strings.TrimPrefix(p, prefix)

		return id != "" && !strings.Contains(id, "/")
	default:
		return false
	}
}

func (h *handler) static(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if rel == "" || rel == "." || rel == "index.html" {
		h.serveIndex(w, r)

		return
	}

	if strings.HasPrefix(rel, "assets/") || strings.HasPrefix(rel, "fonts/") || strings.HasPrefix(rel, "img/") {
		data, err := fs.ReadFile(h.dist, rel)
		if err != nil {
			http.NotFound(w, r)

			return
		}

		cache := "public, max-age=86400"
		if strings.HasPrefix(rel, "assets/") {
			cache = "public, max-age=31536000, immutable"
		}

		ct := mime.TypeByExtension(path.Ext(rel))
		if ct == "" {
			ct = http.DetectContentType(data)
		}

		w.Header().Set("Cache-Control", cache)
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if r.Method == http.MethodHead {
			return
		}

		_, _ = w.Write(data) //nolint:gosec // G705: static file from the embedded build, not user input

		return
	}

	// Unknown paths without a known asset prefix are SPA routes (/uptime/minio, ...).
	h.serveIndex(w, r)
}

func (h *handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if r.Method == http.MethodHead {
		return
	}

	_, _ = w.Write(h.index)
}

func (h *handler) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.healthURL, http.NoBody)
	if err == nil {
		var resp *http.Response

		resp, err = h.healthClient.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
			_ = resp.Body.Close()

			if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				_, _ = w.Write([]byte("ok"))

				return
			}
		}
	}

	h.log.Warn("health check failed", "err", err)
	http.Error(w, "backend unavailable", http.StatusServiceUnavailable)
}
