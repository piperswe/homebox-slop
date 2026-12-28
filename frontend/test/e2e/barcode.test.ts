import { expect, it } from "vitest";
import { renderBarcode } from "./barcode";

it.each(["QRCode", "Code128"] as const)("renders %s with requested scale and white quiet zones", async format => {
  const symbol = await renderBarcode("Fixture 123", format, { scale: 1, addQuietZones: false });
  const withMargin = await renderBarcode("Fixture 123", format, { scale: 1 });
  const scaled = await renderBarcode("Fixture 123", format);
  expect(withMargin.width).toBeGreaterThan(symbol.width);
  expect(scaled.width).toBe(withMargin.width * 2);
  expect(scaled.height).toBe(withMargin.height * 2);
  expect(scaled.pixels).toHaveLength(scaled.width * scaled.height);
  expect(new Set(scaled.pixels)).toEqual(new Set([0, 255]));

  const y = Math.floor(scaled.height / 2);
  const row = scaled.pixels.slice(y * scaled.width, (y + 1) * scaled.width);
  expect(row[0]).toBe(255);
  expect(row.at(-1)).toBe(255);
  expect(row).toContain(0);
  if (format === "QRCode") {
    expect(withMargin.height).toBeGreaterThan(symbol.height);
    expect(scaled.pixels.slice(0, scaled.width)).not.toContain(0);
  }
});
