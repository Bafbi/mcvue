import { describe, expect, test } from "bun:test";
import { createTargetHandler } from "../src/server";
import {
  extractTargets,
  MAX_DISCOVERED_TARGETS,
  TargetStore,
} from "../src/targets";
import type { ServerEntry } from "../src/types";

const entry = (
  name: string,
  ip: string | undefined,
  access?: string,
): ServerEntry => ({
  source: "test",
  name,
  url: `https://example.test/${name}`,
  ip,
  ...(access ? { access } : {}),
});

describe("extractTargets", () => {
  test("normalizes host, host:port and IPv6, and filters URLs/Bedrock", () => {
    const targets = extractTargets([
      entry("plain", "mc.example.com"),
      entry("port", "play.example.com:25566"),
      entry("redirect", "https://example.com/link/abc"),
      entry("bedrock", "bedrock.example.com:19132", "Bedrock"),
      entry("both", "both.example.com", "Java & Bedrock"),
      entry("ipv6", "[2001:db8::1]:25565"),
    ]);

    expect(targets).toEqual([
      { name: "plain", address: "mc.example.com" },
      { name: "port", address: "play.example.com", port: 25566 },
      { name: "both", address: "both.example.com" },
      { name: "ipv6", address: "2001:db8::1", port: 25565 },
    ]);
  });

  test("rejects malformed multi-colon hosts and keeps bare IPv6", () => {
    const targets = extractTargets([
      entry("bad", "host:1:2"),
      entry("v6", "2001:db8::1"),
    ]);
    expect(targets).toEqual([{ name: "v6", address: "2001:db8::1" }]);
  });

  test("deduplicates by address and port, keeping the first rank", () => {
    const targets = extractTargets([
      entry("first", "mc.example.com"),
      entry("second", "mc.example.com"),
      entry("third", "mc.example.com:25565"),
    ]);
    expect(targets.map((target) => target.name)).toEqual(["first", "third"]);
  });

  test("caps the number of targets", () => {
    const entries = Array.from(
      { length: MAX_DISCOVERED_TARGETS + 20 },
      (_, i) => entry(`s${i}`, `s${i}.example.com`),
    );
    expect(extractTargets(entries)).toHaveLength(MAX_DISCOVERED_TARGETS);
  });
});

describe("TargetStore", () => {
  test("serves a merged last-known-good snapshot and readiness", () => {
    const store = new TargetStore();
    expect(store.snapshot()).toBeNull();
    expect(store.ready(60_000)).toBe(false);

    store.update("a", [entry("one", "one.example.com")]);
    store.update("b", [entry("two", "two.example.com")]);

    const snapshot = store.snapshot();
    expect(snapshot?.sources).toEqual(["a", "b"]);
    expect(snapshot?.targets).toHaveLength(2);
    expect(store.ready(60_000)).toBe(true);
  });
});

describe("createTargetHandler", () => {
  test("returns health, readiness and targets with the expected status codes", async () => {
    const store = new TargetStore();
    const handler = createTargetHandler(store, 60_000);

    expect(handler(new Request("http://lister/healthz")).status).toBe(200);
    expect(handler(new Request("http://lister/readyz")).status).toBe(503);
    expect(handler(new Request("http://lister/targets")).status).toBe(503);
    expect(handler(new Request("http://lister/nope")).status).toBe(404);

    store.update("source", [entry("one", "one.example.com")]);
    expect(handler(new Request("http://lister/readyz")).status).toBe(200);

    const response = handler(new Request("http://lister/targets"));
    expect(response.status).toBe(200);
    const body = (await response.json()) as {
      targets: Array<{ name: string; address: string }>;
    };
    expect(body.targets).toEqual([{ name: "one", address: "one.example.com" }]);
  });
});
