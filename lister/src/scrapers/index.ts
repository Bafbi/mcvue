import type { Scraper } from "../types";
import { serveurPriveScraper } from "./serveurPrive";

export const scrapers: Scraper[] = [serveurPriveScraper];

export const scrapersById = new Map(
  scrapers.map((scraper) => [scraper.id, scraper]),
);
