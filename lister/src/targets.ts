import { isIP } from "node:net";
import type { ServerEntry } from "./types";

/** Hard cap shared by the lister and the pinger discovery client. */
export const MAX_DISCOVERED_TARGETS = 200;

export type DiscoveryTarget = {
  name: string;
  address: string;
  /** Omitted when the scraped address did not carry an explicit port, so the
   * pinger can still perform Minecraft SRV resolution. */
  port?: number;
};

export type TargetSnapshot = {
  generated_at: string;
  sources: string[];
  targets: DiscoveryTarget[];
};

type SourceSnapshot = {
  generatedAt: string;
  targets: DiscoveryTarget[];
};

const isBedrockOnly = (access: string | undefined): boolean => {
  if (!access) return false;
  const value = access.toLowerCase();
  return value.includes("bedrock") && !value.includes("java");
};

const splitHostPort = (
  value: string,
): { address: string; port?: number } | null => {
  if (value.startsWith("[")) {
    const match = value.match(/^\[([^\]]+)\](?::(\d+))?$/);
    if (!match) return null;
    const port = match[2] ? Number.parseInt(match[2], 10) : undefined;
    return { address: match[1], port };
  }
  if ((value.match(/:/g) ?? []).length === 1) {
    const [address, rawPort] = value.split(":");
    if (!address || !/^\d+$/.test(rawPort)) return null;
    return { address, port: Number.parseInt(rawPort, 10) };
  }
  if ((value.match(/:/g) ?? []).length > 1) {
    return isIP(value) ? { address: value } : null;
  }
  return { address: value };
};

/** Convert scraped entries into pinger targets.
 *
 * The lister owns field semantics: drop redirect URLs and Bedrock-only
 * entries, normalize host:port, keep an omitted port SRV-eligible, dedupe by
 * address/port, and cap the result.
 */
export const extractTargets = (
  entries: ServerEntry[],
  maxTargets = MAX_DISCOVERED_TARGETS,
): DiscoveryTarget[] => {
  const seen = new Set<string>();
  const targets: DiscoveryTarget[] = [];

  for (const entry of entries) {
    if (targets.length >= maxTargets) break;
    if (isBedrockOnly(entry.access)) continue;

    const raw = entry.ip?.trim();
    if (!raw || /^https?:\/\//i.test(raw)) continue;

    const parsed = splitHostPort(raw);
    if (!parsed) continue;
    const { address, port } = parsed;
    if (!address || address.includes("/") || /\s/.test(address)) continue;
    if (port !== undefined && (port < 1 || port > 65535)) continue;

    const key = `${address.toLowerCase()}:${port ?? ""}`;
    if (seen.has(key)) continue;
    seen.add(key);

    targets.push({
      name: entry.name.trim() || address,
      address,
      ...(port !== undefined ? { port } : {}),
    });
  }

  return targets;
};

/** In-memory last-known-good target set, updated after each successful scrape. */
export class TargetStore {
  private readonly bySource = new Map<string, SourceSnapshot>();

  update(source: string, entries: ServerEntry[]): void {
    this.bySource.set(source, {
      generatedAt: new Date().toISOString(),
      targets: extractTargets(entries),
    });
  }

  snapshot(): TargetSnapshot | null {
    if (this.bySource.size === 0) return null;

    const byAddress = new Map<string, DiscoveryTarget>();
    let generatedAt = "";
    for (const source of this.bySource.values()) {
      if (source.generatedAt > generatedAt) generatedAt = source.generatedAt;
      for (const target of source.targets) {
        const key = `${target.address.toLowerCase()}:${target.port ?? ""}`;
        if (!byAddress.has(key)) byAddress.set(key, target);
      }
    }

    return {
      generated_at: generatedAt,
      sources: [...this.bySource.keys()].sort(),
      targets: [...byAddress.values()].slice(0, MAX_DISCOVERED_TARGETS),
    };
  }

  ready(maxAgeMs: number): boolean {
    if (this.bySource.size === 0) return false;
    let newest = 0;
    for (const source of this.bySource.values()) {
      const at = Date.parse(source.generatedAt);
      if (Number.isFinite(at) && at > newest) newest = at;
    }
    return newest > 0 && Date.now() - newest <= maxAgeMs;
  }
}
