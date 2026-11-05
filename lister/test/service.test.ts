import { describe, expect, test } from "bun:test";
import { parseIntervalMs, runOnce, type ServiceLogger } from "../src/service";
import type { ScraperResult, ServerEntry } from "../src/types";

const makeServiceLogger = (): ServiceLogger => {
  const logger = { emit: () => {}, enabled: () => true };
  return {
    logger,
    stdoutLevel: 1,
    debug: () => {},
    info: () => {},
    warn: () => {},
    error: () => {},
    shutdown: async () => {},
  };
};

const makeSource = (result: ScraperResult | (() => Promise<ScraperResult>)) => {
  const list = typeof result === "function" ? result : async () => result;
  return {
    id: "serveur-prive",
    intervalMs: 1000,
    scraper: { id: "serveur-prive", label: "Test", list },
    options: {},
  };
};

const entry = (name: string): ServerEntry => ({
  source: "serveur-prive",
  name,
  url: `https://serveur-prive.net/minecraft/${name}`,
});

describe("parseIntervalMs", () => {
  test.each([
    ["500ms", 500],
    ["30s", 30_000],
    ["5m", 300_000],
    ["1h", 3_600_000],
    ["2d", 172_800_000],
  ])("parses %p", (input, expected) => {
    expect(parseIntervalMs(input)).toBe(expected);
  });

  test.each(["10", "abc", "1.5m", "", "5s5s"])("rejects %p", (input) => {
    expect(() => parseIntervalMs(input)).toThrow();
  });
});

describe("runOnce", () => {
  test("returns true for a non-empty result", async () => {
    const source = makeSource({
      source: "serveur-prive",
      entries: [entry("a"), entry("b")],
      fetchedAt: new Date().toISOString(),
      totalPages: 1,
      pagesFetched: 1,
      truncated: false,
    });
    await expect(runOnce(makeServiceLogger(), source)).resolves.toBe(true);
  });

  test("returns false for an empty result", async () => {
    const source = makeSource({
      source: "serveur-prive",
      entries: [],
      fetchedAt: new Date().toISOString(),
      totalPages: 1,
      pagesFetched: 1,
      truncated: false,
    });
    await expect(runOnce(makeServiceLogger(), source)).resolves.toBe(false);
  });

  test("returns false when the scraper throws", async () => {
    const source = makeSource(async () => {
      throw new Error("boom");
    });
    await expect(runOnce(makeServiceLogger(), source)).resolves.toBe(false);
  });
});
