// Package config loads and validates runtime configuration for sentinel.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds server runtime settings.
type Config struct {
	SSHHost     string
	SSHPort     string
	DataDir     string
	Lang        string
	MasterKey   string
	IdleMinutes int
}

// Load reads configuration from environment variables with safe defaults.
func Load() Config {
	idle := 15
	if raw := strings.TrimSpace(os.Getenv("SENTINEL_IDLE_MINUTES")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			idle = n
		}
	}
	return Config{
		SSHHost:     envOr("SSH_HOST", "0.0.0.0"),
		SSHPort:     envOr("SSH_PORT", "2222"),
		DataDir:     envOr("DATA_DIR", "/data"),
		Lang:        envOr("SENTINEL_LANG", "pt-BR"),
		MasterKey:   strings.TrimSpace(os.Getenv("SENTINEL_MASTER_KEY")),
		IdleMinutes: idle,
	}
}

func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, "sentinel.db")
}

func (c Config) HostKeyPath() string {
	return filepath.Join(c.DataDir, "host_key")
}

func (c Config) MasterKeyPath() string {
	return filepath.Join(c.DataDir, "master.key")
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
