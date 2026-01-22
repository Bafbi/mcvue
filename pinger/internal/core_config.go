package pinger

// CoreConfig holds runtime configuration from flags and environment variables.
// This is separate from the file-based Config which defines servers and defaults.
type CoreConfig struct {
	// ConfigPath is the path to the TOML config file for service usage config.
	ConfigPath string

	// OtlpEndpoint is the OTLP collector endpoint for telemetry.
	// Falls back to OTEL_EXPORTER_OTLP_ENDPOINT if empty.
	OtlpEndpoint string

	// Once runs one ping iteration and exits.
	Once bool

	// Verbosity controls console log output level.
	// 0 = silent, 1 = errors, 2 = warnings, 3 = info, 4 = debug.
	Verbosity int
}
