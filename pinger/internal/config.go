package pinger

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	Service   ServiceConfig   `toml:"service"`
	Defaults  DefaultsConfig  `toml:"defaults"`
	Discovery DiscoveryConfig `toml:"discovery"`
	Servers   []ServerConfig  `toml:"servers"`
}

type ServiceConfig struct {
	Name string `toml:"name"`
}

type DefaultsConfig struct {
	Interval          Duration `toml:"interval"`
	Timeout           Duration `toml:"timeout"`
	BackoffInitial    Duration `toml:"backoff_initial"`
	BackoffMax        Duration `toml:"backoff_max"`
	BackoffMultiplier float64  `toml:"backoff_multiplier"`
}

type DiscoveryConfig struct {
	URL              string   `toml:"url"`
	Interval         Duration `toml:"interval"`
	Timeout          Duration `toml:"timeout"`
	BootstrapTimeout Duration `toml:"bootstrap_timeout"`
	MaxTargets       int      `toml:"max_targets"`
	AllowPrivate     bool     `toml:"allow_private"`
}

type ServerConfig struct {
	Name              string   `toml:"name"`
	Address           string   `toml:"address"`
	Port              int      `toml:"port"`
	Interval          Duration `toml:"interval"`
	Timeout           Duration `toml:"timeout"`
	BackoffInitial    Duration `toml:"backoff_initial"`
	BackoffMax        Duration `toml:"backoff_max"`
	BackoffMultiplier float64  `toml:"backoff_multiplier"`
}

type Duration time.Duration

func (d *Duration) UnmarshalText(text []byte) error {
	parsed, err := time.ParseDuration(string(text))
	if err != nil {
		return err
	}
	*d = Duration(parsed)
	return nil
}

func (d Duration) Duration() time.Duration {
	return time.Duration(d)
}

func loadConfig(path string) (Config, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}

	var cfg Config
	if err := toml.Unmarshal(content, &cfg); err != nil {
		return Config{}, err
	}

	if cfg.Service.Name == "" {
		cfg.Service.Name = "pinger"
	}

	applyEnvOverrides(&cfg)
	applyDefaults(&cfg)
	return cfg, nil
}

// applyEnvOverrides layers the discovery runtime environment over the TOML
// file. Static servers are unaffected.
func applyEnvOverrides(cfg *Config) {
	if value := os.Getenv("PINGER_DISCOVERY_URL"); value != "" {
		cfg.Discovery.URL = value
	}
	if value := os.Getenv("PINGER_DISCOVERY_INTERVAL"); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil {
			cfg.Discovery.Interval = Duration(parsed)
		}
	}
	if value := os.Getenv("PINGER_DISCOVERY_TIMEOUT"); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil {
			cfg.Discovery.Timeout = Duration(parsed)
		}
	}
	if value := os.Getenv("PINGER_ALLOW_PRIVATE_TARGETS"); value != "" {
		if parsed, err := strconv.ParseBool(value); err == nil {
			cfg.Discovery.AllowPrivate = parsed
		}
	}
	if value := os.Getenv("PINGER_MAX_DISCOVERED_TARGETS"); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 {
			cfg.Discovery.MaxTargets = parsed
		}
	}
}

func applyDefaults(cfg *Config) {
	discovery := cfg.Discovery
	if discovery.Interval == 0 {
		discovery.Interval = Duration(60 * time.Second)
	}
	if discovery.Timeout == 0 {
		discovery.Timeout = Duration(10 * time.Second)
	}
	if discovery.BootstrapTimeout == 0 {
		discovery.BootstrapTimeout = Duration(90 * time.Second)
	}
	if discovery.MaxTargets == 0 {
		discovery.MaxTargets = 200
	}
	cfg.Discovery = discovery

	defaults := cfg.Defaults
	if defaults.Interval == 0 {
		defaults.Interval = Duration(30 * time.Second)
	}
	if defaults.Timeout == 0 {
		defaults.Timeout = Duration(5 * time.Second)
	}
	if defaults.BackoffInitial == 0 {
		defaults.BackoffInitial = defaults.Interval
	}
	if defaults.BackoffMax == 0 {
		defaults.BackoffMax = Duration(2 * time.Minute)
	}
	if defaults.BackoffMultiplier == 0 {
		defaults.BackoffMultiplier = 2
	}

	cfg.Defaults = defaults

	for i := range cfg.Servers {
		cfg.Servers[i] = applyServerDefaults(cfg.Servers[i], defaults)
	}
}

// applyServerDefaults fills a single server (static or discovered) from the
// shared defaults and derives a display name when missing.
func applyServerDefaults(server ServerConfig, defaults DefaultsConfig) ServerConfig {
	if server.Interval == 0 {
		server.Interval = defaults.Interval
	}
	if server.Timeout == 0 {
		server.Timeout = defaults.Timeout
	}
	if server.BackoffInitial == 0 {
		server.BackoffInitial = defaults.BackoffInitial
	}
	if server.BackoffMax == 0 {
		server.BackoffMax = defaults.BackoffMax
	}
	if server.BackoffMultiplier == 0 {
		server.BackoffMultiplier = defaults.BackoffMultiplier
	}
	if server.Name == "" {
		server.Name = defaultServerName(server)
	}
	return server
}

func defaultServerName(server ServerConfig) string {
	if server.Address == "" {
		return "unknown"
	}
	if server.Port != 0 {
		return fmt.Sprintf("%s:%d", server.Address, server.Port)
	}
	return server.Address
}
