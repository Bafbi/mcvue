import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { serveurPriveScraper } from "../src/scrapers/serveurPrive";

const BASE_URL = "https://serveur-prive.net/minecraft";

const fixture = (name: string): string =>
  readFileSync(join(import.meta.dir, "fixtures", name), "utf-8");

let originalFetch: typeof fetch;

beforeEach(() => {
  originalFetch = globalThis.fetch;
});

afterEach(() => {
  globalThis.fetch = originalFetch;
});

const htmlResponse = (html: string, status = 200): Response =>
  new Response(html, {
    status,
    headers: { "content-type": "text/html" },
  });

const mockFetch = (handler: (url: string) => Response): void => {
  const calls: string[] = [];
  globalThis.fetch = ((url: string | URL | Request) => {
    const target = String(url);
    calls.push(target);
    return Promise.resolve(handler(target));
  }) as typeof fetch;
  (globalThis.fetch as unknown as { calls: string[] }).calls = calls;
};

const fetchCalls = (): string[] =>
  (globalThis.fetch as unknown as { calls: string[] }).calls ?? [];

describe("serveurPriveScraper", () => {
  test("parses non-breaking-space thousands separators", async () => {
    const html = fixture("serveur-prive.html")
      .replace("<strong>9,408</strong>", "<strong>9\u202f408</strong>")
      .replace(
        "<strong>182 / 2,000</strong>",
        "<strong>182 / 2\u202f000</strong>",
      );
    mockFetch(() => htmlResponse(html));

    const result = await serveurPriveScraper.list({
      maxPages: 1,
      concurrency: 1,
    });
    const regular = result.entries[1];
    expect(regular.votes).toBe(9408);
    expect(regular.players).toEqual({ current: 182, max: 2000 });
  });

  test("parses the current markup into entries", async () => {
    const html = fixture("serveur-prive.html");
    mockFetch(() => htmlResponse(html));

    const result = await serveurPriveScraper.list({
      maxPages: 1,
      concurrency: 1,
    });

    expect(result.source).toBe("serveur-prive");
    expect(result.totalPages).toBe(475);
    expect(result.entries).toHaveLength(3);

    const [premium, regular, bedrock] = result.entries;

    // Premium first-place item: sponsored, no numeric rank.
    expect(premium.name).toBe("OKARIA | PVP/Faction | 24 Octobre 2026");
    expect(premium.url).toBe("https://serveur-prive.net/minecraft/okaria");
    expect(premium.ip).toBe("https://okaria.fr/link/BQ245N");
    expect(premium.description).toContain("NOUVELLE GÉNÉRATION");
    expect(premium.tags).toEqual(["Launcher", "Moddé", "PVP"]);
    expect(premium.votes).toBe(1611);
    expect(premium.players).toEqual({ current: 52, max: 1500 });
    expect(premium.access).toBe("Java");
    expect(premium.sponsored).toBe(true);
    expect(premium.rank).toBeUndefined();

    // Regular item: numeric rank, comma-separated votes/players.
    expect(regular.name).toBe("NATIONSGLORY | PvP/Factions | Moddé & Bedrock");
    expect(regular.rank).toBe(1);
    expect(regular.votes).toBe(9408);
    expect(regular.players).toEqual({ current: 182, max: 2000 });
    expect(regular.ip).toBe("play.nationsglory.fr:25565");
    expect(regular.sponsored).toBe(false);
    expect(regular.tags).toEqual(["Launcher", "PVP Faction"]);

    // Bedrock access + small player counts.
    expect(bedrock.rank).toBe(2);
    expect(bedrock.votes).toBe(8331);
    expect(bedrock.players).toEqual({ current: 3, max: 100 });
    expect(bedrock.access).toBe("Bedrock");
    expect(bedrock.ip).toBe("play.hyping.fr:19132");
  });

  test("respects maxPages and reports truncation", async () => {
    const html = fixture("serveur-prive.html");
    mockFetch(() => htmlResponse(html));

    const result = await serveurPriveScraper.list({
      maxPages: 2,
      concurrency: 1,
    });

    expect(result.totalPages).toBe(475);
    expect(result.pagesFetched).toBe(2);
    expect(result.truncated).toBe(true);
    // Page 1 plus page 2.
    expect(fetchCalls()).toEqual([BASE_URL, `${BASE_URL}/page/2`]);
  });

  test("does not fetch beyond maxPages", async () => {
    const html = fixture("serveur-prive.html");
    mockFetch(() => htmlResponse(html));

    const result = await serveurPriveScraper.list({
      maxPages: 3,
      concurrency: 2,
    });

    expect(result.pagesFetched).toBe(3);
    const pageUrls = fetchCalls();
    expect(pageUrls).toContain(`${BASE_URL}/page/2`);
    expect(pageUrls).toContain(`${BASE_URL}/page/3`);
    expect(pageUrls).not.toContain(`${BASE_URL}/page/4`);
  });

  test("returns zero entries for an empty page", async () => {
    mockFetch(() => htmlResponse(fixture("serveur-prive-empty.html")));

    const result = await serveurPriveScraper.list({
      maxPages: 1,
      concurrency: 1,
    });

    expect(result.entries).toHaveLength(0);
    expect(result.totalPages).toBe(1);
  });

  test("returns zero entries for an error page", async () => {
    mockFetch(() => htmlResponse(fixture("serveur-prive-error.html")));

    const result = await serveurPriveScraper.list({
      maxPages: 1,
      concurrency: 1,
    });

    expect(result.entries).toHaveLength(0);
  });

  test("throws when a non-OK response is returned", async () => {
    mockFetch(() => htmlResponse("", 404));

    await expect(
      serveurPriveScraper.list({ maxPages: 1, concurrency: 1, retries: 0 }),
    ).rejects.toThrow(/Fetch failed: 404/);
  });

  test("uses a custom baseUrl when provided", async () => {
    const html = fixture("serveur-prive.html");
    mockFetch(() => htmlResponse(html));

    const custom = "http://127.0.0.1:9/minecraft";
    await serveurPriveScraper.list({
      maxPages: 2,
      concurrency: 1,
      baseUrl: custom,
    });

    expect(fetchCalls()).toEqual([custom, `${custom}/page/2`]);
  });

  test("rejects when the network request fails", async () => {
    mockFetch(() => {
      throw new Error("connection refused");
    });

    await expect(
      serveurPriveScraper.list({ maxPages: 1, concurrency: 1, retries: 0 }),
    ).rejects.toThrow(/connection refused/);
  });
});
