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

export const parseIntervalMs = (value: string): number => {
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
  service.debug("Scraped server entry", {
    source: sourceId,
    name: entry.name,
    url: entry.url,
  });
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

const recordSuccess = (
  metrics: ListerMetrics | null,
  sourceId: string,
  count: number,
  durationMs: number,
): void => {
  metrics?.scraperJobsTotal.add(1, {
    source: sourceId,
    status: "success",
  });
  metrics?.scraperEntriesFound.add(count, {
    source: sourceId,
  });
  metrics?.scraperJobDurationSeconds.record(durationMs / 1000, {
    source: sourceId,
    status: "success",
  });
};

const recordFailure = (
  metrics: ListerMetrics | null,
  sourceId: string,
  durationMs: number,
): void => {
  metrics?.scraperJobsTotal.add(1, {
    source: sourceId,
    status: "failure",
  });
  metrics?.scraperJobDurationSeconds.record(durationMs / 1000, {
    source: sourceId,
    status: "failure",
  });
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
          baseUrl: source.url,
        },
      };
    });
};

/**
 * Run a single scrape for a source. Returns true on success (non-zero entries)
 * and false when the scrape failed or returned zero entries.
 */
export const runOnce = async (
  service: ServiceLogger,
  source: SourceRuntimeConfig,
  onEntries?: (sourceId: string, entries: ServerEntry[]) => void,
): Promise<boolean> => {
  const started = Date.now();
  const metrics = resolveMetrics();
  try {
    const result = await source.scraper.list(source.options);
    if (result.entries.length === 0) {
      const durationMs = Date.now() - started;
      recordFailure(metrics, source.id, durationMs);
      logError(service, source.id, new Error("scraper returned 0 entries"));
      return false;
    }
    onEntries?.(source.id, result.entries);
    for (const entry of result.entries) {
      logEntry(service, source.id, entry);
    }
    const durationMs = Date.now() - started;
    logRunSummary(service, source.id, result.entries.length, durationMs);
    if (result.truncated) {
      service.debug("Scrape truncated by maxPages", {
        source: source.id,
        pagesFetched: result.pagesFetched,
        totalPages: result.totalPages,
      });
    }
    recordSuccess(metrics, source.id, result.entries.length, durationMs);
    return true;
  } catch (error) {
    const durationMs = Date.now() - started;
    recordFailure(metrics, source.id, durationMs);
    logError(service, source.id, error);
    return false;
  }
};

export const startService = (
  service: ServiceLogger,
  sources: SourceRuntimeConfig[],
  onEntries?: (sourceId: string, entries: ServerEntry[]) => void,
): { stop: () => void } => {
  const timers = new Set<NodeJS.Timeout>();
  const inFlight = new Map<string, boolean>();

  for (const source of sources) {
    const execute = async (): Promise<boolean> => {
      if (inFlight.get(source.id)) {
        service.warn("Skipping run: previous run still in flight", {
          source: source.id,
        });
        return true;
      }
      inFlight.set(source.id, true);
      service.info("Scrape starting", {
        source: source.id,
        intervalMs: source.intervalMs,
      });
      try {
        return await runOnce(service, source, onEntries);
      } finally {
        inFlight.set(source.id, false);
      }
    };

    const schedule = (ok: boolean) => {
      // Retry a failed first scrape quickly so /readyz and discovery do not
      // wait a full interval; use the normal interval once a scrape succeeds.
      const delay = ok
        ? source.intervalMs +
          Math.floor(Math.random() * source.intervalMs * 0.2)
        : 5_000;
      const timer = setTimeout(() => {
        timers.delete(timer);
        void execute()
          .then(schedule)
          .catch(() => schedule(false));
      }, delay);
      timers.add(timer);
    };

    void execute()
      .then(schedule)
      .catch(() => schedule(false));
  }

  return {
    stop: () => {
      for (const timer of timers) {
        clearTimeout(timer);
      }
      timers.clear();
    },
  };
};
