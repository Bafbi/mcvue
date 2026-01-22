import type { Logger } from "@opentelemetry/api-logs";
import type { ListerDefaults, ListerSourceConfig } from "./config";
import type { AppLogger, ListerMetrics } from "./logger";
import { getMetrics } from "./metrics";
import { scrapersById } from "./scrapers";
import type { Scraper, ScraperOptions, ServerEntry } from "./types";

export type ServiceLogger = AppLogger & {
  logger: Logger;
};

const resolveMetrics = (): ListerMetrics | null => {
  return getMetrics<ListerMetrics>();
};

const resolveNumber = (
  value: number | undefined,
  fallback: number | undefined,
): number | undefined => {
  return value ?? fallback;
};

const resolveString = (
  value: string | undefined,
  fallback: string | undefined,
): string | undefined => {
  return value ?? fallback;
};

const parseIntervalMs = (value: string): number => {
  const match = value.match(/^(\d+)(ms|s|m|h|d)$/);
  if (!match) {
    throw new Error(`Invalid interval format: ${value}`);
  }
  const amount = Number.parseInt(match[1], 10);
  if (Number.isNaN(amount)) {
    throw new Error(`Invalid interval amount: ${value}`);
  }
  const unit = match[2];
  const multipliers: Record<string, number> = {
    ms: 1,
    s: 1000,
    m: 60_000,
    h: 3_600_000,
    d: 86_400_000,
  };
  return amount * multipliers[unit];
};

const logEntry = (
  service: ServiceLogger,
  sourceId: string,
  entry: ServerEntry,
): void => {
  service.logger.emit({
    severityText: "INFO",
    body: "minecraft.server",
    attributes: {
      source: sourceId,
      name: entry.name,
      url: entry.url,
      ip: entry.ip,
      description: entry.description,
      tags: entry.tags,
      rank: entry.rank,
      votes: entry.votes,
      players_current: entry.players?.current,
      players_max: entry.players?.max,
      access: entry.access,
      sponsored: entry.sponsored,
    },
  });
  service.debug("Scraped server entry", { source: sourceId, entry });
};

const logRunSummary = (
  service: ServiceLogger,
  sourceId: string,
  count: number,
  durationMs: number,
): void => {
  service.logger.emit({
    severityText: "INFO",
    body: "minecraft.scrape.completed",
    attributes: {
      source: sourceId,
      entries: count,
      duration_ms: durationMs,
    },
  });
  service.info("Scrape completed", {
    source: sourceId,
    entries: count,
    durationMs,
  });
};

const logError = (
  service: ServiceLogger,
  sourceId: string,
  error: unknown,
): void => {
  const message = error instanceof Error ? error.message : String(error);
  service.logger.emit({
    severityText: "ERROR",
    body: "minecraft.scrape.failed",
    attributes: {
      source: sourceId,
      error: message,
    },
  });
  service.error("Scrape failed", { source: sourceId, error: message });
};

export type SourceRuntimeConfig = {
  id: string;
  intervalMs: number;
  scraper: Scraper;
  options: ScraperOptions;
};

export const buildSources = (
  defaults: ListerDefaults | undefined,
  sources: ListerSourceConfig[] | undefined,
): SourceRuntimeConfig[] => {
  if (!sources || sources.length === 0) {
    return [];
  }
  return sources
    .filter((source) => source.enabled !== false)
    .map((source) => {
      const scraper = scrapersById.get(source.id);
      if (!scraper) {
        throw new Error(`Unknown source: ${source.id}`);
      }
      const intervalValue = resolveString(
        source.interval,
        defaults?.interval ?? "30m",
      );
      if (!intervalValue) {
        throw new Error(`Missing interval for source: ${source.id}`);
      }
      return {
        id: source.id,
        intervalMs: parseIntervalMs(intervalValue),
        scraper,
        options: {
          maxPages: resolveNumber(source.maxPages, defaults?.maxPages),
          concurrency: resolveNumber(source.concurrency, defaults?.concurrency),
        },
      };
    });
};

export const runOnce = async (
  service: ServiceLogger,
  source: SourceRuntimeConfig,
): Promise<void> => {
  const started = Date.now();
  const metrics = resolveMetrics();
  try {
    const entries = await source.scraper.list(source.options);
    for (const entry of entries) {
      logEntry(service, source.id, entry);
    }
    const durationMs = Date.now() - started;
    logRunSummary(service, source.id, entries.length, durationMs);
    metrics?.scraperJobsTotal.add(1, {
      source: source.id,
      status: "success",
    });
    metrics?.scraperEntriesFound.add(entries.length, {
      source: source.id,
    });
    metrics?.scraperJobDurationSeconds.record(durationMs / 1000, {
      source: source.id,
    });
  } catch (error) {
    const durationMs = Date.now() - started;
    metrics?.scraperJobsTotal.add(1, {
      source: source.id,
      status: "failure",
    });
    metrics?.scraperJobDurationSeconds.record(durationMs / 1000, {
      source: source.id,
    });
    logError(service, source.id, error);
  }
};

export const startService = (
  service: ServiceLogger,
  sources: SourceRuntimeConfig[],
): { stop: () => void } => {
  const timers: NodeJS.Timeout[] = [];
  for (const source of sources) {
    const execute = () => {
      service.info("Scrape starting", {
        source: source.id,
        intervalMs: source.intervalMs,
      });
      void runOnce(service, source);
    };
    execute();
    timers.push(setInterval(execute, source.intervalMs));
  }
  return {
    stop: () => {
      for (const timer of timers) {
        clearInterval(timer);
      }
    },
  };
};
