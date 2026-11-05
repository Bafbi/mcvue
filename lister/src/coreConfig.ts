import { z } from "zod";

/**
 * CoreConfig holds runtime configuration from flags and environment variables.
 * This is separate from the file-based config which defines sources and defaults.
 */
export type CoreConfig = {
  /** Path to the TOML config file for service usage config. */
  configPath: string;
  /** OTLP collector endpoint for telemetry. */
  otlpEndpoint: string;
  /** Run one scrape iteration and exit. */
  once: boolean;
  /** Console log verbosity (0=silent, 1=errors, 2=warnings, 3=info, 4=debug). */
  verbosity: number;
};

/** Default values for CoreConfig. */
const defaults: CoreConfig = {
  configPath: "lister.config.toml",
  otlpEndpoint: "",
  once: false,
  verbosity: 1,
};

/**
 * Parse and validate a verbosity level string. Returns undefined when invalid.
 * Only a plain non-negative integer in the 0-4 range is accepted.
 */
export const parseVerbosityLevel = (raw: string): number | undefined => {
  const trimmed = raw.trim();
  if (!/^\d+$/.test(trimmed)) {
    return undefined;
  }
  const parsed = Number.parseInt(trimmed, 10);
  if (Number.isNaN(parsed) || parsed < 0 || parsed > 4) {
    return undefined;
  }
  return parsed;
};

/** Zod schema for a boolean-ish LISTER_ONCE value. */
const onceSchema = z.preprocess(
  (value) => (typeof value === "string" ? value.trim().toLowerCase() : value),
  z
    .enum(["true", "false", "1", "0"])
    .transform((value) => value === "true" || value === "1"),
);

/** Parse and validate a LISTER_ONCE value. Returns undefined when invalid. */
export const parseOnce = (raw: string): boolean | undefined => {
  const result = onceSchema.safeParse(raw);
  return result.success ? result.data : undefined;
};

export type EnvParseIssue = {
  variable: string;
  value: string;
  message: string;
};

export type EnvParseResult = {
  values: Partial<CoreConfig>;
  issues: EnvParseIssue[];
};

/**
 * Parse LISTER_* environment variables independently. An invalid value for one
 * variable is reported as an issue but never discards the other valid values.
 */
export const parseEnvConfig = (
  env: NodeJS.ProcessEnv = process.env,
): EnvParseResult => {
  const issues: EnvParseIssue[] = [];
  const values: Partial<CoreConfig> = {};

  if (env.LISTER_CONFIG !== undefined && env.LISTER_CONFIG !== "") {
    values.configPath = env.LISTER_CONFIG;
  }

  if (
    env.LISTER_OTLP_ENDPOINT !== undefined &&
    env.LISTER_OTLP_ENDPOINT !== ""
  ) {
    values.otlpEndpoint = env.LISTER_OTLP_ENDPOINT;
  }

  if (env.LISTER_ONCE !== undefined && env.LISTER_ONCE !== "") {
    const parsed = parseOnce(env.LISTER_ONCE);
    if (parsed === undefined) {
      issues.push({
        variable: "LISTER_ONCE",
        value: env.LISTER_ONCE,
        message: "expected true/false or 1/0",
      });
    } else {
      values.once = parsed;
    }
  }

  if (env.LISTER_VERBOSITY !== undefined && env.LISTER_VERBOSITY !== "") {
    const parsed = parseVerbosityLevel(env.LISTER_VERBOSITY);
    if (parsed === undefined) {
      issues.push({
        variable: "LISTER_VERBOSITY",
        value: env.LISTER_VERBOSITY,
        message: "expected an integer 0-4",
      });
    } else {
      values.verbosity = parsed;
    }
  }

  return { values, issues };
};

const COUNT_SHORT = /^-v+$/;
const EXPLICIT_SHORT = /^-v(\d+)$/;
const EXPLICIT_LONG = /^--verbosity=(.+)$/;
const INTEGER = /^\d+$/;

export type VerbosityResult = {
  /** Resolved verbosity level when a valid flag was supplied. */
  level?: number;
  /** Validation error for an explicit level that was out of range. */
  error?: string;
  /** argv with every verbosity token removed. */
  rest: string[];
};

/**
 * Extract verbosity from raw argv, leaving all other tokens untouched.
 *
 * Supported forms:
 * - `-v`, `-vv`, `-vvv`, `-vvvv`, `--verbose` (count style; the verbosity equals
 *   the number of `v` flags, floored at the default of 1 and capped at 4).
 * - `--verbosity <0-4>` and `--verbosity=<0-4>` (explicit).
 * - `-v3` and `-v <0-4>` (backward-compatible explicit).
 */
export const extractVerbosityFromArgv = (argv: string[]): VerbosityResult => {
  let count = 0;
  let explicit: number | undefined;
  let error: string | undefined;
  const rest: string[] = [];

  for (let i = 0; i < argv.length; i += 1) {
    const token = argv[i];

    if (token === "--") {
      rest.push(...argv.slice(i));
      break;
    }

    if (token === "--verbosity") {
      const value = argv[i + 1];
      if (value === undefined) {
        error = "--verbosity requires a value (0-4)";
        rest.push(token);
        continue;
      }
      const parsed = parseVerbosityLevel(value);
      if (parsed === undefined) {
        error = `Invalid verbosity level: ${value} (expected 0-4)`;
      } else {
        explicit = parsed;
      }
      i += 1;
      continue;
    }

    const longMatch = EXPLICIT_LONG.exec(token);
    if (longMatch) {
      const value = longMatch[1];
      const parsed = parseVerbosityLevel(value);
      if (parsed === undefined) {
        error = `Invalid verbosity level: ${value} (expected 0-4)`;
      } else {
        explicit = parsed;
      }
      continue;
    }

    if (token === "--verbose") {
      count += 1;
      continue;
    }

    const shortExplicit = EXPLICIT_SHORT.exec(token);
    if (shortExplicit) {
      const value = shortExplicit[1];
      const parsed = parseVerbosityLevel(value);
      if (parsed === undefined) {
        error = `Invalid verbosity level: ${value} (expected 0-4)`;
      } else {
        explicit = parsed;
      }
      continue;
    }

    if (COUNT_SHORT.test(token)) {
      const next = argv[i + 1];
      // Backward-compatible explicit form: `-v <level>`.
      if (token === "-v" && next !== undefined && INTEGER.test(next)) {
        const parsed = parseVerbosityLevel(next);
        if (parsed === undefined) {
          error = `Invalid verbosity level: ${next} (expected 0-4)`;
        } else {
          explicit = parsed;
        }
        i += 1;
        continue;
      }
      count += token.length - 1;
      continue;
    }

    rest.push(token);
  }

  if (error !== undefined) {
    return { error, rest };
  }
  if (explicit !== undefined) {
    return { level: explicit, rest };
  }
  if (count > 0) {
    return { level: Math.min(Math.max(count, 1), 4), rest };
  }
  return { rest };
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
