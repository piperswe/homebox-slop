import { describe, expect, it } from "vitest";
import type { CableResult, CablesProfile } from "./api/types/data-contracts";
import { basis, byBasis, directionSign, runs, scope } from "./cable-evidence";

const catalog = { methods: { continuity: ["pins"], load: ["power.rating"] } };
const result = (over: Partial<CableResult>) => ({ id: "r", source: "marker", ...over }) as CableResult;
const profile = {
  endpoints: [
    { id: "a", label: "A" },
    { id: "b", label: "B" },
  ],
  paths: [{ id: "p", from: "a", to: "b", direction: "reverse", channels: [{ id: "c", signal: "D+", mapping: "1:1" }] }],
  configurations: [{ id: "k", label: "With tip" }],
} as unknown as CablesProfile;

describe("cable evidence", () => {
  it("counts only a test method as tested", () => {
    expect(
      ["load", "marker", "certification", "manufacturer", "inference", "user"].map(source =>
        basis({ source, outcome: "pass" }, catalog)
      )
    ).toEqual(["tested", "marker", "certified", "claimed", "claimed", "claimed"]);
  });
  it("does not call a test that was not made one", () => {
    expect(basis({ source: "load", outcome: "not_attempted" }, catalog)).toBe("untested");
    expect(basis({ source: "marker", outcome: "not_attempted" }, catalog)).toBe("marker");
  });
  it("shows which way a path runs, and that it is not known", () => {
    const signs = ["forward", "reverse", "both", "unknown"].map(direction => directionSign({ direction }));
    expect(signs).toEqual(["→", "←", "↔", "–"]);
  });
  it("puts measured results before what the cable says of itself", () => {
    const rows = ["manufacturer", "marker", "load", "certification", "continuity"].map(source => result({ source }));
    expect(byBasis(rows, catalog).map(r => r.source)).toEqual([
      "load",
      "continuity",
      "certification",
      "marker",
      "manufacturer",
    ]);
  });
  it("names the end, path, configuration and channel of a result", () => {
    expect(scope(result({}), profile)).toBe("");
    expect(scope(result({ endpointId: "b" }), profile)).toBe("B");
    expect(scope(result({ pathId: "p", channelId: "c", configurationId: "k" }), profile)).toBe(
      "A ← B · With tip · D+ · 1:1"
    );
  });
  it("keeps the results of one run together, and those without a run apart", () => {
    const rows = [
      result({ id: "1", runId: "x" }),
      result({ id: "2" }),
      result({ id: "3", runId: "x" }),
      result({ id: "4" }),
    ];
    expect(runs(rows).map(run => run.rows.map(r => r.id))).toEqual([["1", "3"], ["2"], ["4"]]);
  });
});
