import { describe, expect, test } from "vitest";
import { LabelmakerBarcodeFormat, LabelmakerContentType } from "../../../lib/api/types/data-contracts";
import {
  compatibleEntitySources,
  dotsPerModule,
  estimateLinearModules,
  findSource,
  MIN_DOTS_PER_MODULE,
  sampleContentForSource,
} from "./barcode-sources";

describe("label barcode sources and density", () => {
  test("matches the renderer's linear module widths", () => {
    expect(estimateLinearModules("code128", "12")).toBe(57);
    expect(estimateLinearModules("code128", "123")).toBe(68);
    expect(estimateLinearModules("code128", "12345")).toBe(79);
    expect(estimateLinearModules("code128", "ABC-12345678")).toBe(134);
    expect(estimateLinearModules("code39", "Garage shelf")).toBe(311);
    expect(estimateLinearModules("code39", "ABC-12345678")).toBe(181);
    expect(dotsPerModule("code128", "12", 55, 180)).toBeLessThan(MIN_DOTS_PER_MODULE);
    expect(dotsPerModule("code128", "ABC-12345678", 160, 180)).toBeGreaterThanOrEqual(MIN_DOTS_PER_MODULE);
    expect(dotsPerModule("code39", "Garage shelf", 300, 180)).toBeLessThan(MIN_DOTS_PER_MODULE);
    expect(dotsPerModule("code39", "ABC-12345678", 220, 180)).toBeGreaterThanOrEqual(MIN_DOTS_PER_MODULE);
  });

  test("keeps entity-specific sources distinct and offers asset IDs for retail barcodes", () => {
    expect(findSource("location_name")?.value).toBe("location_name");
    expect(findSource("url")?.value).toBe("url");
    expect(sampleContentForSource("url")).toContain("/location/");
    expect(
      compatibleEntitySources({
        format: LabelmakerBarcodeFormat.BarcodeEAN13,
        name: "EAN-13",
        description: "",
        is2D: false,
        maxLength: 13,
        contentType: LabelmakerContentType.ContentTypeNumeric,
      }).map(({ value }) => value)
    ).toContain("asset_id");
  });
});
