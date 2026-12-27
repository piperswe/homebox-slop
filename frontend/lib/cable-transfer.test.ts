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
