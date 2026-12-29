import type { CablesObservation, CableResult, CablesProperty } from "./api/types/data-contracts";

/** Stored values that have a display name. Other text is valid and shown as typed. */
export const knownKeys: Partial<Record<string, readonly string[]>> = {
  "marker.state": ["present", "absent", "unreadable", "not_applicable", "not_tested"],
  "power.polarity": ["positive", "negative"],
};

export function blankObservation(source: string): CablesObservation {
  return { source, property: "", unit: "", members: [], notes: "", outcome: "not_attempted", status: "unknown" };
}

export function selectValue(o: CablesObservation, p?: CablesProperty) {
  o.numberValue = o.boolValue = o.keyValue = o.mode = o.range = null;
  o.members = [];
  o.unit = p?.unit ?? "";
  if (!p || o.status === "unknown" || o.status === "not_applicable") return;
  if (p.kind === "mode") o.mode = { width: 0, height: 0, refreshMhz: 0, chroma: "", hdr: "" };
  if (p.kind === "range") o.range = { lower: 0, upper: 0, lowerInclusive: true, upperInclusive: true };
}

export function describeResult(r: CableResult) {
  const value =
    r.numberValue ??
    r.boolValue ??
    r.keyValue ??
    (r.members?.length ? r.members.join(", ") : undefined) ??
    (r.mode
      ? [
          r.mode.width + "×" + r.mode.height,
          r.mode.refreshMhz + " mHz",
          r.mode.hdr,
          r.mode.chroma,
          r.mode.depthBits ? r.mode.depthBits + " bit" : "",
        ]
          .filter(Boolean)
          .join(" ")
      : undefined) ??
    (r.range
      ? (r.range.lowerInclusive ? "[" : "(") +
        r.range.lower +
        ", " +
        r.range.upper +
        (r.range.upperInclusive ? "]" : ")")
      : "");
  return [
    r.property,
    String(value),
    r.unit,
    r.source,
    r.status,
    r.outcome,
    r.verified ? "Verified" : "",
    r.conflict ? "Conflict" : "",
    r.needsRetest ? "Needs retest" : "",
    r.corrected ? "Corrected" : "",
  ]
    .filter(Boolean)
    .join(" · ");
}
