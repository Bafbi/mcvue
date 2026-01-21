import { version } from "../package.json";
import { loadListerConfig, resolveConfigPath } from "./config";
import { initLogger } from "./logger";
import { buildSources, runOnce, startService } from "./service";

const parseArgs = (args: string[]) => {
	const result: {
		configPath?: string;
		once?: boolean;
		verbose?: number;
		otlpEndpoint?: string;
	} = {};
	for (const arg of args) {
		if (arg.startsWith("--config=")) {
			result.configPath = arg.split("=")[1];
			continue;
		}
		if (arg === "--once") {
			result.once = true;
			continue;
		}
		if (arg.startsWith("--otlp-endpoint=")) {
			result.otlpEndpoint = arg.split("=")[1];
			continue;
		}
		if (arg.startsWith("-v") && arg.length > 1) {
			result.verbose = arg.length - 1;
		}
	}
	return result;
};

const main = async () => {
	const args = Bun.argv.slice(2);
	const parsed = parseArgs(args);
	const configPath = parsed.configPath ?? resolveConfigPath(args);
	const config = await loadListerConfig(configPath);
	const serviceName = config.service?.name ?? "lister";
	const otlpEndpoint =
		parsed.otlpEndpoint ?? process.env.OTEL_EXPORTER_OTLP_ENDPOINT;
	const logger = initLogger({
		serviceName,
		serviceVersion: version,
		endpoint: otlpEndpoint,
		stdoutLevel: parsed.verbose ?? 0,
	});
	logger.info("Lister service starting", {
		configPath,
		serviceName,
		otlpEndpoint,
		once: Boolean(parsed.once),
	});
	const sources = buildSources(config.defaults, config.sources);
	if (sources.length === 0) {
		throw new Error("No enabled sources configured.");
	}
	logger.info("Sources resolved", {
		total: sources.length,
		sources: sources.map((source) => source.id),
	});
	if (parsed.once) {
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
	await main();
} catch (error) {
	const message = error instanceof Error ? error.message : String(error);
	process.stderr.write(`Lister failed: ${message}\n`);
	process.exit(1);
}
