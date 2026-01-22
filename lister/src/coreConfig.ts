import { z } from "zod";

/**
 * CoreConfig holds runtime configuration from flags and environment variables.
 * This is separate from the file-based config which defines sources and defaults.
 */
export type CoreConfig = {
  /** Path to the TOML config file for service usage config. */
  configPath: string;
  /** OTLP collector endpoint for telemetry. Falls back to OTEL_EXPORTER_OTLP_ENDPOINT if empty. */
  otlpEndpoint: string;
  /** Run one scrape iteration and exit. */
  once: boolean;
  /** Console log verbosity (0=silent, 1=errors, 2=warnings, 3=info, 4=debug). */
  verbosity: number;
};

/** Zod schema for parsing LISTER_ prefixed environment variables. */
const envSchema = z.object({
  LISTER_CONFIG: z.string().optional(),
  LISTER_OTLP_ENDPOINT: z.string().optional(),
  LISTER_ONCE: z
    .string()
    .optional()
    .transform((val) => val === "true" || val === "1"),
  LISTER_VERBOSITY: z
    .string()
    .optional()
    .transform((val) => (val ? Number.parseInt(val, 10) : undefined))
    .pipe(z.number().int().min(0).max(4).optional()),
});

/** Default values for CoreConfig. */
const defaults: CoreConfig = {
  configPath: "lister.config.toml",
  otlpEndpoint: "",
  once: false,
  verbosity: 1,
};

/**
 * Parse environment variables with LISTER_ prefix.
 * Returns partial config from env; use with flag values to build full CoreConfig.
 */
export const parseEnvConfig = (): Partial<CoreConfig> => {
  const result = envSchema.safeParse(process.env);
  if (!result.success) {
    return {};
  }
  const env = result.data;
  return {
    configPath: env.LISTER_CONFIG,
    otlpEndpoint: env.LISTER_OTLP_ENDPOINT,
    once: env.LISTER_ONCE || undefined,
    verbosity: env.LISTER_VERBOSITY,
  };
};

/**
 * Build CoreConfig from flags and environment.
 * Flags override env vars; env vars override defaults.
 */
export const buildCoreConfig = (
  flags: Partial<CoreConfig>,
  env: Partial<CoreConfig>,
): CoreConfig => {
  return {
    configPath: flags.configPath ?? env.configPath ?? defaults.configPath,
    otlpEndpoint:
      flags.otlpEndpoint ?? env.otlpEndpoint ?? defaults.otlpEndpoint,
    once: flags.once ?? env.once ?? defaults.once,
    verbosity: flags.verbosity ?? env.verbosity ?? defaults.verbosity,
  };
};
