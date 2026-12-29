import { expect, test } from "vitest";
import type { LabelmakerLabelPreset } from "./api/types/data-contracts";
import { sheetArtworkOverflows, validLabelTemplate, validSheetGeometry } from "./label-template-validation";

const sheet = {
  pageWidth: 215.9,
  pageHeight: 279.4,
  columns: 3,
  rows: 10,
  marginLeft: 4.8,
  marginTop: 12.7,
  gutterH: 3.2,
  gutterV: 0,
};

test("checks API ranges and both edges of calibrated sheet artwork", () => {
  expect(validSheetGeometry(sheet, 0, 0)).toBe(true);
  for (const change of [{ rows: 101 }, { columns: 51 }, { columns: 3.5 }, { marginLeft: -5 }, { pageWidth: 1500 }]) {
    expect(validSheetGeometry({ ...sheet, ...change }, 0, 0)).toBe(false);
  }
  expect(validSheetGeometry(null, 51, 0)).toBe(false);
  expect(sheetArtworkOverflows(sheet, 66.7, 25.4, 0, 0, null)).toBe(false);
  expect(sheetArtworkOverflows(sheet, 66.7, 25.4, 10, 0, null)).toBe(true);
  expect(sheetArtworkOverflows(sheet, 66.7, 25.4, -8, 0, null)).toBe(true);
  const stock: LabelmakerLabelPreset = {
    key: "fixture",
    name: "Fixture sheet",
    brand: "Fixture",
    description: "",
    width: 66.7,
    height: 25.4,
    sheetLayout: sheet,
    continuous: false,
    twoColor: false,
    tapeMm: 0,
  };
  expect(sheetArtworkOverflows(sheet, 25.4, 66.7, 0, 0, stock)).toBe(false);
  expect(sheetArtworkOverflows(sheet, 25.4, 66.7, 10, 0, stock)).toBe(true);
});

test("label creation and save share validation of the transmitted dimensions and DPI", () => {
  const template = { name: "Fixture", description: "", width: 0.5, height: 29, dpi: 300, outputFormat: "png" };
  expect(validLabelTemplate(template)).toBe(true);
  for (const change of [{ width: 0 }, { height: 1001 }, { dpi: 300.5 }, { name: "  " }, { outputFormat: "svg" }]) {
    expect(validLabelTemplate({ ...template, ...change })).toBe(false);
  }
});
