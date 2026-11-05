export type ServerEntry = {
  source: string;
  name: string;
  url: string;
  ip?: string;
  description?: string;
  tags?: string[];
  rank?: number;
  votes?: number;
  players?: {
    current?: number;
    max?: number;
  };
  access?: string;
  sponsored?: boolean;
};

/**
 * Result contract returned by every scraper. A scraper must always produce a
 * result (successful or not), never swallow a failure into an empty list.
 */
export type ScraperResult = {
  source: string;
  entries: ServerEntry[];
  /** ISO timestamp of when the fetch began. */
  fetchedAt: string;
  /** Total pages discovered from the listing's pagination. */
  totalPages: number;
  /** Number of pages actually fetched (bounded by maxPages). */
  pagesFetched: number;
  /** True when maxPages limited the number of fetched pages. */
  truncated: boolean;
};

export type ScraperOptions = {
  maxPages?: number;
  concurrency?: number;
  timeoutMs?: number;
  retries?: number;
  /** Base listing URL override (defaults to the scraper's own base URL). */
  baseUrl?: string;
};

export type Scraper = {
  id: string;
  label: string;
  list: (options?: ScraperOptions) => Promise<ScraperResult>;
};
