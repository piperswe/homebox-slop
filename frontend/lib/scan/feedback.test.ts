import { describe, expect, it } from "vitest";
import type { ReadResult } from "zxing-wasm/reader";
import { updateScanFeedback } from "./feedback";
import { mapReadResults, mapUnreadableResults, type ScanFrame } from "./result";

function hit(format: ReadResult["format"], corners: number[][], isValid = false): ReadResult {
  const [topLeft, topRight, bottomRight, bottomLeft] = corners.map(([x, y]) => ({ x, y }));
  return { format, position: { topLeft, topRight, bottomRight, bottomLeft }, isValid, text: "LABEL" } as ReadResult;
}

const qr = hit("QRCode", [
  [782, 346],
  [985, 341],
  [988, 545],
  [786, 548],
]);
const strip = hit("RMQRCode", [
  [831, 345],
  [839, 1065],
  [715, 1068],
  [712, 346],
]);
const micro = hit("MicroQRCode", [
  [798, 355],
  [917, 355],
  [917, 470],
  [798, 470],
]);
const another = hit("QRCode", [
  [303, 355],
  [421, 355],
  [421, 475],
  [303, 475],
]);

describe("unreadable barcode geometry", () => {
  it("drops a phantom rMQR strip and still accepts valid rMQR barcodes", () => {
    const expected = { x: 782, y: 341, width: 206, height: 207 };
    expect(mapUnreadableResults([strip, qr]).map(box => box.boundingBox)).toEqual([expected]);
    expect(mapUnreadableResults([strip])).toHaveLength(1);
    const valid = { ...strip, isValid: true };
    expect(mapUnreadableResults([valid])).toEqual([]);
    expect(mapReadResults([valid])[0]).toMatchObject({ format: "RMQRCode", rawValue: "LABEL" });
  });

  it("drops nested candidates across formats and retains spatially separate codes", () => {
    expect(mapUnreadableResults([micro, qr])).toEqual(mapUnreadableResults([qr]));
    expect(mapUnreadableResults([another, micro, qr])).toEqual(mapUnreadableResults([qr, another]));
  });

  it("drops empty positions and never turns diagnostic text into a barcode", () => {
    const empty = hit("QRCode", [
      [0, 0],
      [0, 0],
      [0, 0],
      [0, 0],
    ]);
    expect(mapUnreadableResults([empty])).toEqual([]);
    expect(mapUnreadableResults([qr])[0]).not.toHaveProperty("rawValue");
    expect(mapReadResults([qr])).toEqual([]);
  });

  it("filters tiny noise candidates without dropping wide, thin bars", () => {
    const speck = hit("DataMatrix", [
      [35, 50],
      [60, 50],
      [60, 77],
      [35, 77],
    ]);
    const linear = hit("Code128", [
      [100, 80],
      [225, 80],
      [225, 82],
      [100, 82],
    ]);
    expect(mapUnreadableResults([speck, linear]).map(code => code.boundingBox)).toEqual([
      { x: 100, y: 80, width: 125, height: 2 },
    ]);
  });
});

describe("scan feedback", () => {
  const empty: ScanFrame = { width: 1920, height: 1080, barcodes: [], unreadable: [] };
  const read = { ...empty, barcodes: mapReadResults([{ ...qr, isValid: true }]) };
  const unreadable = { ...empty, unreadable: mapUnreadableResults([qr]) };

  it("keeps the last successful geometry through the four-angle deskew cycle", () => {
    const one = updateScanFeedback(null, read);
    const two = updateScanFeedback(one, unreadable);
    const three = updateScanFeedback(two, empty);
    const four = updateScanFeedback(three, empty);
    expect([one, two, three, four].map(state => state.frame)).toEqual([read, read, read, read]);
    expect(updateScanFeedback(four, { ...read })).toMatchObject({ status: "read", missed: 0 });
    const skippedDiagnostic = updateScanFeedback(four, empty);
    expect(skippedDiagnostic.status).toBe("read");
    expect(updateScanFeedback(skippedDiagnostic, unreadable).status).toBe("unreadable");
    expect(updateScanFeedback(skippedDiagnostic, empty)).toMatchObject({ status: "empty", frame: empty });
  });

  it("holds unreadable until the next diagnostic pass and immediately prefers a read", () => {
    const one = updateScanFeedback(null, unreadable);
    const two = updateScanFeedback(one, empty);
    expect(two).toMatchObject({ status: "unreadable", frame: unreadable });
    expect(updateScanFeedback(two, empty).status).toBe("empty");
    expect(updateScanFeedback(two, read)).toMatchObject({ status: "read", frame: read });
    expect(updateScanFeedback(null, empty).status).toBe("empty");
  });
});
