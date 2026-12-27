import { describe, expect, it } from "vitest";
import { millimetres, newProfile, pathBetween, removeEndpoint, templates } from "./cable-profile";

describe("cable profiles", () => {
  it("leaves topology and capabilities unknown until observed", () => {
    for (const name of Object.keys(templates) as (keyof typeof templates)[]) {
      const p = newProfile(name);
      expect(p.paths).toEqual([]);
      expect(p.endpoints).toHaveLength(name === "bulk_wire_spool" ? 0 : 2);
      expect(new Set(p.endpoints.map(e => e.id)).size).toBe(p.endpoints.length);
    }
  });
  it("removes only dependent paths and tips", () => {
    const p = newProfile("custom");
    const [a, b] = p.endpoints;
    const path = pathBetween(a!.id, b!.id);
    p.paths.push(path);
    p.configurations.push({ id: crypto.randomUUID(), label: "Tip", tips: [{ interfaceId: a!.id, snapshot: "" }] });
    removeEndpoint(p, a!.id);
    expect(p.paths).toEqual([]);
    expect(p.configurations[0]?.tips).toEqual([]);
    expect(p.endpoints).toEqual([b]);
  });
  it("distinguishes unknown from rounded measurements", () => {
    expect(millimetres("", "ft")).toBeNull();
    expect(millimetres(6, "ft")).toBe(1829);
  });
});
