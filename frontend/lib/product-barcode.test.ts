import { describe, expect, it } from "vitest";

import {
  barcodesEquivalent,
  barcodeVariants,
  contractUpcE,
  displaceTemplateBarcode,
  expandUpcE,
  fieldValue,
  gtinEquivalents,
  newTextField,
  normalizeProductBarcode,
  parseProductBarcode,
  PRODUCT_BARCODE_RAW_FIELD,
  setProductBarcode,
  snapshotProductBarcode,
  TEMPLATE_BARCODE_FIELD,
  templateBarcode,
  type BarcodeHolder,
} from "./product-barcode";
import vectors from "../../backend/pkgs/gtin/testdata/vectors.json";

const A = "036000291452";
const B = "4006381333931";
const C = "96385074";

describe("parseProductBarcode", () => {
  it("accepts UPC-A, EAN-13 and EAN-8 with a valid check digit", () => {
    expect(parseProductBarcode(A)).toEqual({
      raw: A,
      code: A,
      symbology: "UPC-A",
    });
    expect(parseProductBarcode(B)?.symbology).toBe("EAN-13");
    expect(parseProductBarcode(C)?.symbology).toBe("EAN-8");
  });

  it("rejects a bad check digit, other lengths and non-digits", () => {
    for (const bad of ["036000291453", "4006381333932", "96385075", "12345", "abc", "", "602508888073"]) {
      expect(parseProductBarcode(bad)).toBeNull();
    }
  });

  it("collapses a leading-zero EAN-13 to UPC-A and keeps the raw value", () => {
    expect(parseProductBarcode(` 0 ${A} `)).toEqual({
      raw: `0 ${A}`,
      code: A,
      symbology: "UPC-A",
    });
    expect(barcodesEquivalent(A, `0${A}`)).toBe(true);
    expect(barcodesEquivalent(A, B)).toBe(false);
    expect(barcodeVariants(A)).toEqual([A, `0${A}`]);
    expect(barcodeVariants(B)).toEqual([B]);
    expect(barcodeVariants(C)).toEqual([C]);
  });

  it("expands 8-digit UPC-E and accepts already-expanded 12/13-digit UPC-E from zxing-wasm", () => {
    expect(parseProductBarcode("04252614", "UPC_E")).toEqual({
      raw: "04252614",
      code: "042100005264",
      symbology: "UPC-E",
    });
    expect(parseProductBarcode("0042100005264", "UPCE")).toEqual({
      raw: "0042100005264",
      code: "042100005264",
      symbology: "UPC-E",
    });
    expect(parseProductBarcode("042100005264", "UPCE")).toEqual({
      raw: "042100005264",
      code: "042100005264",
      symbology: "UPC-E",
    });
    expect(parseProductBarcode("04252615", "UPC-E")).toBeNull();
    expect(parseProductBarcode("0042100005265", "UPCE")).toBeNull();
  });

  it("round-trips UPC-E expansion/contraction and respects symbology in GTIN equivalents", () => {
    for (const upce of ["04252614", "01234538", "01234545", "01234569"]) {
      const expanded = expandUpcE(upce)!;
      expect(contractUpcE(expanded)).toBe(upce);
    }
    // UPCE format includes 13-digit, 12-digit, and 8-digit forms.
    expect(gtinEquivalents("0042100005264", "UPCE")).toEqual(
      expect.arrayContaining(["0042100005264", "042100005264", "04252614"])
    );
    expect(gtinEquivalents("04252614", "UPCE")).toEqual(
      expect.arrayContaining(["04252614", "042100005264", "0042100005264"])
    );
    // EAN-8 or untyped 8-digit values are never expanded as UPC-E.
    expect(gtinEquivalents("12345670", "EAN8")).toEqual(["12345670"]);
    expect(gtinEquivalents("12345670")).toEqual(["12345670"]);
    // UPC-A equates 12-digit and leading-zero 13-digit without contracting to an 8-digit EAN-8.
    expect(gtinEquivalents("042100005264", "UPCA")).toEqual(["042100005264", "0042100005264"]);
    expect(gtinEquivalents("BOX-12")).toEqual(["BOX-12"]);
  });
});

describe("shared vectors", () => {
  // The server reads the same file, so the two parsers accept the same codes.
  it("parses every vector as the server does", () => {
    expect(vectors.parse.length).toBeGreaterThan(0);
    for (const { input, code } of vectors.parse as { input: string; code: string | null }[]) {
      expect(parseProductBarcode(input)?.code ?? null, JSON.stringify(input)).toBe(code);
    }
  });

  it("spells a code the ways the server does", () => {
    for (const { code, variants } of vectors.variants) {
      expect(barcodeVariants(code), code).toEqual(variants);
    }
  });
});

