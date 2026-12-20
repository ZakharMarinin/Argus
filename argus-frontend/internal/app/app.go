// Package app assembles and runs the dashboard process: the embedded UI shell
// and the HTTP server around the collector proxy.
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"argus-frontend/internal/config"
	"argus-frontend/internal/server"
)

// shutdownTimeout is how long we wait for in-flight requests to finish.
const shutdownTimeout = 5 * time.Second

// App is the dashboard process.
type App struct {
	cfg    *config.Config
	log    *slog.Logger
	server *http.Server
	errc   chan error
}

// NewApp prepares the application.
func NewApp(cfg *config.Config, log *slog.Logger) *App {
	return &App{
		cfg:  cfg,
		log:  log,
		errc: make(chan error, 1),
	}
}

// Run starts the HTTP server and returns without waiting for it to stop.
func (a *App) Run(_ context.Context) error {
	handler, err := server.NewHandler(*a.cfg, a.log)
	if err != nil {
		return err
	}

	a.server = &http.Server{
		Addr:              a.cfg.Web.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		a.log.Info("dashboard started", "addr", a.cfg.Web.ListenAddr, "version", Version())

		err := a.server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.errc <- err
		}
	}()

	return nil
}

// Failed returns the channel that receives a server error: the process should
// die rather than silently hang with no listener.
func (a *App) Failed() <-chan error { return a.errc }

// Stop stops the server, letting in-flight requests finish.
func (a *App) Stop(ctx context.Context) {
	a.log.Info("shutting down")

	srvCtx, cancel := context.WithTimeout(ctx, shutdownTimeout)
	defer cancel()

	err := a.server.Shutdown(srvCtx)
	if err != nil {
		a.log.Error("server did not shut down cleanly", "err", err)
	}
}

// version is set at build time:
//
//	go build -ldflags "-X argus-frontend/internal/app.version=v1.0.0" ./cmd/web
var version string

// Version returns the dashboard version. A version set through ldflags wins;
// without it, a local build from a git checkout falls back to the commit hash.
func Version() string {
	if version != "" && version != "dev" {
		return "argus-web " + version
	}

	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "argus-web dev"
	}

	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && len(setting.Value) >= 7 {
			return "argus-web " + setting.Value[:7]
		}
	}

	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		return "argus-web " + info.Main.Version
	}

	return "argus-web dev"
}
