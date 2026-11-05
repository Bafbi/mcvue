package pinger

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadConfigAppliesDefaults(t *testing.T) {
	content := []byte(`
[service]
name = "custom-pinger"

[defaults]
interval = "10s"

[[servers]]
address = "example.com"
`)

	path := filepath.Join(t.TempDir(), "pinger.toml")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}

	if cfg.Service.Name != "custom-pinger" {
		t.Fatalf("service name = %q, want %q", cfg.Service.Name, "custom-pinger")
	}
	if cfg.Defaults.Interval.Duration() != 10*time.Second {
		t.Fatalf("defaults interval = %s, want 10s", cfg.Defaults.Interval.Duration())
	}
	if len(cfg.Servers) != 1 {
		t.Fatalf("servers length = %d, want 1", len(cfg.Servers))
	}
	server := cfg.Servers[0]
	if server.Interval.Duration() != 10*time.Second {
		t.Fatalf("server interval = %s, want 10s", server.Interval.Duration())
	}
	if server.Timeout.Duration() != 5*time.Second {
		t.Fatalf("server timeout = %s, want 5s", server.Timeout.Duration())
	}
	if server.BackoffMultiplier != 2 {
		t.Fatalf("backoff multiplier = %v, want 2", server.BackoffMultiplier)
	}
	if server.Name != "example.com" {
		t.Fatalf("server name = %q, want %q", server.Name, "example.com")
	}
}

func TestDurationUnmarshalText(t *testing.T) {
	var duration Duration
	if err := duration.UnmarshalText([]byte("250ms")); err != nil {
		t.Fatalf("UnmarshalText: %v", err)
	}
	if time.Duration(duration) != 250*time.Millisecond {
		t.Fatalf("duration = %s, want 250ms", time.Duration(duration))
	}
}

func TestLoadConfigDiscoveryDefaultsAndEnv(t *testing.T) {
	content := []byte(`
[service]
name = "pinger"

[discovery]
url = "http://lister:8080/targets"
`)
	path := filepath.Join(t.TempDir(), "pinger.toml")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	t.Setenv("PINGER_DISCOVERY_INTERVAL", "45s")
	t.Setenv("PINGER_ALLOW_PRIVATE_TARGETS", "true")
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.Discovery.URL != "http://lister:8080/targets" {
		t.Fatalf("discovery URL = %q", cfg.Discovery.URL)
	}
	if cfg.Discovery.Interval.Duration() != 45*time.Second {
		t.Fatalf("discovery interval = %s, want 45s", cfg.Discovery.Interval.Duration())
	}
	if !cfg.Discovery.AllowPrivate {
		t.Fatal("discovery allow_private = false, want true")
	}
	if cfg.Discovery.MaxTargets != 200 {
		t.Fatalf("max targets = %d, want 200", cfg.Discovery.MaxTargets)
	}
}
