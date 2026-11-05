import * as cheerio from "cheerio";
import { fetchWithRetry } from "../http";
import type {
  Scraper,
  ScraperOptions,
  ScraperResult,
  ServerEntry,
} from "../types";

const SOURCE_ID = "serveur-prive";
const BASE_URL = "https://serveur-prive.net/minecraft";
const USER_AGENT = "mcvue-lister/0.1";

const buildPageUrl = (baseUrl: string, page: number): string => {
  if (page <= 1) return baseUrl;
  return `${baseUrl}/page/${page}`;
};

const resolveConcurrency = (options?: ScraperOptions): number => {
  const raw = options?.concurrency ?? 5;
  if (!raw) return 5;
  const parsed =
    typeof raw === "number" ? raw : Number.parseInt(String(raw), 10);
  if (Number.isNaN(parsed)) return 5;
  return Math.max(1, parsed);
};

const normalizeText = (value: string | undefined): string | undefined => {
  if (!value) return undefined;
  const cleaned = value.replace(/\s+/g, " ").trim();
  return cleaned.length > 0 ? cleaned : undefined;
};

/** Parse an integer from text, tolerating thousands separators (commas or spaces). */
const parseIntText = (value: string | undefined): number | undefined => {
  if (!value) return undefined;
  const digits = value.replace(/[\s\u00a0\u202f,]/g, "").match(/\d+/);
  if (!digits) return undefined;
  const parsed = Number.parseInt(digits[0], 10);
  return Number.isNaN(parsed) ? undefined : parsed;
};

const parsePlayers = (value: string | undefined): ServerEntry["players"] => {
  if (!value) return undefined;
  const normalized = value.replace(/\s+/g, " ").trim();
  const parts = normalized.split("/");
  if (parts.length !== 2) return undefined;
  const current = parseIntText(parts[0]);
  const max = parseIntText(parts[1]);
  if (current === undefined || max === undefined) return undefined;
  return { current, max };
};

const parseTotalPages = ($: cheerio.CheerioAPI): number => {
  let max = 1;
  $(".pagination-list .pagination-link").each((_, element) => {
    const href = $(element).attr("href");
    if (!href) return;
    const match = href.match(/\/page\/(\d+)/);
    if (!match) return;
    const page = Number.parseInt(match[1], 10);
    if (!Number.isNaN(page) && page > max) max = page;
  });
  return max;
};

const parseEntries = (html: string): ServerEntry[] => {
  const $ = cheerio.load(html);
  const entries: ServerEntry[] = [];

  $(".serveur-item").each((_, element) => {
    const $item = $(element);
    const titleLink = $item.find(".serveur-item-title").first();
    const name = normalizeText(titleLink.text());
    const url = titleLink.attr("href");
    if (!name || !url) return;

    const ip = normalizeText(
      $item.find(".serveur-connection-address").first().text(),
    );
    const description = normalizeText(
      $item.find(".serveur-item-description").first().text(),
    );
    const tags = $item
      .find(".tags-list .tag")
      .map((_, tag) => normalizeText($(tag).text()))
      .get()
      .filter((tag): tag is string => Boolean(tag));
    const rank = parseIntText(
      normalizeText(
        $item
          .find(".serveur-position-wrapper .serveur-position")
          .first()
          .text(),
      ),
    );
    const votes = parseIntText(
      normalizeText($item.find(".serveur-item-vote strong").first().text()),
    );
    const players = parsePlayers(
      normalizeText(
        $item
          .find(".serveur-stat-left strong")
          .not(".serveur-connection-address")
          .first()
          .text(),
      ),
    );
    const access = normalizeText(
      $item.find(".serveur-connection-label").first().text(),
    );
    const sponsored =
      $item.attr("data-click-sponsored") === "true" ||
      $item.hasClass("serveur-premium");

    entries.push({
      source: SOURCE_ID,
      name,
      url,
      ip: ip || undefined,
      description: description || undefined,
      tags: tags.length > 0 ? tags : undefined,
      rank,
      votes,
      players,
      access: access || undefined,
      sponsored,
    });
  });

  return entries;
};

const fetchPageHtml = async (
  url: string,
  options?: ScraperOptions,
): Promise<string> => {
  const response = await fetchWithRetry(url, {
    headers: {
      "user-agent": USER_AGENT,
      accept: "text/html",
    },
    metricsTargetHost: new URL(url).host,
    timeoutMs: options?.timeoutMs,
    retries: options?.retries,
  });
  if (!response.ok) {
    throw new Error(`Fetch failed: ${response.status} ${response.statusText}`);
  }
  return response.text();
};

export const serveurPriveScraper: Scraper = {
  id: SOURCE_ID,
  label: "Serveur-prive.net",
  list: async (options): Promise<ScraperResult> => {
    const concurrency = resolveConcurrency(options);
    const baseUrl = options?.baseUrl ?? BASE_URL;
    const fetchedAt = new Date().toISOString();

    const firstPageHtml = await fetchPageHtml(baseUrl, options);
    const $ = cheerio.load(firstPageHtml);
    const totalPages = parseTotalPages($);
    const entries = parseEntries(firstPageHtml);

    const rawMaxPages = options?.maxPages ?? 1;
    const maxPages = Number.isNaN(Number(rawMaxPages))
      ? totalPages
      : Math.max(1, Number(rawMaxPages));
    const pageLimit = Math.min(totalPages, maxPages);

    const pages = Array.from(
      { length: Math.max(0, pageLimit - 1) },
      (_, index) => index + 2,
    );

    for (let i = 0; i < pages.length; i += concurrency) {
      const batch = pages.slice(i, i + concurrency);
      const batchResponses = await Promise.all(
        batch.map((page) =>
          fetchPageHtml(buildPageUrl(baseUrl, page), options),
        ),
      );
      for (const pageHtml of batchResponses) {
        entries.push(...parseEntries(pageHtml));
      }
    }

    return {
      source: SOURCE_ID,
      entries,
      fetchedAt,
      totalPages,
      pagesFetched: pageLimit,
      truncated: pageLimit < totalPages,
    };
  },
};
