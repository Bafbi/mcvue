package pinger

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDiscoveredServersFiltersAndCaps(t *testing.T) {
	defaults := DefaultsConfig{Interval: Duration(time.Minute)}
	payload := discoveryPayload{
		Targets: []discoveryTarget{
			{Name: "plain", Address: "mc.example.com"},
			{Name: "explicit", Address: "play.example.com", Port: 25566},
			{Name: "bedrock", Address: "bedrock.example.com", Port: 19132, Access: "Bedrock"},
			{Name: "both", Address: "both.example.com", Access: "Java & Bedrock"},
			{Name: "duplicate", Address: "mc.example.com"},
			{Name: "bad", Address: "https://example.com/link"},
		},
	}
	servers := discoveredServers(payload, defaults, 2)
	if len(servers) != 2 {
		t.Fatalf("servers = %d, want cap 2", len(servers))
	}
	if servers[0].Address != "mc.example.com" || servers[0].Port != 0 {
		t.Fatalf("first = %+v, want mc.example.com with no explicit port", servers[0])
	}
}

func TestResolveDiscoveredPreservesSRV(t *testing.T) {
	resolver := fakeResolver{records: []*net.SRV{
		{Target: "backend.example.com.", Port: 22054, Priority: 0, Weight: 10},
	}}
	specs, err := resolveDiscovered(context.Background(), []ServerConfig{
		{Name: "srv", Address: "play.example.com"},
	}, resolver, false)
	if err != nil {
		t.Fatalf("resolveDiscovered: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("specs = %d, want 1", len(specs))
	}
	spec := specs[0]
	if spec.Host != "play.example.com" || spec.Port != 25565 {
		t.Fatalf("handshake address = %s:%d, want play.example.com:25565", spec.Host, spec.Port)
	}
	if spec.DialHost != "backend.example.com" || spec.DialPort != 22054 {
		t.Fatalf("dial address = %s:%d, want backend.example.com:22054", spec.DialHost, spec.DialPort)
	}
	if !spec.Discovered || !spec.Optional || spec.AllowPrivate {
		t.Fatalf("discovered flags = %+v, want Discovered/Optional and private blocked", spec)
	}
}

func TestFetchDiscovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		_, _ = w.Write([]byte(`{"generated_at":"2026-01-01T00:00:00Z","sources":["serveur-prive"],"targets":[{"name":"one","address":"one.example.com"}]}`))
	}))
	defer server.Close()

	payload, err := fetchDiscovery(context.Background(), server.URL, time.Second)
	if err != nil {
		t.Fatalf("fetchDiscovery: %v", err)
	}
	if len(payload.Targets) != 1 || payload.Targets[0].Address != "one.example.com" {
		t.Fatalf("payload = %+v", payload)
	}
}

func TestFetchDiscoveryRejectsNon200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	if _, err := fetchDiscovery(context.Background(), server.URL, time.Second); err == nil {
		t.Fatal("expected an error for HTTP 503")
	}
}

func TestOnceServersMergesCanariesAndDiscovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"generated_at":"2026-01-01T00:00:00Z","sources":["serveur-prive"],"targets":[{"name":"discovered","address":"one.example.com","port":25566}]}`))
	}))
	defer server.Close()

	cfg := Config{
		Defaults: DefaultsConfig{Interval: Duration(time.Minute)},
		Discovery: DiscoveryConfig{
			URL:        server.URL,
			Timeout:    Duration(time.Second),
			MaxTargets: 200,
		},
	}
	static := []serverSpec{{Name: "canary", Host: "canary", Port: 25565, DialHost: "canary", DialPort: 25565}}
	merged, err := onceServers(context.Background(), cfg, static)
	if err != nil {
		t.Fatalf("onceServers: %v", err)
	}
	if len(merged) != 2 {
		t.Fatalf("merged = %d, want 2", len(merged))
	}
	if !merged[1].Optional || !merged[1].Discovered {
		t.Fatalf("discovered target flags = %+v", merged[1])
	}
}

func TestOnceServersFailsOnEmptyDiscovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"targets":[]}`))
	}))
	defer server.Close()

	cfg := Config{
		Defaults: DefaultsConfig{Interval: Duration(time.Minute)},
		Discovery: DiscoveryConfig{
			URL:        server.URL,
			Timeout:    Duration(time.Second),
			MaxTargets: 200,
		},
	}
	if _, err := onceServers(context.Background(), cfg, nil); err == nil {
		t.Fatal("expected an error for an empty discovery snapshot")
	}
}
