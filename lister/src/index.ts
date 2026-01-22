import { Command } from "commander";
import { version } from "../package.json";
import { loadListerConfig } from "./config";
import { buildCoreConfig, type CoreConfig, parseEnvConfig } from "./coreConfig";
import { initLogger } from "./logger";
import { buildSources, runOnce, startService } from "./service";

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
  .option(
    "-v, --verbosity <level>",
    "Console log verbosity (0=silent, 1=errors, 2=warnings, 3=info, 4=debug)",
    undefined,
  )
  .action(async (options) => {
    const flagConfig: Partial<CoreConfig> = {
      configPath: options.config,
      otlpEndpoint: options.otlpEndpoint,
      once: options.once,
      verbosity:
        options.verbosity !== undefined
          ? Number.parseInt(options.verbosity, 10)
          : undefined,
    };

    const envConfig = parseEnvConfig();
    const coreConfig = buildCoreConfig(flagConfig, envConfig);

    await runLister(coreConfig);
  });

const runLister = async (coreConfig: CoreConfig) => {
  const config = await loadListerConfig(coreConfig.configPath);
  const serviceName = config.service?.name ?? "lister";

  // OTLP endpoint: core config > OTEL env var
  const otlpEndpoint =
    coreConfig.otlpEndpoint || process.env.OTEL_EXPORTER_OTLP_ENDPOINT;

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

  if (coreConfig.once) {
    for (const source of sources) {
      await runOnce(logger, source);
    }
    logger.info("Lister run complete");
    await logger.shutdown();
    return;
  }

  const service = startService(logger, sources);

  const handleSignal = async (signal: string) => {
    logger.info("Lister shutdown requested", { signal });
    service.stop();
    await logger.shutdown();
    process.exit(0);
  };

  process.on("SIGINT", () => handleSignal("SIGINT"));
  process.on("SIGTERM", () => handleSignal("SIGTERM"));
};

try {
  await program.parseAsync(process.argv);
} catch (error) {
  const message = error instanceof Error ? error.message : String(error);
  process.stderr.write(`Lister failed: ${message}\n`);
  process.exit(1);
}
