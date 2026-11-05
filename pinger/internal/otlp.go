package pinger

import (
	"os"
	"strconv"
	"strings"
)

// otlpConfig holds the resolved OTLP gRPC exporter destination.
type otlpConfig struct {
	// endpoint is the host:port of the OTLP collector (no URL scheme).
	endpoint string
	// insecure selects plaintext gRPC. When false, TLS is used.
	insecure bool
}

// resolveOTLP determines the OTLP gRPC endpoint and transport security.
//
// Only the gRPC OTLP protocol is supported (no HTTP exporter). Endpoint
// precedence: the flag value (which itself honors PINGER_OTLP_ENDPOINT via
// Viper) wins over OTEL_EXPORTER_OTLP_ENDPOINT, which wins over the localhost
// default. Following the OTLP specification, an explicit scheme-less endpoint
// uses TLS unless OTEL_EXPORTER_OTLP_INSECURE=true. http:// forces plaintext,
// https:// forces TLS, and the insecure environment variable overrides either
// scheme.
func resolveOTLP(flagEndpoint string) otlpConfig {
	endpoint := flagEndpoint
	if endpoint == "" {
		endpoint = os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	}

	if endpoint == "" {
		// The OTLP default endpoint is plaintext localhost.
		return otlpConfig{endpoint: "localhost:4317", insecure: true}
	}

	// An explicit scheme always wins over the insecure environment variable;
	// only a scheme-less endpoint consults OTEL_EXPORTER_OTLP_INSECURE.
	insecure := false
	hasScheme := false
	switch {
	case strings.HasPrefix(endpoint, "https://"):
		hasScheme = true
		insecure = false
		endpoint = strings.TrimPrefix(endpoint, "https://")
	case strings.HasPrefix(endpoint, "http://"):
		hasScheme = true
		insecure = true
		endpoint = strings.TrimPrefix(endpoint, "http://")
	}

	if !hasScheme {
		if raw, ok := os.LookupEnv("OTEL_EXPORTER_OTLP_INSECURE"); ok {
			if parsed, err := strconv.ParseBool(raw); err == nil {
				insecure = parsed
			}
		}
	}

	return otlpConfig{endpoint: endpoint, insecure: insecure}
}
