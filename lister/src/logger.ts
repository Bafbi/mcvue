import type { Counter, Histogram } from "@opentelemetry/api";
import { metrics } from "@opentelemetry/api";
import { logs } from "@opentelemetry/api-logs";
import { OTLPLogExporter } from "@opentelemetry/exporter-logs-otlp-grpc";
import { OTLPMetricExporter } from "@opentelemetry/exporter-metrics-otlp-grpc";
import { resourceFromAttributes } from "@opentelemetry/resources";
import {
	BatchLogRecordProcessor,
	LoggerProvider,
} from "@opentelemetry/sdk-logs";
import {
	MeterProvider,
	PeriodicExportingMetricReader,
} from "@opentelemetry/sdk-metrics";
import {
	SEMRESATTRS_SERVICE_NAME,
	SEMRESATTRS_SERVICE_VERSION,
} from "@opentelemetry/semantic-conventions";
import { registerMetrics } from "./metrics";

export type LoggerOptions = {
	serviceName: string;
	serviceVersion: string;
	endpoint?: string;
	verbose?: boolean;
};

export type ListerMetrics = {
	scraperJobsTotal: Counter;
	scraperEntriesFound: Counter;
	scraperJobDurationSeconds: Histogram;
	httpRequestsTotal: Counter;
};

export const initLogger = (options: LoggerOptions) => {
	const resource = resourceFromAttributes({
		[SEMRESATTRS_SERVICE_NAME]: options.serviceName,
		[SEMRESATTRS_SERVICE_VERSION]: options.serviceVersion,
	});
	const exporter = new OTLPLogExporter(
		options.endpoint ? { url: options.endpoint } : {},
	);
	const provider = new LoggerProvider({
		resource,
		processors: [new BatchLogRecordProcessor(exporter)],
	});
	const metricExporter = new OTLPMetricExporter(
		options.endpoint ? { url: options.endpoint } : {},
	);
	const metricReader = new PeriodicExportingMetricReader({
		exporter: metricExporter,
	});
	const meterProvider = new MeterProvider({
		resource,
		readers: [metricReader],
	});
	metrics.setGlobalMeterProvider(meterProvider);
	const meter = metrics.getMeter(options.serviceName, options.serviceVersion);
	const metricSet: ListerMetrics = {
		scraperJobsTotal: meter.createCounter("scraper_jobs_total"),
		scraperEntriesFound: meter.createCounter("scraper_entries_found"),
		scraperJobDurationSeconds: meter.createHistogram(
			"scraper_job_duration_seconds",
			{ unit: "s" },
		),
		httpRequestsTotal: meter.createCounter("http_requests_total"),
	};
	registerMetrics(metricSet);
	logs.setGlobalLoggerProvider(provider);
	const logger = logs.getLogger(options.serviceName, options.serviceVersion);
	return {
		logger,
		shutdown: async () => {
			await meterProvider.shutdown();
			await provider.shutdown();
		},
		verbose: Boolean(options.verbose),
	};
};
