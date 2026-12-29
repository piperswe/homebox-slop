import { describe, expect, it } from "vitest";
import { priceToSave, sectionForHash, shownPrice } from "./item-form";

describe("item form links", () => {
  it.each([
    ["#purchase", "purchase"],
    ["#edit-purchasePrice", "purchase"],
    ["#edit-estimatedMarketValueDate", "market-value"],
    ["#edit-warrantyExpires", "warranty"],
    ["#edit-soldNotes", "sale"],
    ["#custom-fields", "custom-fields"],
    ["#edit-serialNumber", undefined],
    ["#attachment-1", undefined],
    ["", undefined],
  ])("%s opens %s", (hash, section) => expect(sectionForHash(hash)).toBe(section));
});

describe("prices of zero", () => {
  it("shows zero only when it was entered as the price", () => {
    expect(shownPrice(0, false)).toBe("");
    expect(shownPrice(0, true)).toBe(0);
    expect(shownPrice(12.5, false)).toBe(12.5);
  });
  it.each([
    ["", false, { price: 0, known: undefined }],
    ["", true, { price: 0, known: false }],
    [null, true, { price: 0, known: false }],
    [0, false, { price: 0, known: true }],
    [0, true, { price: 0, known: true }],
    [9.99, false, { price: 9.99, known: undefined }],
  ])("saves %j (known before: %s) as %j", (entered, known, saved) => {
    expect(priceToSave(entered, known)).toEqual(saved);
  });
});
