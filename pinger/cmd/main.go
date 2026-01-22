package main

import (
	"fmt"
	"os"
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
		SilenceUsage: true,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return bindViperFlags(cmd)
		},
		Run: func(cmd *cobra.Command, args []string) {
			cfg.ConfigPath = viper.GetString("config")
			cfg.OtlpEndpoint = viper.GetString("otlp-endpoint")
			cfg.Once = viper.GetBool("once")
			cfg.Verbosity = viper.GetInt("verbosity")

			pinger.Run(cfg)
		},
	}

	// Define flags
	cmd.Flags().StringP("config", "c", "pinger.toml", "Path to config file (servers and defaults)")
	cmd.Flags().String("otlp-endpoint", "", "OTLP collector endpoint (falls back to OTEL_EXPORTER_OTLP_ENDPOINT)")
	cmd.Flags().Bool("once", false, "Run one ping iteration and exit")
	cmd.Flags().IntP("verbosity", "v", 1, "Console log verbosity (0=silent, 1=errors, 2=warnings, 3=info, 4=debug)")

	return cmd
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
	if err := viper.BindPFlag("verbosity", cmd.Flags().Lookup("verbosity")); err != nil {
		return err
	}

	return nil
}
