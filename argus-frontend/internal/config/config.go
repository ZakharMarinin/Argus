// Package config reads the Argus YAML config; environment variables
// override values from the file.
//
// web is a thin shell: it embeds the Svelte build and proxies the collector's
// HTTP API, so it only needs the collector address and its own listen address.
package config

import (
	"fmt"
	"net/url"
	"time"

	"github.com/ilyakaznacheev/cleanenv"
)

// Config is the parsed config from web's point of view.
type Config struct {
	Backend Backend `yaml:"backend"`
	Web     Web     `yaml:"web"`
}

// Backend is the connection to the collector HTTP API.
type Backend struct {
	// BaseURL is the collector address, for example "http://localhost:8099".
	BaseURL string `env:"ARGUS_BACKEND_URL" yaml:"base_url"`
	// TimeoutSeconds is the timeout for web's own health probe.
	TimeoutSeconds int `env-default:"5" yaml:"timeout_seconds"`
}

// Web holds the settings of the dashboard's HTTP server.
type Web struct {
	ListenAddr string `env-default:":8080" yaml:"listen_addr"`
}

func Load(path string) (Config, error) {
	var cfg Config

	err := cleanenv.ReadConfig(path, &cfg)
	if err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}

	err = cfg.validate()
	if err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}

	return cfg, nil
}

func (c Config) validate() error {
	u, err := url.Parse(c.Backend.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("backend.base_url %q: need an address like http://host:port - set ARGUS_BACKEND_URL in the environment or .env",
			c.Backend.BaseURL)
	}

	if c.Backend.TimeoutSeconds < 1 {
		return fmt.Errorf("backend.timeout_seconds: %d - must be at least 1", c.Backend.TimeoutSeconds)
	}

	return nil
}

// Timeout returns the timeout for the health probe.
func (c Config) Timeout() time.Duration {
	return time.Duration(c.Backend.TimeoutSeconds) * time.Second
}
