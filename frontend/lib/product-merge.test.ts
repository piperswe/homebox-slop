import { describe, expect, it } from "vitest";

import type { BarcodeProduct } from "./api/types/data-contracts";
import { fieldValue, newTextField, parseProductBarcode, PRODUCT_BARCODE_FIELD } from "./product-barcode";
import { applyDiff, diffProduct, mergeBlankOnly, type ImportForm } from "./product-merge";

const product = (name: string, extra: Partial<BarcodeProduct> = {}) =>
  ({
    item: { name, description: "From a database" },
    manufacturer: "Maker",
    modelNumber: "M-1",
    fields: [newTextField("Format", "Vinyl"), newTextField(PRODUCT_BARCODE_FIELD, "999")],
    ...extra,
  }) as BarcodeProduct;

const empty: ImportForm = {
  name: "",
  description: "",
  manufacturer: "",
  modelNumber: "",
  fields: [],
};
const barcode = parseProductBarcode("036000291452")!;

describe("mergeBlankOnly", () => {
  it("never overwrites what the user typed", () => {
    const { form } = mergeBlankOnly(
      { ...empty, name: "Mine", fields: [newTextField("Format", "Tape")] },
      product("Theirs")
    );
    expect(form.name).toBe("Mine");
    expect(form.description).toBe("From a database");
    expect(form.fields.map(f => f.textValue)).toEqual(["Tape"]);
  });

  it("replaces template defaults and unchanged earlier imports", () => {
    const first = mergeBlankOnly({ ...empty, name: "Template name" }, product("First"), { name: "Template name" });
    expect(first.form.name).toBe("First");
    const edited = { ...first.form, description: "My notes" };
    const second = mergeBlankOnly(edited, product("Second", { fields: [] }), first.auto);
    expect(second.form.name).toBe("Second");
    expect(second.form.description).toBe("My notes");
    expect(second.form.fields).toEqual([]);
  });

  it("does not take the managed barcode fields from a provider", () => {
    expect(mergeBlankOnly(empty, product("x")).form.fields.map(f => f.name)).toEqual(["Format"]);
  });
});

describe("diffProduct", () => {
  const current = {
    name: "Mine",
    description: "",
    manufacturer: "Maker",
    modelNumber: null,
    barcode: "0036000291452",
    fields: [],
  };

  it("lists only differing values and pre-ticks only blank ones", () => {
    const rows = diffProduct(current, product("Theirs"), barcode);
    expect(rows.map(r => [r.id, r.selected])).toEqual([
      ["name", false],
      ["description", true],
      ["modelNumber", true],
      ["field:Format", true],
    ]);
  });

  it("offers the barcode alone when there is no product", () => {
    expect(diffProduct({ ...current, barcode: "" }, null, barcode).map(r => r.id)).toEqual(["barcode"]);
  });

  it("applies only the ticked rows", () => {
    const item = { ...empty, name: "Mine" };
    const rows = diffProduct({ ...current, barcode: "" }, product("Theirs"), barcode);
    const next = applyDiff(item, rows, barcode);
    expect(next.name).toBe("Mine");
    expect(next.modelNumber).toBe("M-1");
    expect(fieldValue(next.fields, PRODUCT_BARCODE_FIELD)).toBe("036000291452");
    expect(fieldValue(next.fields, "Format")).toBe("Vinyl");
  });
});
