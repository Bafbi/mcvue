package pinger

import (
	"os"
	"testing"
)

func setEnv(t *testing.T, key, value string) {
	t.Helper()
	if value == "" {
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unsetenv %s: %v", key, err)
		}
		return
	}
	if err := os.Setenv(key, value); err != nil {
		t.Fatalf("setenv %s: %v", key, err)
	}
}

func TestResolveOTLP(t *testing.T) {
	cases := []struct {
		name         string
		flagEndpoint string
		envEndpoint  string
		envInsecure  string
		wantEndpoint string
		wantInsecure bool
	}{
		{
			name:         "flag wins over env",
			flagEndpoint: "https://collector.example.com:4317",
			envEndpoint:  "http://ignored.example.com:4317",
			wantEndpoint: "collector.example.com:4317",
			wantInsecure: false,
		},
		{
			name:         "env endpoint used when flag empty",
			envEndpoint:  "otlp.example.com:4317",
			wantEndpoint: "otlp.example.com:4317",
			wantInsecure: false,
		},
		{
			name:         "default when nothing set",
			wantEndpoint: "localhost:4317",
			wantInsecure: true,
		},
		{
			name:         "https scheme forces TLS",
			flagEndpoint: "https://collector.example.com:4317",
			wantEndpoint: "collector.example.com:4317",
			wantInsecure: false,
		},
		{
			name:         "http scheme stays insecure",
			flagEndpoint: "http://collector.example.com:4317",
			wantEndpoint: "collector.example.com:4317",
			wantInsecure: true,
		},
		{
			name:         "plain endpoint defaults to TLS",
			flagEndpoint: "collector.example.com:4317",
			wantEndpoint: "collector.example.com:4317",
			wantInsecure: false,
		},
		{
			name:         "insecure=true with plain endpoint",
			flagEndpoint: "collector.example.com:4317",
			envInsecure:  "true",
			wantEndpoint: "collector.example.com:4317",
			wantInsecure: true,
		},
		{
			name:         "insecure=false forces TLS",
			flagEndpoint: "collector.example.com:4317",
			envInsecure:  "false",
			wantEndpoint: "collector.example.com:4317",
			wantInsecure: false,
		},
		{
			name:         "https scheme wins over insecure=true",
			flagEndpoint: "https://collector.example.com:4317",
			envInsecure:  "true",
			wantEndpoint: "collector.example.com:4317",
			wantInsecure: false,
		},
		{
			name:         "http scheme wins over insecure=false",
			flagEndpoint: "http://collector.example.com:4317",
			envInsecure:  "false",
			wantEndpoint: "collector.example.com:4317",
			wantInsecure: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setEnv(t, "OTEL_EXPORTER_OTLP_ENDPOINT", tc.envEndpoint)
			setEnv(t, "OTEL_EXPORTER_OTLP_INSECURE", tc.envInsecure)
			t.Cleanup(func() {
				_ = os.Unsetenv("OTEL_EXPORTER_OTLP_ENDPOINT")
				_ = os.Unsetenv("OTEL_EXPORTER_OTLP_INSECURE")
			})

			got := resolveOTLP(tc.flagEndpoint)
			if got.endpoint != tc.wantEndpoint {
				t.Fatalf("endpoint = %q, want %q", got.endpoint, tc.wantEndpoint)
			}
			if got.insecure != tc.wantInsecure {
				t.Fatalf("insecure = %v, want %v", got.insecure, tc.wantInsecure)
			}
		})
	}
}
