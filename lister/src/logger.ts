import type { Counter, Histogram } from "@opentelemetry/api";
import { metrics } from "@opentelemetry/api";
import type { Logger } from "@opentelemetry/api-logs";
import { logs, SeverityNumber } from "@opentelemetry/api-logs";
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
  ATTR_SERVICE_NAME,
  ATTR_SERVICE_VERSION,
} from "@opentelemetry/semantic-conventions";
import { registerMetrics } from "./metrics";

export type LoggerOptions = {
  serviceName: string;
  serviceVersion: string;
  endpoint?: string;
  stdoutLevel?: number;
};

export type AppLogger = {
  logger: Logger;
  stdoutLevel: number;
  debug: (message: string, attributes?: Record<string, unknown>) => void;
  info: (message: string, attributes?: Record<string, unknown>) => void;
  warn: (message: string, attributes?: Record<string, unknown>) => void;
  error: (message: string, attributes?: Record<string, unknown>) => void;
  shutdown: () => Promise<void>;
};

export type ListerMetrics = {
  scraperJobsTotal: Counter;
  scraperEntriesFound: Counter;
  scraperJobDurationSeconds: Histogram;
  httpRequestsTotal: Counter;
};

export const initLogger = (options: LoggerOptions): AppLogger => {
  const resource = resourceFromAttributes({
    [ATTR_SERVICE_NAME]: options.serviceName,
    [ATTR_SERVICE_VERSION]: options.serviceVersion,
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
  const stdoutLevel = options.stdoutLevel ?? 0;
  const shouldWrite = (severityNumber: SeverityNumber): boolean => {
    const level = stdoutLevel;
    if (level >= 4) {
      return true;
    }
    if (level === 3) {
      return severityNumber >= SeverityNumber.INFO;
    }
    if (level === 2) {
      return severityNumber >= SeverityNumber.WARN;
    }
    if (level === 1) {
      return severityNumber >= SeverityNumber.ERROR;
    }
    return false;
  };
  const emit = (
    severityNumber: SeverityNumber,
    severityText: string,
    message: string,
    attributes?: Record<string, unknown>,
  ): void => {
    logger.emit({
      severityNumber,
      severityText,
      body: message,
      attributes,
    });
    if (shouldWrite(severityNumber)) {
      const stream =
        severityNumber >= SeverityNumber.ERROR
          ? process.stderr
          : process.stdout;
      const payload = attributes ? ` ${JSON.stringify(attributes)}` : "";
      stream.write(`[${severityText}] ${message}${payload}\n`);
    }
  };
  return {
    logger,
    stdoutLevel,
    debug: (message, attributes) =>
      emit(SeverityNumber.DEBUG, "DEBUG", message, attributes),
    info: (message, attributes) =>
      emit(SeverityNumber.INFO, "INFO", message, attributes),
    warn: (message, attributes) =>
      emit(SeverityNumber.WARN, "WARN", message, attributes),
    error: (message, attributes) =>
      emit(SeverityNumber.ERROR, "ERROR", message, attributes),
    shutdown: async () => {
      await meterProvider.shutdown();
      await provider.shutdown();
    },
  };
};
