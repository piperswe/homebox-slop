import type { CableResult, CablesCatalog, CablesPath, CablesProfile } from "./api/types/data-contracts";

/**
 * What a result rests on. Only "tested" says something about how this cable performs. A test
 * that was chosen but not made is "untested".
 */
export type Basis = "tested" | "certified" | "marker" | "claimed" | "untested";

export function basis(result: Pick<CableResult, "source" | "outcome">, catalog: Pick<CablesCatalog, "methods">): Basis {
  if (result.source === "marker") return "marker";
  if (result.source === "certification") return "certified";
  if (!catalog.methods[result.source]) return "claimed";
  return result.outcome === "not_attempted" ? "untested" : "tested";
}

const order: Basis[] = ["tested", "certified", "marker", "claimed", "untested"];

/** Measured results first, then what the cable or its maker says. Keeps the order within each. */
export function byBasis(results: readonly CableResult[], catalog: Pick<CablesCatalog, "methods">) {
  return order.flatMap(kind => results.filter(r => basis(r, catalog) === kind));
}

/** How a path runs between its two ends. Without an arrow, the direction is not known. */
export function directionSign(path: Pick<CablesPath, "direction">) {
  return { forward: "→", reverse: "←", both: "↔" }[path.direction] ?? "–";
}

/** The part of the cable that a result is about. Empty for the whole item. */
export function scope(result: CableResult, profile: CablesProfile) {
  const end = (id?: string | null) => profile.endpoints.find(e => e.id === id)?.label;
  const path = profile.paths.find(p => p.id === result.pathId);
  const channel = path?.channels.find(c => c.id === result.channelId);
  return [
    end(result.endpointId),
    path && [end(path.from), directionSign(path), end(path.to)].join(" "),
    profile.configurations.find(c => c.id === result.configurationId)?.label,
    channel?.signal,
    channel?.mapping,
  ]
    .filter(Boolean)
    .join(" · ");
}

/** The results that were recorded together, in the order of the history. */
export function runs(results: readonly CableResult[]) {
  const found = new Map<string, CableResult[]>();
  for (const result of results) {
    const key = result.runId ?? result.id;
    found.set(key, [...(found.get(key) ?? []), result]);
  }
  return [...found].map(([id, rows]) => ({ id, rows, first: rows[0]! }));
}
