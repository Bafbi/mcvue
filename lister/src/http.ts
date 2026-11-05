import type { ListerMetrics } from "./logger";
import { getMetrics } from "./metrics";

export const DEFAULT_TIMEOUT_MS = 20_000;
export const DEFAULT_MAX_RETRIES = 2;

const RETRYABLE_STATUSES = new Set([500, 502, 503, 504]);

const backoffMs = (attempt: number): number => {
  // 500ms, 1000ms, ... bounded by the max retries (2).
  return 500 * 2 ** attempt;
};

const sleep = (ms: number, signal?: AbortSignal): Promise<void> =>
  new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(signal.reason ?? new Error("aborted"));
      return;
    }
    let timer: ReturnType<typeof setTimeout>;
    const onAbort = () => {
      clearTimeout(timer);
      reject(signal?.reason ?? new Error("aborted"));
    };
    timer = setTimeout(() => {
      signal?.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    signal?.addEventListener("abort", onAbort, { once: true });
  });

export type FetchOptions = RequestInit & {
  metricsTargetHost?: string;
  timeoutMs?: number;
  retries?: number;
};

/**
 * Perform a single fetch, recording a metric for every HTTP request regardless
 * of outcome. `status` is "success" for a 2xx response and "failure" otherwise
 * (non-2xx, network error, or timeout).
 */
export const fetchWithMetrics = async (
  url: string,
  options?: FetchOptions,
): Promise<Response> => {
  const targetHost = options?.metricsTargetHost ?? new URL(url).host;
  let status = "failure";
  try {
    const response = await fetch(url, options);
    status = response.ok ? "success" : "failure";
    return response;
  } finally {
    const metrics = getMetrics<ListerMetrics>();
    metrics?.httpRequestsTotal.add(1, {
      target_host: targetHost,
      status,
    });
  }
};

/**
 * Fetch with a per-request timeout and bounded retries for transient failures
 * (5xx responses, network errors, or timeouts). Retries use exponential backoff
 * with a maximum of `retries` attempts after the first (default 2).
 *
 * An external `signal` (when provided) is respected on every attempt and never
 * retried: if it aborts, the error is rethrown immediately.
 */
export const fetchWithRetry = async (
  url: string,
  options?: FetchOptions,
): Promise<Response> => {
  const timeoutMs = options?.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  const maxRetries = options?.retries ?? DEFAULT_MAX_RETRIES;
  const externalSignal = options?.signal ?? undefined;

  let lastError: unknown;

  for (let attempt = 0; attempt <= maxRetries; attempt += 1) {
    const signal = externalSignal
      ? AbortSignal.any([externalSignal, AbortSignal.timeout(timeoutMs)])
      : AbortSignal.timeout(timeoutMs);
    try {
      const response = await fetchWithMetrics(url, { ...options, signal });
      if (response.ok || !RETRYABLE_STATUSES.has(response.status)) {
        return response;
      }
      lastError = new Error(`HTTP ${response.status} ${response.statusText}`);
    } catch (error) {
      if (externalSignal?.aborted) {
        throw error;
      }
      lastError = error;
    }

    if (attempt < maxRetries) {
      await sleep(backoffMs(attempt), externalSignal);
    }
  }

  throw lastError instanceof Error ? lastError : new Error(String(lastError));
};
