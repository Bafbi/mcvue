import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { fetchWithRetry } from "../src/http";
import { isOtlpInsecure, normalizeOtlpEndpoint } from "../src/logger";

describe("normalizeOtlpEndpoint", () => {
  test("leaves an http endpoint unchanged", () => {
    expect(normalizeOtlpEndpoint("http://collector:4317", false)).toBe(
      "http://collector:4317",
    );
  });

  test("leaves an https endpoint unchanged", () => {
    expect(normalizeOtlpEndpoint("https://collector:4317", false)).toBe(
      "https://collector:4317",
    );
  });

  test("prefixes a scheme-less endpoint with https when secure", () => {
    expect(normalizeOtlpEndpoint("collector:4317", false)).toBe(
      "https://collector:4317",
    );
  });

  test("prefixes a scheme-less endpoint with http when insecure", () => {
    expect(normalizeOtlpEndpoint("collector:4317", true)).toBe(
      "http://collector:4317",
    );
  });

  test("returns undefined for an empty endpoint", () => {
    expect(normalizeOtlpEndpoint("", true)).toBeUndefined();
    expect(normalizeOtlpEndpoint(undefined, true)).toBeUndefined();
  });
});

describe("isOtlpInsecure", () => {
  test.each([
    [{ OTEL_EXPORTER_OTLP_INSECURE: "true" }, true],
    [{ OTEL_EXPORTER_OTLP_INSECURE: "TRUE" }, true],
    [{ OTEL_EXPORTER_OTLP_INSECURE: " true " }, true],
    [{ OTEL_EXPORTER_OTLP_INSECURE: "false" }, false],
    [{}, false],
  ])("reads %p", (env, expected) => {
    expect(isOtlpInsecure(env)).toBe(expected);
  });
});

describe("fetchWithRetry", () => {
  let originalFetch: typeof fetch;
  let originalSetTimeout: typeof setTimeout;

  beforeEach(() => {
    originalFetch = globalThis.fetch;
    originalSetTimeout = globalThis.setTimeout;
    // Resolve timers immediately so backoff does not slow the suite.
    globalThis.setTimeout = ((fn: () => void) => {
      fn();
      return 0 as unknown as NodeJS.Timeout;
    }) as typeof setTimeout;
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
    globalThis.setTimeout = originalSetTimeout;
  });

  test("retries a 5xx response and succeeds", async () => {
    let calls = 0;
    globalThis.fetch = (async () => {
      calls += 1;
      if (calls < 3) {
        return new Response("err", { status: 503 });
      }
      return new Response("ok", { status: 200 });
    }) as typeof fetch;

    const response = await fetchWithRetry("http://example.test", {
      retries: 2,
      timeoutMs: 1000,
    });

    expect(response.ok).toBe(true);
    expect(calls).toBe(3);
  });

  test("gives up after exhausting retries", async () => {
    globalThis.fetch = (async () => {
      return new Response("err", { status: 500 });
    }) as typeof fetch;

    await expect(
      fetchWithRetry("http://example.test", { retries: 2, timeoutMs: 1000 }),
    ).rejects.toThrow(/HTTP 500/);
  });

  test("does not retry a 4xx response", async () => {
    let calls = 0;
    globalThis.fetch = (async () => {
      calls += 1;
      return new Response("not found", { status: 404 });
    }) as typeof fetch;

    const response = await fetchWithRetry("http://example.test", {
      retries: 2,
      timeoutMs: 1000,
    });

    expect(response.status).toBe(404);
    expect(calls).toBe(1);
  });

  test("aborts immediately when the caller signal is already aborted", async () => {
    let calls = 0;
    globalThis.fetch = (async (_url, init) => {
      calls += 1;
      if (init?.signal?.aborted) {
        throw init.signal.reason;
      }
      return new Response("ok");
    }) as typeof fetch;

    const controller = new AbortController();
    controller.abort(new Error("stop"));
    await expect(
      fetchWithRetry("http://example.test", {
        signal: controller.signal,
        retries: 2,
        timeoutMs: 1000,
      }),
    ).rejects.toThrow(/stop/);
    expect(calls).toBe(1);
  });

  test("still applies the timeout when an external signal is present", async () => {
    globalThis.setTimeout = originalSetTimeout;
    let calls = 0;
    globalThis.fetch = ((_url, init) => {
      calls += 1;
      return new Promise((_resolve, reject) => {
        init?.signal?.addEventListener("abort", () =>
          reject(init?.signal?.reason),
        );
      });
    }) as typeof fetch;

    await expect(
      fetchWithRetry("http://example.test", {
        signal: new AbortController().signal,
        retries: 0,
        timeoutMs: 20,
      }),
    ).rejects.toBeDefined();
    expect(calls).toBe(1);
  });
});
