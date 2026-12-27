import type { CableRow, EntityOut } from "./api/types/data-contracts";
import type { templates } from "./cable-profile";
import { describeResult } from "./cable-tests";

type Starter = keyof typeof templates;
const patterns: [Starter, RegExp][] = [
  ["USB-A ↔ USB-C", /\busb[ -]?a\s*(?:to|↔|[-/])\s*(?:usb[ -]?)?c\b/i],
  ["USB-A ↔ USB-C", /\busb[ -]?c\s*(?:to|↔|[-/])\s*(?:usb[ -]?)?a\b/i],
  ["USB-C ↔ USB-C", /\busb[ -]?c\s*(?:to|↔|[-/])\s*(?:usb[ -]?)?c\b/i],
  ["HDMI", /\bhdmi\b/i],
  ["RJ45", /\b(?:rj[ -]?45|ethernet)\b/i],
  ["NEMA 5-15 → IEC C13", /\bnema 5-15 (?:to |→ )?(?:iec )?c13\b/i],
];

export function proposeProfile(item: Pick<EntityOut, "name" | "description"> & { tags: { name: string }[] }) {
  const sources = [
    ["Name", item.name],
    ["Description", item.description],
    ...(item.tags ?? []).map(tag => ["Tag", tag.name]),
  ] as const;
  const partial: string[] = [];
  let mentionsA = false;
  const matches = new Map<Starter, string[]>();
  for (const [field, value] of sources) {
    if (!value) continue;
    if (!patterns.some(([key, re]) => key.startsWith("USB") && re.test(value))) {
      for (const usb of value.matchAll(/\busb[ -]?([ac])\b/gi)) {
        partial.push(field + " · " + usb[0]);
        if (usb[1]?.toLowerCase() === "a") mentionsA = true;
      }
    }
    for (const [starter, pattern] of patterns) {
      const hit = value.match(pattern);
      if (hit) matches.set(starter, [...(matches.get(starter) ?? []), field + " · " + hit[0]]);
    }
  }
  const fitsHints =
    partial.length === 0 || matches.has("USB-A ↔ USB-C") || (matches.has("USB-C ↔ USB-C") && !mentionsA);
  const ambiguous = matches.size > 1 || (matches.size === 1 && !fitsHints);
  return {
    starter: !ambiguous && matches.size === 1 ? [...matches.keys()][0]! : ("custom" as Starter),
    evidence: [...matches.values()].flat().concat(partial),
    ambiguous,
  };
}

export function csvField(value: unknown) {
  const text = String(value ?? "");
  const prefix = /^(?:[\t\r\n]|\s*[=+@-])/.test(text) ? "'" : "";
  return '"' + prefix + text.replaceAll('"', '""') + '"';
}
export function cableCSV(rows: CableRow[]) {
  const lines: unknown[][] = [
    [
      "Item ID",
      "Asset",
      "Name",
      "Kind",
      "Connectors",
      "Length (mm)",
      "Remaining (mm)",
      "Installed",
      "Reserved",
      "Sold",
      "Archived",
      "Last test",
      "Evidence summary",
    ],
  ];
  for (const row of rows)
    lines.push([
      row.item.id,
      row.item.assetId,
      row.item.name,
      row.kind,
      row.endpoints.map(e => e.connector).join(" / "),
      row.lengthMm,
      row.remainingMm,
      row.installed,
      row.reserved,
      row.sold,
      row.item.archived,
      row.lastTest,
      row.evidence.map(e => describeResult(e) + " · " + e.observedAt).join("\n"),
    ]);
  return lines.map(line => line.map(csvField).join(",")).join("\r\n") + "\r\n";
}
export function downloadCableCSV(rows: CableRow[]) {
  const link = document.createElement("a");
  const url = URL.createObjectURL(new Blob([cableCSV(rows)], { type: "text/csv;charset=utf-8" }));
  link.href = url;
  link.download = "cable-summary.csv";
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}
