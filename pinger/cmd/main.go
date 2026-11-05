package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	pinger "github.com/bafbi/mcvue/pinger/internal"
)

func main() {
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var cfg pinger.CoreConfig

	cmd := &cobra.Command{
		Use:   "pinger",
		Short: "Minecraft server pinger service",
		Long: `Pinger monitors Minecraft servers by pinging them to check status, latency, and player counts.

Flags and environment variables control runtime behavior (service core).
The config file defines servers and defaults (service usage).

Environment variables use PINGER_ prefix (e.g., PINGER_CONFIG, PINGER_OTLP_ENDPOINT).
Flags override environment variables.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return bindViperFlags(cmd)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg.ConfigPath = viper.GetString("config")
			cfg.OtlpEndpoint = viper.GetString("otlp-endpoint")
			cfg.Once = viper.GetBool("once")

			verbosity, err := resolveVerbosity(cmd)
			if err != nil {
				return err
			}
			cfg.Verbosity = verbosity

			return pinger.Run(cfg)
		},
	}

	// Define flags
	cmd.Flags().StringP("config", "c", "pinger.toml", "Path to config file (servers and defaults)")
	cmd.Flags().String("otlp-endpoint", "", "OTLP gRPC collector endpoint (falls back to PINGER_OTLP_ENDPOINT, then OTEL_EXPORTER_OTLP_ENDPOINT)")
	cmd.Flags().Bool("once", false, "Run one ping iteration and exit")
	cmd.Flags().CountP("verbose", "v", "Console log verbosity; repeat for more detail (-v, -vv, -vvv, -vvvv)")
	cmd.Flags().Int("verbosity", pinger.VerbosityDefault, "Explicit console log verbosity (0=silent, 1=errors, 2=warnings, 3=info, 4=debug)")

	return cmd
}

// resolveVerbosity combines the -v count flag and the --verbosity numeric flag.
// The numeric flag wins when explicitly set; otherwise the count flag is used.
func resolveVerbosity(cmd *cobra.Command) (int, error) {
	verbosity := pinger.VerbosityDefault

	if cmd.Flags().Changed("verbosity") {
		value, err := cmd.Flags().GetInt("verbosity")
		if err != nil {
			return 0, err
		}
		verbosity = value
	} else if cmd.Flags().Changed("verbose") {
		value, err := cmd.Flags().GetCount("verbose")
		if err != nil {
			return 0, err
		}
		verbosity = value
	} else if raw, ok := os.LookupEnv("PINGER_VERBOSITY"); ok {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return 0, fmt.Errorf("invalid PINGER_VERBOSITY %q: %w", raw, err)
		}
		verbosity = value
	}

	if err := pinger.ValidateVerbosity(verbosity); err != nil {
		return 0, err
	}
	return verbosity, nil
}

func bindViperFlags(cmd *cobra.Command) error {
	viper.SetEnvPrefix("PINGER")
	viper.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	viper.AutomaticEnv()

	// Bind each flag to Viper so flags override env vars
	if err := viper.BindPFlag("config", cmd.Flags().Lookup("config")); err != nil {
		return err
	}
	if err := viper.BindPFlag("otlp-endpoint", cmd.Flags().Lookup("otlp-endpoint")); err != nil {
		return err
	}
	if err := viper.BindPFlag("once", cmd.Flags().Lookup("once")); err != nil {
		return err
	}

	return nil
}
