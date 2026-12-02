package config

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds the runtime configuration for the vigir server.
type Config struct {
	ListenAddr      string
	DataDir         string
	ConfigFile      string
	DockerHost      string
	RetentionDays   int
	Workers         int
	HeartbeatTick   time.Duration
	RetentionTick   time.Duration
	SessionTTL      time.Duration
	TrustedProxy    bool
	InsecureCookies bool
}

// Default returns the default server configuration.
func Default() Config {
	return Config{
		ListenAddr:      ":8080",
		DataDir:         "./data",
		DockerHost:      "unix:///var/run/docker.sock",
		RetentionDays:   30,
		Workers:         16,
		HeartbeatTick:   5 * time.Second,
		RetentionTick:   1 * time.Hour,
		SessionTTL:      7 * 24 * time.Hour,
		InsecureCookies: true,
	}
}

// ParseFlags parses CLI flags with environment variable fallbacks.
func ParseFlags(args []string) (Config, error) {
	cfg := Default()

	if v := os.Getenv("VIGIR_LISTEN"); v != "" {
		cfg.ListenAddr = v
	}
	if v := os.Getenv("VIGIR_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("VIGIR_CONFIG"); v != "" {
		cfg.ConfigFile = v
	}
	if v := os.Getenv("VIGIR_DOCKER_HOST"); v != "" {
		cfg.DockerHost = v
	}
	if v := os.Getenv("VIGIR_RETENTION_DAYS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return cfg, fmt.Errorf("invalid VIGIR_RETENTION_DAYS %q: must be >= 1", v)
		}
		cfg.RetentionDays = n
	}
	if v := os.Getenv("VIGIR_WORKERS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return cfg, fmt.Errorf("invalid VIGIR_WORKERS %q: must be >= 1", v)
		}
		cfg.Workers = n
	}
	if v := os.Getenv("VIGIR_SECURE_COOKIES"); v == "true" || v == "1" {
		cfg.InsecureCookies = false
	}

	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.StringVar(&cfg.ListenAddr, "listen", cfg.ListenAddr, "HTTP listen address")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Directory for SQLite database and state")
	fs.StringVar(&cfg.ConfigFile, "config", cfg.ConfigFile, "Optional declarative monitors.yaml file path")
	fs.StringVar(&cfg.DockerHost, "docker-host", cfg.DockerHost, "Docker Engine socket or TCP endpoint")
	fs.IntVar(&cfg.RetentionDays, "retention-days", cfg.RetentionDays, "Default check history retention in days")
	fs.IntVar(&cfg.Workers, "workers", cfg.Workers, "Maximum concurrent check workers")

	var secureCookies bool
	fs.BoolVar(&secureCookies, "secure-cookies", !cfg.InsecureCookies, "Set Secure flag on session cookies (enable behind HTTPS)")

	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	cfg.InsecureCookies = !secureCookies

	if cfg.RetentionDays < 1 {
		return cfg, fmt.Errorf("retention-days must be >= 1")
	}
	if cfg.Workers < 1 {
		return cfg, fmt.Errorf("workers must be >= 1")
	}
	return cfg, nil
}
