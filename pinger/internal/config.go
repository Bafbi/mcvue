package pinger

import (
	"fmt"
	"os"
	"time"

	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	Service  ServiceConfig  `toml:"service"`
	Defaults DefaultsConfig `toml:"defaults"`
	Servers  []ServerConfig `toml:"servers"`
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

	applyDefaults(&cfg)
	return cfg, nil
}

func applyDefaults(cfg *Config) {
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
		server := cfg.Servers[i]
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
		cfg.Servers[i] = server
	}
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
