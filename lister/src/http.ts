import type { ListerMetrics } from "./logger";
import { getMetrics } from "./metrics";

const resolveStatusCode = (response: Response | null): string => {
  if (!response) return "error";
  return String(response.status);
};

export type FetchOptions = RequestInit & {
  metricsTargetHost?: string;
};

export const fetchWithMetrics = async (
  url: string,
  options?: FetchOptions,
): Promise<Response> => {
  const targetHost = options?.metricsTargetHost ?? new URL(url).host;
  let response: Response | null = null;
  try {
    response = await fetch(url, options);
    return response;
  } finally {
    const metrics = getMetrics<ListerMetrics>();
    metrics?.httpRequestsTotal.add(1, {
      target_host: targetHost,
      status_code: resolveStatusCode(response),
    });
  }
};
