import { describe, expect, it } from "vitest";

import { changePreset, labelPresetDimensions, presetOfSize } from "./label-preset";

const presets = [
  { key: "brother_tze_12mm", height: 10.8, tapeMm: 12 },
  { key: "brother_tze_24mm", height: 18.1, tapeMm: 24 },
  { key: "brother_dk2205", height: 29 },
];
const saved = { preset: "brother_tze_12mm", width: 35, height: 10.8, dpi: 180, autoLength: false };

describe("changePreset", () => {
  it("sizes the label for the tape picked", () => {
    expect(changePreset("brother_tze_24mm", saved, presets)).toEqual({
      settings: { height: 18.1, dpi: 180 },
      autoLength: true,
      dropSheetLayout: true,
    });
  });

  it("restores the saved tape settings on picking the saved preset again", () => {
    expect(changePreset("brother_tze_12mm", saved, presets)).toEqual({
      settings: { width: 35, height: 10.8, dpi: 180 },
      autoLength: false,
      dropSheetLayout: false,
    });
  });

  it("restores a saved non-tape preset after a detour through tape", () => {
    const die = { preset: "brother_dk2205", width: 62, height: 40, dpi: 300, autoLength: false };
    expect(changePreset("brother_dk2205", die, presets)).toEqual({
      settings: { width: 62, height: 40, dpi: 300 },
      autoLength: false,
      dropSheetLayout: false,
    });
  });

  it("turns auto length off for other presets", () => {
    expect(changePreset("brother_dk2205", saved, presets)).toEqual({
      settings: { dpi: 300 },
      autoLength: false,
      dropSheetLayout: true,
    });
  });
});

describe("new preset dimensions", () => {
  it("uses the new continuous paper tape height, not the previous label's height", () => {
    expect(labelPresetDimensions({ width: 62, height: 15.24 })).toEqual({ width: 62, height: 15.24 });
  });
  it("sets printable P-touch height and resolution", () => {
    expect(labelPresetDimensions({ width: 20, height: 10.8, tapeMm: 12 })).toEqual({
      width: 20,
      height: 10.8,
      dpi: 180,
    });
  });
});

describe("presetOfSize", () => {
  const sizes = [
    { key: "custom", width: 0, height: 0 },
    { key: "tape", width: 66.7, height: 25.4, tapeMm: 24 },
    { key: "roll", width: 66.7, height: 25.4, continuous: true },
    { key: "avery_5160", width: 66.7, height: 25.4 },
    { key: "avery_5260", width: 66.7, height: 25.4 },
  ];

  it("finds the first sheet or die-cut label of that size, also after a conversion", () => {
    expect(presetOfSize({ width: 66.7, height: 25.4 }, sizes)?.key).toBe("avery_5160");
    expect(presetOfSize({ width: 2.626 * 25.4, height: 25.4 }, sizes)?.key).toBe("avery_5160");
  });

  it("does not turn a label around or round it", () => {
    expect(presetOfSize({ width: 25.4, height: 66.7 }, sizes)).toBeUndefined();
    expect(presetOfSize({ width: 66, height: 25.4 }, sizes)).toBeUndefined();
    expect(presetOfSize({ width: 0, height: 0 }, sizes)).toBeUndefined();
  });
});
