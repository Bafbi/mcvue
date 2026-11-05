import { Command } from "commander";
import { version } from "../package.json";
import { loadListerConfig } from "./config";
import {
  buildCoreConfig,
  type CoreConfig,
  type EnvParseIssue,
  extractVerbosityFromArgv,
  parseEnvConfig,
} from "./coreConfig";
import { initLogger, isOtlpInsecure, normalizeOtlpEndpoint } from "./logger";
import { startTargetServer } from "./server";
import { buildSources, runOnce, startService } from "./service";
import { TargetStore } from "./targets";

const verbosityResult = extractVerbosityFromArgv(process.argv.slice(2));

const reportEnvIssues = (issues: EnvParseIssue[]): void => {
  for (const issue of issues) {
    process.stderr.write(
      `[WARN] LISTER env: ${issue.variable}=${issue.value} is invalid: ${issue.message}\n`,
    );
  }
};

const program = new Command();

program
  .name("lister")
  .description(
    `Lister scrapes Minecraft server lists to collect server information.

Flags and environment variables control runtime behavior (service core).
The config file defines sources and defaults (service usage).

Environment variables use LISTER_ prefix (e.g., LISTER_CONFIG, LISTER_OTLP_ENDPOINT).
Flags override environment variables.`,
  )
  .version(version)
  .option(
    "-c, --config <path>",
    "Path to config file (sources and defaults)",
    undefined,
  )
  .option(
    "--otlp-endpoint <endpoint>",
    "OTLP collector endpoint (falls back to OTEL_EXPORTER_OTLP_ENDPOINT)",
    undefined,
  )
  .option("--once", "Run one scrape iteration and exit", undefined)
  // Verbosity is extracted from argv ahead of commander (see main) so that the
  // count-style `-v`, `-vv`, `-vvv`, `-vvvv` and the explicit `--verbosity <0-4>`
  // forms coexist with the legacy `-v <0-4>` form. These options are registered
  // here only to surface the flags in `--help`.
  .option(
    "-v, --verbose",
    "increase verbosity (repeatable: -v, -vv, -vvv, -vvvv)",
  )
  .option("--verbosity <level>", "explicit verbosity level (0-4)")
  .action(async (options) => {
    const flagConfig: Partial<CoreConfig> = {
      configPath: options.config,
      otlpEndpoint: options.otlpEndpoint,
      once: options.once,
      verbosity: verbosityResult.level,
    };

    const envConfig = parseEnvConfig();
    reportEnvIssues(envConfig.issues);
    const coreConfig = buildCoreConfig(flagConfig, envConfig.values);

    await runLister(coreConfig);
  });

const runLister = async (coreConfig: CoreConfig): Promise<void> => {
  const config = await loadListerConfig(coreConfig.configPath);
  const serviceName =
    process.env.OTEL_SERVICE_NAME || config.service?.name || "lister";

  // OTLP endpoint precedence: flag/LISTER > OTEL_EXPORTER_OTLP_ENDPOINT.
  const rawEndpoint =
    coreConfig.otlpEndpoint || process.env.OTEL_EXPORTER_OTLP_ENDPOINT;
  const otlpEndpoint = normalizeOtlpEndpoint(rawEndpoint, isOtlpInsecure());

  const logger = initLogger({
    serviceName,
    serviceVersion: version,
    endpoint: otlpEndpoint,
    stdoutLevel: coreConfig.verbosity,
  });

  logger.info("Lister service starting", {
    configPath: coreConfig.configPath,
    serviceName,
    otlpEndpoint,
    once: coreConfig.once,
  });

  const sources = buildSources(config.defaults, config.sources);
  if (sources.length === 0) {
    throw new Error("No enabled sources configured.");
  }

  logger.info("Sources resolved", {
    total: sources.length,
    sources: sources.map((source) => source.id),
  });

  const targetStore = new TargetStore();
  const onEntries = (
    sourceId: string,
    entries: Parameters<TargetStore["update"]>[1],
  ) => {
    targetStore.update(sourceId, entries);
  };

  if (coreConfig.once) {
    let allOk = true;
    for (const source of sources) {
      const ok = await runOnce(logger, source, onEntries);
      if (!ok) {
        allOk = false;
      }
    }
    logger.info("Lister run complete");
    await logger.shutdown();
    if (!allOk) {
      process.exitCode = 1;
    }
    return;
  }

  const httpPortRaw = process.env.LISTER_HTTP_PORT ?? "8080";
  const httpPort = Number.parseInt(httpPortRaw, 10);
  if (!Number.isInteger(httpPort) || httpPort < 1 || httpPort > 65535) {
    throw new Error(`Invalid LISTER_HTTP_PORT: ${httpPortRaw}`);
  }
  const targetServer = startTargetServer({
    store: targetStore,
    port: httpPort,
    hostname: process.env.LISTER_HTTP_HOST ?? "0.0.0.0",
  });
  logger.info("Lister target API listening", { port: httpPort });

  const service = startService(logger, sources, onEntries);

  const handleSignal = async (signal: string) => {
    logger.info("Lister shutdown requested", { signal });
    service.stop();
    await targetServer.stop();
    await logger.shutdown();
    process.exit(0);
  };

  process.on("SIGINT", () => handleSignal("SIGINT"));
  process.on("SIGTERM", () => handleSignal("SIGTERM"));
};

const main = async (): Promise<void> => {
  if (verbosityResult.error !== undefined) {
    process.stderr.write(`Lister failed: ${verbosityResult.error}\n`);
    process.exit(1);
  }
  await program.parseAsync(verbosityResult.rest, { from: "user" });
};

try {
  await main();
} catch (error) {
  const message = error instanceof Error ? error.message : String(error);
  process.stderr.write(`Lister failed: ${message}\n`);
  process.exit(1);
}
