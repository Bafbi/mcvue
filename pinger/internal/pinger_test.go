package pinger

import (
	"testing"
	"time"
)

func TestSplitAddress(t *testing.T) {
	cases := []struct {
		name        string
		address     string
		port        int
		wantHost    string
		wantPort    int
		wantHasPort bool
		wantErr     bool
		wantErrText string
	}{
		{
			name:        "host and port",
			address:     "localhost:25565",
			wantHost:    "localhost",
			wantPort:    25565,
			wantHasPort: true,
		},
		{
			name:        "host only",
			address:     "example.com",
			port:        25566,
			wantHost:    "example.com",
			wantPort:    25566,
			wantHasPort: true,
		},
		{
			name:        "host only with default port",
			address:     "example.com",
			wantHost:    "example.com",
			wantPort:    25565,
			wantHasPort: false,
		},
		{
			name:        "bracketed IPv6 with port",
			address:     "[::1]:25565",
			wantHost:    "::1",
			wantPort:    25565,
			wantHasPort: true,
		},
		{
			name:        "bracketed IPv6 with custom port",
			address:     "[2001:db8::1]:25570",
			wantHost:    "2001:db8::1",
			wantPort:    25570,
			wantHasPort: true,
		},
		{
			name:        "bare IPv6 with default port",
			address:     "::1",
			wantHost:    "::1",
			wantPort:    25565,
			wantHasPort: false,
		},
		{
			name:        "port precedence: explicit port wins over flag",
			address:     "example.com:25570",
			port:        9999,
			wantHost:    "example.com",
			wantPort:    25570,
			wantHasPort: true,
		},
		{
			name:        "missing address",
			address:     "",
			wantErr:     true,
			wantErrText: "server address is required",
		},
		{
			name:    "non-numeric port",
			address: "example.com:abc",
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, port, hasPort, err := splitAddress(tc.address, tc.port)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				if tc.wantErrText != "" && err.Error() != tc.wantErrText {
					t.Fatalf("error = %q, want %q", err.Error(), tc.wantErrText)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if host != tc.wantHost {
				t.Fatalf("host = %q, want %q", host, tc.wantHost)
			}
			if port != tc.wantPort {
				t.Fatalf("port = %d, want %d", port, tc.wantPort)
			}
			if hasPort != tc.wantHasPort {
				t.Fatalf("hasPort = %v, want %v", hasPort, tc.wantHasPort)
			}
		})
	}
}

func TestNextBackoff(t *testing.T) {
	cfg := ServerConfig{
		BackoffMultiplier: 2,
		BackoffMax:        Duration(30 * time.Second),
	}

	cases := []struct {
		name     string
		current  time.Duration
		wantNext time.Duration
	}{
		{
			name:     "increases",
			current:  2 * time.Second,
			wantNext: 4 * time.Second,
		},
		{
			name:     "caps at max",
			current:  20 * time.Second,
			wantNext: 30 * time.Second,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := nextBackoff(tc.current, cfg); got != tc.wantNext {
				t.Fatalf("nextBackoff(%s) = %s, want %s", tc.current, got, tc.wantNext)
			}
		})
	}
}
