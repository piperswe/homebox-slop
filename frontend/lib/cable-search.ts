import type { CableQuery, CablesConnector, CablesRequirement } from "./api/types/data-contracts";

export function emptyQuery(): CableQuery {
  const end = { connector: "", termination: "", role: "", subtype: "" };
  return {
    from: { ...end },
    to: { ...end },
    text: "",
    rankText: "",
    asset: 0,
    kind: "",
    stock: false,
    requireTip: false,
    construction: "",
    availability: "",
    sort: "name",
    offset: 0,
    limit: 25,
    includeArchived: false,
    includeSold: false,
    includeUnknown: false,
    directional: false,
    signals: [],
    protocol: "",
    pathKind: "",
    requirements: [],
    subtree: false,
  };
}

/** A search that shares nothing with the other, so that changing one leaves the other as it was. */
export function copyQuery(query: CableQuery): CableQuery {
  return {
    ...query,
    from: { ...query.from },
    to: { ...query.to },
    signals: [...(query.signals ?? [])],
    requirements: (query.requirements ?? []).map(r => ({
      ...r,
      members: [...(r.members ?? [])],
      ...(r.mode && { mode: { ...r.mode } }),
    })),
  };
}

const clearedByInventory = () => {
  const { kind, from, to, protocol, signals, pathKind, directional, requireTip } = emptyQuery();
  const lengths = { minimumMm: null, maximumMm: null, remainingMm: null };
  return { kind, from, to, protocol, signals, pathKind, directional, requireTip, ...lengths };
};

/** The search for the other kind of inventory. Finished cables and wire on a spool share few filters. */
export function forInventory(query: CableQuery, stock: boolean): CableQuery {
  return { ...query, ...clearedByInventory(), stock };
}

/** How many filters narrow a search, besides the name, the inventory and the order beside the list. */
export function filterCount(query: CableQuery): number {
  const ends = [query.from, query.to].flatMap(end => [end.connector, end.termination, end.role, end.subtype]);
  const set = [
    ...ends,
    query.asset,
    query.kind,
    query.construction,
    query.availability,
    query.protocol,
    query.pathKind,
    query.locationId,
    query.rankText,
    query.signals?.length,
    query.requireTip,
    query.directional,
    query.includeUnknown,
    query.includeArchived,
    query.includeSold,
    query.minimumMm != null,
    query.maximumMm != null,
    query.remainingMm != null,
  ].filter(Boolean).length;
  return set + (query.requirements?.length ?? 0);
}

export function requirement(
  property: string,
  unit: string,
  evidence = "verified",
  comparator = "gte"
): CablesRequirement {
  return { property, unit, evidence, comparator, members: [] };
}

export type CableQueryWarning =
  | { kind: "ambiguous_location" | "unknown_location"; name: string }
  | { kind: "choose_two" }
  | { kind: "unrecognized"; text: string };

