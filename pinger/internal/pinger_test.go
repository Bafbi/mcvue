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
		wantErr     bool
		wantErrText string
	}{
		{
			name:     "host and port",
			address:  "localhost:25565",
			wantHost: "localhost",
			wantPort: 25565,
		},
		{
			name:     "host only",
			address:  "example.com",
			port:     25566,
			wantHost: "example.com",
			wantPort: 25566,
		},
		{
			name:        "missing address",
			address:     "",
			wantErr:     true,
			wantErrText: "server address is required",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, port, err := splitAddress(tc.address, tc.port)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				if err.Error() != tc.wantErrText {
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