describe("the item's barcode and its raw scan", () => {
  const other = { ...newTextField("Colour", "red"), id: "1" };
  const item = (productBarcode: string, fields = [other]): BarcodeHolder => ({ productBarcode, fields });

  it("sets, updates and removes the barcode and the raw scan without touching other fields", () => {
    const added = setProductBarcode(item(""), A, `0${A}`);
    expect(added.productBarcode).toBe(A);
    expect(added.fields).toHaveLength(2);
    expect(added.fields[0]).toBe(other);
    expect(fieldValue(added.fields, PRODUCT_BARCODE_RAW_FIELD)).toBe(`0${A}`);

    const withIds = { ...added, fields: added.fields.map((f, i) => ({ ...f, id: String(i + 1) })) };
    const updated = setProductBarcode(withIds, B, B);
    expect(updated.productBarcode).toBe(B);
    expect(updated.fields.map(f => f.id)).toEqual(["1", "2"]);
    expect(setProductBarcode(updated, "", "")).toEqual({ productBarcode: "", fields: [other] });
  });

  it("never stores the code in a custom field, and never reads one as the code", () => {
    const own = newTextField(TEMPLATE_BARCODE_FIELD, B);
    const set = setProductBarcode(item("", [own]), A, A);
    expect(set.fields.filter(f => f.name === TEMPLATE_BARCODE_FIELD)).toEqual([own]);
    expect(snapshotProductBarcode(item("", [own])).value).toBe("");
    // Clearing the barcode leaves the owner's field of that name alone.
    expect(setProductBarcode(set, "", "").fields).toEqual([own]);
  });

  const loadedItem = setProductBarcode(item(""), A, `0${A}`);
  const loaded = snapshotProductBarcode(loadedItem);
  const save = (value: string, applied: ReturnType<typeof parseProductBarcode> = null) =>
    normalizeProductBarcode({ ...loadedItem, productBarcode: value }, loaded, applied);
  const raw = (saved: ReturnType<typeof save>) => fieldValue(saved?.fields ?? [], PRODUCT_BARCODE_RAW_FIELD);

  it("leaves an untouched value alone, even an invalid one", () => {
    const stored = setProductBarcode(item("", []), "not-a-code", "x");
    expect(normalizeProductBarcode(stored, snapshotProductBarcode(stored))).toBe(stored);
  });

  it("restores the stored raw value when an applied lookup is undone", () => {
    const applied = parseProductBarcode("4006381333931")!;
    const stored = setProductBarcode(item("", []), "036000291452", "0036000291452");
    const scanned = setProductBarcode(stored, applied.code, applied.raw);
    const undone = { ...scanned, productBarcode: "036000291452" };
    expect(normalizeProductBarcode(undone, snapshotProductBarcode(stored), applied)).toEqual(stored);

    const cleared = { ...setProductBarcode(item("", []), applied.code, applied.raw), productBarcode: "" };
    expect(normalizeProductBarcode(cleared, snapshotProductBarcode(item("", [])), applied)).toEqual(item("", []));
  });

  it("refuses a second raw-scan field", () => {
    const stored = setProductBarcode(item("", []), "036000291452", "036000291452");
    const doubled = { ...stored, fields: [...stored.fields, newTextField(PRODUCT_BARCODE_RAW_FIELD, "nonsense")] };
    expect(normalizeProductBarcode(doubled, snapshotProductBarcode(stored))).toBeNull();
    // One that was stored that way already does not block a save.
    expect(normalizeProductBarcode(doubled, snapshotProductBarcode(doubled))).toBe(doubled);
  });

  it("reads a template's barcode only from one valid text field", () => {
    const field = (textValue: string, type = "text") => ({ name: TEMPLATE_BARCODE_FIELD, type, textValue });
    expect(templateBarcode([field(A)])).toBe(A);
    expect(templateBarcode([field(`0${A}`)])).toBe(`0${A}`);
    expect(templateBarcode([field("not a code")])).toBe("");
    expect(templateBarcode([field(A, "number")])).toBe("");
    expect(templateBarcode([field(A), field(B)])).toBe("");
    expect(templateBarcode([{ name: "Colour", type: "text", textValue: A }])).toBe("");
    expect(templateBarcode(null)).toBe("");
  });

  it("displaces a template's raw scan only when the item has none", () => {
    const template = [{ name: TEMPLATE_BARCODE_FIELD }, { name: PRODUCT_BARCODE_RAW_FIELD }];
    expect(displaceTemplateBarcode([], template).map(f => [f.name, f.textValue])).toEqual([
      [PRODUCT_BARCODE_RAW_FIELD, ""],
    ]);
    // The code is sent as the item's barcode, not as a field.
    expect(displaceTemplateBarcode([], [{ name: TEMPLATE_BARCODE_FIELD }])).toEqual([]);
    const own = setProductBarcode(item("", []), "036000291452", "036000291452").fields;
    expect(displaceTemplateBarcode(own, template)).toEqual(own);
  });

  it("refuses a changed invalid value and drops a cleared one", () => {
    expect(save("123")).toBeNull();
    expect(save("")).toEqual({ productBarcode: "", fields: [other] });
  });

  it("canonicalises a typed value and keeps what was typed as raw", () => {
    const saved = save("400638 1333931")!;
    expect(saved.productBarcode).toBe(B);
    expect(raw(saved)).toBe("400638 1333931");
  });

  it("keeps the original raw value for an equivalent code", () => {
    const saved = save(` ${A}`)!;
    expect(saved.productBarcode).toBe(A);
    expect(raw(saved)).toBe(`0${A}`);
  });

  it("does not attach a stale scan to a later edit", () => {
    const scanned = parseProductBarcode(B);
    expect(raw(save(B, { ...scanned!, raw: "scan of B" }))).toBe("scan of B");
    expect(raw(save(C, { ...scanned!, raw: "scan of B" }))).toBe(C);
  });
});