// Parse locally. Remaining words stay visible for review and never trigger a
// remote provider. Only deliberate ranking requests use the ranking field.
export function parseCableQuery(
  input: string,
  connectors: CablesConnector[],
  locations: readonly { id: string; name: string; treeString: string }[] = []
) {
  const query = emptyQuery();
  const warnings: CableQueryWarning[] = [];
  let text = input.trim().toLowerCase();
  // Reserve the location suffix before parsing names like "HDMI" or "2m".
  text = text.replace(/(?:^|\s)(in|under location)\s+(.+)$/, (_, scope: string, suffix: string) => {
    const name = suffix.trim().replace(/^"(.+)"$/, "$1");
    const candidates = locations.filter(l => l.name.toLowerCase() === name || l.treeString.toLowerCase() === name);
    if (candidates.length === 1) {
      query.locationId = candidates[0]!.id;
      query.subtree = scope === "under location";
    } else {
      warnings.push({ kind: candidates.length ? "ambiguous_location" : "unknown_location", name });
    }
    return " ";
  });
  // Connector names can include dimensions such as 3.5 mm. Consume them before numeric filters.
  const names = new Map<string, string>();
  for (const c of connectors)
    for (const name of [c.label, c.key, ...(c.aliases ?? [])])
      if (name.trim() && c.key !== "unknown") names.set(name.toLowerCase(), c.key);
  const pattern = [...names.keys()]
    .sort((a, b) => b.length - a.length)
    .map(name => name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))
    .join("|");
  const ends: string[] = [];
  if (pattern)
    text = text.replace(new RegExp("(?<![a-z0-9])(?:" + pattern + ")(?![a-z0-9])", "g"), match => {
      ends.push(names.get(match)!);
      return " ";
    });
  query.from.connector = ends[0] ?? "";
  query.to.connector = ends[1] ?? "";
  if (ends.length > 2) warnings.push({ kind: "choose_two" });
  const evidence = /\b(marker|declared)\b/.test(text)
    ? "marker"
    : /\b(claimed|rated|marked)\b/.test(text)
      ? "claimed"
      : /\bcertified\b/.test(text)
        ? "certified"
        : "verified";
  const measured = evidence === "verified";
  const gaugeEvidence = measured && !/\b(verified|tested)\b/.test(text) ? "any" : evidence;
  text = text.replace(/\b(\d{1,2})\s*awg\b/g, (_, size: string) => {
    query.requirements.push({ ...requirement("wire.gauge", "AWG", gaugeEvidence, "eq"), numberValue: Number(size) });
    return " ";
  });
  query.stock = /\b(spools?|reels?|wire stock|uncut wire)\b/.test(text);
  if (query.stock) text = text.replace(/\b(spools?|reels?|wire stock|uncut wire)\b/g, " ");
  text = text.replace(/\b(?:appropriate |compatible )?(?:detachable|interchangeable|removable) tips?\b/g, () => {
    query.requireTip = true;
    query.availability = "available";
    return " ";
  });
  if (/\bnot installed\b|\bavailable\b/.test(text)) query.availability = "available";
  else if (/\binstalled\b/.test(text)) query.availability = "installed";
  text = text.replace(
    /\b(not installed|available|installed|verified|tested|claimed|rated|marked|marker|declared|certified)\b/g,
    " "
  );
  text = text.replace(/\b(?:asset\s*#?)(\d+(?:-\d+)?)\b/g, (_, id: string) => {
    query.asset = Number(id.replace("-", ""));
    return " ";
  });
  text = text.replace(/\b(unknown|no|without)\s+(video|continuity|charging)\b/g, (_, op: string, kind: string) => {
    const property = kind === "video" ? "display.alt_mode" : kind === "charging" ? "usb.pd" : "electrical.continuity";
    query.requirements.push(requirement(property, "", "any", op === "unknown" ? "unknown" : "unsupported"));
    return " ";
  });
  text = text.replace(
    /\b(enough wire for|at least|at most|under|over|less than|more than|exactly)?\s*(\d+(?:\.\d+)?)\s*(gbps|gbit\/s|mbps|mbit\/s|watts?|w|amps?|a|volts?|v|mm|cm|meters?|m|ft|feet|inches)\b/g,
    (full: string, op: string, n: string, unit: string) => {
      const amount = Number(n);
      const less = op === "under" || op === "less than";
      const more = op === "over" || op === "more than";
      const length = (
        { mm: 1, cm: 10, m: 1000, meter: 1000, meters: 1000, ft: 304.8, feet: 304.8, inches: 25.4 } as Record<
          string,
          number
        >
      )[unit];
      if (length) {
        const mm = amount * length;
        // A cable of 6 ft is saved as 1829 mm, so that is what 6 ft at least or at most means.
        if (op === "enough wire for") {
          query.stock = true;
          query.remainingMm = Math.ceil(mm);
        } else if (less || op === "at most") query.maximumMm = less ? Math.ceil(mm) - 1 : Math.round(mm);
        else if (more || op === "at least") query.minimumMm = more ? Math.floor(mm) + 1 : Math.round(mm);
        else query.minimumMm = query.maximumMm = Math.round(mm);
        return " ";
      }
      const speed = unit.includes("bit") || unit.endsWith("bps");
      const key = speed
        ? measured
          ? "data.negotiated"
          : "usb.rate"
        : unit.startsWith("w")
          ? measured
            ? "power.sustained"
            : "power.rating"
          : unit.startsWith("v")
            ? "power.voltage"
            : "power.current";
      const scale = speed ? (unit.startsWith("g") ? 1e9 : 1e6) : 1000;
      const value = Math.round(amount * scale);
      if (!Number.isSafeInteger(value)) {
        warnings.push({ kind: "unrecognized", text: full });
        return " ";
      }
      const req = requirement(
        key,
        speed ? "bit/s" : unit.startsWith("w") ? "mW" : unit.startsWith("v") ? "mV" : "mA",
        evidence,
        less ? "lt" : more ? "gt" : op === "at most" ? "lte" : op === "exactly" ? "eq" : "gte"
      );
      req.numberValue = value;
      query.requirements.push(req);
      return " ";
    }
  );
  const rest = text
    .replace(/\b(to|and|with|cables?)\b|[,]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  if (rest) warnings.push({ kind: "unrecognized", text: rest });
  return { query, warnings };
}
