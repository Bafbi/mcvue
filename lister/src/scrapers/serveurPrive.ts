import * as cheerio from "cheerio";
import { fetchWithMetrics } from "../http";
import type { Scraper, ScraperOptions, ServerEntry } from "../types";

const SOURCE_ID = "serveur-prive";
const BASE_URL = "https://serveur-prive.net/minecraft";

const buildPageUrl = (page: number): string => {
  if (page <= 1) return BASE_URL;
  return `${BASE_URL}/page/${page}`;
};

const parseTotalPages = (html: string): number => {
  const $ = cheerio.load(html);
  const lastLink = $(".paginate-right").attr("href");
  if (!lastLink) return 1;
  const match = lastLink.match(/\/page\/(\d+)/);
  const parsed = match ? Number.parseInt(match[1], 10) : 1;
  return Number.isNaN(parsed) ? 1 : parsed;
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

const parseNumber = (value: string | undefined): number | undefined => {
  if (!value) return undefined;
  const cleaned = value.replace(/[^0-9]/g, "");
  if (!cleaned) return undefined;
  const parsed = Number.parseInt(cleaned, 10);
  return Number.isNaN(parsed) ? undefined : parsed;
};

const parsePlayers = (value: string | undefined): ServerEntry["players"] => {
  if (!value) return undefined;
  const match = value.match(/(\d+)\s*\/\s*(\d+)/);
  if (!match) return undefined;
  return {
    current: parseNumber(match[1]),
    max: parseNumber(match[2]),
  };
};

const parseVoteCount = (
  $item: cheerio.Cheerio<cheerio.Element>,
): number | undefined => {
  const labelSelectors = [
    ".list-infos-item:has(.fa-arrow-pointer)",
    ".list-infos-item:has(.fa-thumbs-up)",
    ".list-infos-item:has(.fa-heart)",
    '.list-infos-item:contains("Votes")',
  ];
  for (const selector of labelSelectors) {
    const value = $item
      .find(`${selector} .list-infos-item-value`)
      .first()
      .text()
      .trim();
    const parsed = parseNumber(value);
    if (parsed !== undefined) return parsed;
  }
  return undefined;
};

const parseEntries = (html: string): ServerEntry[] => {
  const $ = cheerio.load(html);
  const entries: ServerEntry[] = [];

  $(".ranking-list-item").each((_, element) => {
    const $item = $(element);
    const titleLink = $item.find(".ranking-list-item-title").first();
    const name = normalizeText(titleLink.text());
    const url = titleLink.attr("href");
    if (!name || !url) return;

    const ip = normalizeText(
      $item
        .find(".ranking-list-item-infos-link [data-code-content]")
        .first()
        .text(),
    );
    const description = normalizeText(
      $item.find(".ranking-list-item-intro").first().text(),
    );
    const tags = $item
      .find(".ranking-list-item-tags .tag")
      .map((_, tag) => normalizeText($(tag).text()))
      .get()
      .filter(Boolean) as string[];
    const rankText = normalizeText(
      $item.find(".ranking-list-item-rank").first().text(),
    );
    const votes = parseVoteCount($item);
    const players = parsePlayers(
      normalizeText(
        $item.find(".ranking-list-item-infos-players div").first().text(),
      ),
    );
    const access = normalizeText(
      $item.find(".ranking-list-item-infos-access div").first().text(),
    );
    const sponsored = $item.hasClass("ranking-list-item-sponsored");

    entries.push({
      source: SOURCE_ID,
      name,
      url,
      ip: ip || undefined,
      description: description || undefined,
      tags: tags.length > 0 ? tags : undefined,
      rank: parseNumber(rankText),
      votes,
      players,
      access: access || undefined,
      sponsored,
    });
  });

  return entries;
};

export const serveurPriveScraper: Scraper = {
  id: SOURCE_ID,
  label: "Serveur-prive.net",
  list: async (options) => {
    const response = await fetchWithMetrics(BASE_URL, {
      headers: {
        "user-agent": "mcvue-lister/0.1",
        accept: "text/html",
      },
    });
    if (!response.ok) {
      throw new Error(
        `Fetch failed: ${response.status} ${response.statusText}`,
      );
    }
    const html = await response.text();
    const totalPages = parseTotalPages(html);
    const maxPages = options?.maxPages ?? 1;
    const pageLimit = Number.isNaN(Number(maxPages))
      ? totalPages
      : Math.min(totalPages, Math.max(1, Number(maxPages)));
    if (pageLimit < totalPages) {
      process.stderr.write(
        `Serveur-prive: limiting pages to ${pageLimit} of ${totalPages}.\n`,
      );
    }
    const entries = parseEntries(html);
    const pages = Array.from(
      { length: Math.max(0, pageLimit - 1) },
      (_, index) => index + 2,
    );
    const concurrency = resolveConcurrency(options);
    for (let i = 0; i < pages.length; i += concurrency) {
      const batch = pages.slice(i, i + concurrency);
      const batchResponses = await Promise.all(
        batch.map(async (page) => {
          const pageResponse = await fetchWithMetrics(buildPageUrl(page), {
            headers: {
              "user-agent": "mcvue-lister/0.1",
              accept: "text/html",
            },
          });
          if (!pageResponse.ok) {
            throw new Error(
              `Fetch failed: ${pageResponse.status} ${pageResponse.statusText}`,
            );
          }
          return pageResponse.text();
        }),
      );
      for (const pageHtml of batchResponses) {
        entries.push(...parseEntries(pageHtml));
      }
    }
    return entries;
  },
};
