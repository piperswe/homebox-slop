import { it, expect } from "vitest";
import { parseCableQuery } from "./cable-search";
const connectors = [
  { key: "usb.c", label: "USB Type-C", aliases: ["USB-C"], mate: "usb.c", revision: 1, requirements: "" },
];
it("keeps a repeated pair, normalizes thresholds and preserves strict boundaries", () => {
  const { query, warnings } = parseCableQuery("USB-C to USB-C, at least 40 Gbps and 100 W, under 2m", connectors);
  expect(warnings).toEqual([]);
  expect([query.from.connector, query.to.connector]).toEqual(["usb.c", "usb.c"]);
  expect(query.maximumMm).toBe(1999);
  expect(query.requirements).toMatchObject([
    { property: "data.negotiated", numberValue: 40000000000 },
    { property: "power.sustained", numberValue: 100000 },
  ]);
});
it("separates declarations, negatives, unknowns and unrecognized words", () => {
  const { query, warnings } = parseCableQuery("marker 240W without video unknown continuity purple", connectors);
  expect(query.requirements).toMatchObject([
    { comparator: "unsupported" },
    { comparator: "unknown" },
    { evidence: "marker", property: "power.rating" },
  ]);
  expect(warnings).toEqual(["purple"]);
  expect(query.rankText).toBe("");
});
