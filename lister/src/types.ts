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

export type ScraperResult = {
  source: string;
  entries: ServerEntry[];
  fetchedAt: string;
};

export type ScraperOptions = {
  maxPages?: number;
  concurrency?: number;
};

export type Scraper = {
  id: string;
  label: string;
  list: (options?: ScraperOptions) => Promise<ServerEntry[]>;
};
