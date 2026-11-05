import type { TargetStore } from "./targets";

export const READY_MAX_AGE_MS = 30 * 60 * 1000;

export type TargetServer = {
  stop: () => Promise<void>;
};

export const createTargetHandler =
  (store: TargetStore, readyMaxAgeMs = READY_MAX_AGE_MS) =>
  (request: Request): Response => {
    const url = new URL(request.url);

    if (url.pathname === "/healthz") {
      return Response.json({ status: "ok" });
    }

    if (url.pathname === "/readyz") {
      if (!store.ready(readyMaxAgeMs)) {
        return Response.json(
          { status: "not ready", reason: "no recent scrape" },
          { status: 503 },
        );
      }
      return Response.json({ status: "ok" });
    }

    if (url.pathname === "/targets") {
      const snapshot = store.snapshot();
      if (!snapshot) {
        return Response.json({ error: "no scrape yet" }, { status: 503 });
      }
      return Response.json(snapshot);
    }

    return new Response("not found", { status: 404 });
  };

export const startTargetServer = (options: {
  store: TargetStore;
  port: number;
  hostname: string;
  readyMaxAgeMs?: number;
}): TargetServer => {
  const server = Bun.serve({
    hostname: options.hostname,
    port: options.port,
    fetch: createTargetHandler(options.store, options.readyMaxAgeMs),
  });

  return {
    stop: async () => {
      await server.stop(true);
    },
  };
};
