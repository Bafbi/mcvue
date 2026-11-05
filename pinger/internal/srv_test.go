package pinger

import (
	"context"
	"errors"
	"net"
	"testing"
)

// fakeResolver is a srvResolver stub for unit tests.
type fakeResolver struct {
	cname   string
	records []*net.SRV
	err     error
}

func (f fakeResolver) LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error) {
	if f.err != nil {
		return "", nil, f.err
	}
	return f.cname, f.records, nil
}

func TestSelectSRV(t *testing.T) {
	cases := []struct {
		name     string
		records  []*net.SRV
		wantHost string
		wantPort uint16
	}{
		{
			name:     "empty",
			records:  nil,
			wantHost: "",
			wantPort: 0,
		},
		{
			name: "lowest priority wins",
			records: []*net.SRV{
				{Target: "a.example.com", Port: 25565, Priority: 10, Weight: 100},
				{Target: "b.example.com", Port: 25566, Priority: 1, Weight: 1},
				{Target: "c.example.com", Port: 25567, Priority: 5, Weight: 1},
			},
			wantHost: "b.example.com",
			wantPort: 25566,
		},
		{
			name: "highest weight breaks tie",
			records: []*net.SRV{
				{Target: "low.example.com", Port: 25565, Priority: 0, Weight: 1},
				{Target: "high.example.com", Port: 25566, Priority: 0, Weight: 50},
				{Target: "mid.example.com", Port: 25567, Priority: 0, Weight: 25},
			},
			wantHost: "high.example.com",
			wantPort: 25566,
		},
		{
			name: "single record",
			records: []*net.SRV{
				{Target: "only.example.com", Port: 25570, Priority: 0, Weight: 0},
			},
			wantHost: "only.example.com",
			wantPort: 25570,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := selectSRV(tc.records)
			if tc.wantHost == "" {
				if got != nil {
					t.Fatalf("selectSRV = %v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("selectSRV = nil, want %s:%d", tc.wantHost, tc.wantPort)
			}
			if got.Target != tc.wantHost {
				t.Fatalf("target = %q, want %q", got.Target, tc.wantHost)
			}
			if got.Port != tc.wantPort {
				t.Fatalf("port = %d, want %d", got.Port, tc.wantPort)
			}
		})
	}
}

func TestResolveTargetFallback(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name     string
		resolver srvResolver
		wantHost string
		wantPort int
	}{
		{
			name:     "lookup error falls back to default port",
			resolver: fakeResolver{err: errors.New("no such host")},
			wantHost: "play.example.com",
			wantPort: 25565,
		},
		{
			name:     "no records falls back",
			resolver: fakeResolver{},
			wantHost: "play.example.com",
			wantPort: 25565,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, port := resolveTarget(ctx, tc.resolver, "play.example.com")
			if host != tc.wantHost {
				t.Fatalf("host = %q, want %q", host, tc.wantHost)
			}
			if port != tc.wantPort {
				t.Fatalf("port = %d, want %d", port, tc.wantPort)
			}
		})
	}
}

func TestResolveTargetUsesSRV(t *testing.T) {
	ctx := context.Background()
	resolver := fakeResolver{
		records: []*net.SRV{
			{Target: "backend.example.com.", Port: 25566, Priority: 0, Weight: 0},
		},
	}

	host, port := resolveTarget(ctx, resolver, "play.example.com")
	if host != "backend.example.com" {
		t.Fatalf("host = %q, want %q", host, "backend.example.com")
	}
	if port != 25566 {
		t.Fatalf("port = %d, want %d", port, 25566)
	}
}

func TestResolveServersSRV(t *testing.T) {
	cfg := Config{
		Servers: []ServerConfig{
			{Name: "with-srv", Address: "play.example.com"},
			{Name: "with-port", Address: "play.example.com", Port: 25570},
			{Name: "ip-literal", Address: "203.0.113.7"},
		},
	}

	resolver := fakeResolver{
		records: []*net.SRV{
			{Target: "backend.example.com.", Port: 25580, Priority: 0, Weight: 0},
		},
	}

	servers, err := resolveServers(context.Background(), cfg, resolver)
	if err != nil {
		t.Fatalf("resolveServers: %v", err)
	}
	if len(servers) != 3 {
		t.Fatalf("servers length = %d, want 3", len(servers))
	}

	byName := make(map[string]serverSpec)
	for _, s := range servers {
		byName[s.Name] = s
	}

	srv := byName["with-srv"]
	if srv.DialHost != "backend.example.com" || srv.DialPort != 25580 {
		t.Fatalf("SRV target = %s:%d, want backend.example.com:25580", srv.DialHost, srv.DialPort)
	}
	if srv.Host != "play.example.com" || srv.Port != 25565 {
		t.Fatalf("handshake = %s:%d, want play.example.com:25565", srv.Host, srv.Port)
	}

	port := byName["with-port"]
	if port.DialHost != "play.example.com" || port.DialPort != 25570 {
		t.Fatalf("explicit port target = %s:%d, want play.example.com:25570", port.DialHost, port.DialPort)
	}

	ip := byName["ip-literal"]
	if ip.DialHost != "203.0.113.7" || ip.DialPort != 25565 {
		t.Fatalf("ip literal target = %s:%d, want 203.0.113.7:25565", ip.DialHost, ip.DialPort)
	}
}
