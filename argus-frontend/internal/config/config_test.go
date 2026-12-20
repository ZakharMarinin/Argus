package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"argus-frontend/internal/config"
)

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	err := os.WriteFile(path, []byte(body), 0o600)
	if err != nil {
		t.Fatalf("config was not written: %v", err)
	}

	return path
}

// shared is the collector's shared config from spec §8: it has sections web
// doesn't use. The dashboard must not require variables it doesn't use.
const shared = `
backend:
  base_url: "${ARGUS_BACKEND_URL}"

web:
  listen_addr: ":9000"

telegram:
  bot_token: "${ARGUS_TG_TOKEN}"
  chat_id: 123456789

probes:
  - name: my-app
    url: https://myapp.local/health
`

func TestForeignEnvVarsAreNotRequired(t *testing.T) {
	t.Setenv("ARGUS_BACKEND_URL", "http://backend.local:8099")
	t.Setenv("ARGUS_TG_TOKEN", "")

	cfg, err := config.Load(write(t, shared))
	if err != nil {
		t.Fatalf("config did not load: %v", err)
	}
	if cfg.Backend.BaseURL != "http://backend.local:8099" {
		t.Errorf("backend.base_url = %q", cfg.Backend.BaseURL)
	}
	if cfg.Web.ListenAddr != ":9000" {
		t.Errorf("listen_addr = %q", cfg.Web.ListenAddr)
	}
}

func TestMissingBaseURLNamesTheVariable(t *testing.T) {
	t.Setenv("ARGUS_BACKEND_URL", "")

	_, err := config.Load(write(t, shared))
	if err == nil {
		t.Fatal("config without base_url loaded")
	}
	if !strings.Contains(err.Error(), "ARGUS_BACKEND_URL") {
		t.Errorf("error doesn't name the variable: %v", err)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	t.Setenv("ARGUS_BACKEND_URL", "http://from-env:8099")

	cfg, err := config.Load(write(t, "backend:\n  base_url: http://from-file:8099\n"))
	if err != nil {
		t.Fatalf("config did not load: %v", err)
	}

	if cfg.Backend.BaseURL != "http://from-env:8099" {
		t.Errorf("base_url = %q, wanted the value from the environment", cfg.Backend.BaseURL)
	}
}

func TestDefaults(t *testing.T) {
	cfg, err := config.Load(write(t, "backend:\n  base_url: http://localhost:8099\n"))
	if err != nil {
		t.Fatalf("config did not load: %v", err)
	}
	if cfg.Web.ListenAddr != ":8080" {
		t.Errorf("listen_addr = %q, expected :8080", cfg.Web.ListenAddr)
	}
	if cfg.Backend.TimeoutSeconds != 5 {
		t.Errorf("timeout_seconds = %d, expected 5", cfg.Backend.TimeoutSeconds)
	}
	if cfg.Timeout().Seconds() != 5 {
		t.Errorf("Timeout() = %v", cfg.Timeout())
	}
}

func TestBrokenYAML(t *testing.T) {
	_, err := config.Load(write(t, "backend:\n  base_url: [not a string\n"))
	if err == nil {
		t.Fatal("broken YAML loaded")
	}
}

func TestMissingFile(t *testing.T) {
	_, err := config.Load("no-such-file.yaml")
	if err == nil {
		t.Fatal("missing file loaded")
	}
}
