package pinger

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var discoveryHTTPClient = &http.Client{}

type discoveryPayload struct {
	GeneratedAt string            `json:"generated_at"`
	Sources     []string          `json:"sources"`
	Targets     []discoveryTarget `json:"targets"`
}

type discoveryTarget struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Port    int    `json:"port"`
}

// fetchDiscovery retrieves the lister target snapshot. The caller owns the
// timeout; the HTTP request is bounded by ctx and a body-size limit.
func fetchDiscovery(ctx context.Context, endpoint string, timeout time.Duration) (discoveryPayload, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return discoveryPayload{}, fmt.Errorf("invalid discovery URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return discoveryPayload{}, fmt.Errorf("discovery URL must be http(s), got %q", parsed.Scheme)
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return discoveryPayload{}, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := discoveryHTTPClient.Do(req)
	if err != nil {
		return discoveryPayload{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return discoveryPayload{}, fmt.Errorf("discovery returned HTTP %d", resp.StatusCode)
	}

	var payload discoveryPayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return discoveryPayload{}, fmt.Errorf("decoding discovery payload: %w", err)
	}
	return payload, nil
}

// discoveredServers converts a discovery payload into server configs, applying
// defaults, dropping non-Java entries, deduplicating, and enforcing the cap.
func discoveredServers(payload discoveryPayload, defaults DefaultsConfig, maxTargets int) []ServerConfig {
	if maxTargets <= 0 {
		maxTargets = 200
	}

	seen := make(map[string]struct{}, len(payload.Targets))
	servers := make([]ServerConfig, 0, len(payload.Targets))
	for _, target := range payload.Targets {
		if len(servers) >= maxTargets {
			break
		}
		address := strings.TrimSpace(target.Address)
		if address == "" {
			continue
		}
		if target.Port < 0 || target.Port > 65535 {
			continue
		}

		name := strings.TrimSpace(target.Name)
		if name == "" {
			name = address
		}
		key := strings.ToLower(net.JoinHostPort(address, strconv.Itoa(target.Port)))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}

		servers = append(servers, applyServerDefaults(ServerConfig{
			Name:    name,
			Address: address,
			Port:    target.Port,
		}, defaults))
	}
	return servers
}

// resolveDiscovered builds dialable server specs from lister targets. SRV
// resolution is preserved when the target did not carry an explicit port.
func resolveDiscovered(ctx context.Context, servers []ServerConfig, resolver srvResolver, allowPrivate bool) ([]serverSpec, error) {
	specs := make([]serverSpec, 0, len(servers))
	for _, server := range servers {
		host, port, hasPort, err := splitAddress(server.Address, server.Port)
		if err != nil {
			return nil, fmt.Errorf("discovered server %q: %w", server.Name, err)
		}

		dialHost, dialPort := host, port
		if !hasPort && net.ParseIP(host) == nil {
			dialHost, dialPort = resolveTarget(ctx, resolver, host)
		}

		specs = append(specs, serverSpec{
			Name:         server.Name,
			Host:         host,
			Port:         port,
			DialHost:     dialHost,
			DialPort:     dialPort,
			Config:       server,
			Discovered:   true,
			Optional:     true,
			AllowPrivate: allowPrivate,
		})
	}
	return specs, nil
}

// serverKey identifies a target by its advertised host:port (the virtual host
// clients connect to), not the SRV backend it resolves to. Distinct virtual
// hosts may share a backend and must remain separate metric series/goroutines.
func serverKey(server serverSpec) string {
	return strings.ToLower(net.JoinHostPort(server.Host, strconv.Itoa(server.Port)))
}
