import { describe, expect, it, vi } from "vitest";
import { editableLength, millimetres, newProfile, pathBetween, removeEndpoint, templates } from "./cable-profile";

describe("cable profiles", () => {
  it("generates distinct v4 IDs when randomUUID is unavailable on HTTP", () => {
    vi.stubGlobal("crypto", { getRandomValues: crypto.getRandomValues.bind(crypto) });
    try {
      const [a, b] = newProfile("custom").endpoints;
      const ids = [a!.id, b!.id, pathBetween(a!.id, b!.id).id];
      expect(new Set(ids).size).toBe(3);
      for (const id of ids) expect(id).toMatch(/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/);
    } finally {
      vi.unstubAllGlobals();
    }
  });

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
  it("shows a stored length in the unit that gives back the same length", () => {
    expect(editableLength(1829, "ft")).toEqual({ value: 6, unit: "ft" });
    expect(editableLength(1829, "m")).toEqual({ value: 1.829, unit: "m" });
    expect(editableLength(30_000, "m")).toEqual({ value: 30, unit: "m" });
    expect(editableLength(0, "ft")).toEqual({ value: 0, unit: "ft" });
    for (const unit of ["ft", "in", "m"] as const)
      for (const mm of [1, 7, 499, 914, 915, 1000, 1828, 1830, 12_345, 999_999, 1_000_000_000]) {
        const shown = editableLength(mm, unit);
        expect(millimetres(shown.value, shown.unit), `${mm} mm in ${unit}`).toBe(mm);
      }
  });
});
