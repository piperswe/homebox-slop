import { expect, it } from "vitest";
import { proposeProfile, csvField } from "./cable-transfer";

it("uses bounded connector terms and preserves conflicting sources for review", () => {
  const item = { name: "USBCamera", description: "USB-A to USB-C", tags: [] };
  expect(proposeProfile(item).starter).toBe("USB-A ↔ USB-C");
  const conflict = proposeProfile({ ...item, tags: [{ name: "HDMI" }] });
  expect(conflict.starter).toBe("custom");
  expect(conflict.evidence).toEqual(["Description · USB-A to USB-C", "Tag · HDMI"]);
});
it("quotes multiline text and neutralizes spreadsheet formulas", () => {
  expect(csvField('a,"b"\nc')).toBe('"a,""b""\nc"');
  expect(csvField(" =1+2")).toBe('"\' =1+2"');
  expect(csvField(0)).toBe('"0"');
  expect(csvField(null)).toBe('""');
});

it("keeps partial USB hints separate from explicit connector pairs", () => {
  const suggest = (name: string, tag = "") => proposeProfile({ name, description: "", tags: [{ name: tag }] });
  expect(suggest("USB-C to Lightning")).toMatchObject({ starter: "custom", evidence: ["Name · USB-C"] });
  expect(suggest("USB-C to USB-A", "USB-C").starter).toBe("USB-A ↔ USB-C");
  expect(suggest("USB-C ↔ C", "USB-C").starter).toBe("USB-C ↔ USB-C");
  expect(suggest("USB-C to C", "USB-A")).toMatchObject({ starter: "custom", ambiguous: true });
  expect(suggest("HDMI", "USB-C")).toMatchObject({ starter: "custom", ambiguous: true });
});
