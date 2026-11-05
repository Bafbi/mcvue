import { readFile } from "node:fs/promises";
import { parse as parseToml } from "smol-toml";

export type ListerSourceConfig = {
  id: string;
  enabled?: boolean;
  interval?: string;
  maxPages?: number;
  concurrency?: number;
  /** Base listing URL override (defaults to the scraper's own base URL). */
  url?: string;
};

export type ListerDefaults = {
  interval?: string;
  maxPages?: number;
  concurrency?: number;
};

export type ListerServiceConfig = {
  service?: {
    name?: string;
  };
  defaults?: ListerDefaults;
  sources?: ListerSourceConfig[];
};

const normalizeDefaults = (defaults: Record<string, unknown> | undefined) => {
  if (!defaults) return undefined;
  return {
    interval:
      typeof defaults.interval === "string" ? defaults.interval : undefined,
    maxPages:
      typeof defaults.max_pages === "number"
        ? defaults.max_pages
        : typeof defaults.maxPages === "number"
          ? defaults.maxPages
          : undefined,
    concurrency:
      typeof defaults.concurrency === "number"
        ? defaults.concurrency
        : undefined,
  } satisfies ListerDefaults;
};

const normalizeSource = (
  input: Record<string, unknown>,
): ListerSourceConfig | null => {
  const id = typeof input.id === "string" ? input.id : undefined;
  if (!id) return null;
  return {
    id,
    enabled: typeof input.enabled === "boolean" ? input.enabled : undefined,
    interval: typeof input.interval === "string" ? input.interval : undefined,
    maxPages:
      typeof input.max_pages === "number"
        ? input.max_pages
        : typeof input.maxPages === "number"
          ? input.maxPages
          : undefined,
    concurrency:
      typeof input.concurrency === "number" ? input.concurrency : undefined,
    url: typeof input.url === "string" ? input.url : undefined,
  };
};

export const loadListerConfig = async (
  path: string,
): Promise<ListerServiceConfig> => {
  const raw = await readFile(path, "utf-8");
  const parsed = parseToml(raw) as Record<string, unknown>;
  return {
    service:
      parsed.service && typeof parsed.service === "object"
        ? (parsed.service as { name?: string })
        : undefined,
    defaults:
      parsed.defaults && typeof parsed.defaults === "object"
        ? normalizeDefaults(parsed.defaults as Record<string, unknown>)
        : undefined,
    sources: Array.isArray(parsed.sources)
      ? parsed.sources
          .map((source) => normalizeSource(source as Record<string, unknown>))
          .filter((source): source is ListerSourceConfig => Boolean(source))
      : undefined,
  };
};
