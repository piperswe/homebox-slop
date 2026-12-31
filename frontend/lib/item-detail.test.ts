import { describe, expect, it } from "vitest";
import { itemPath, itemTabs, requestedSections, resolveItemLink, type DetailFeatures } from "./item-detail";

const ordinary: DetailFeatures = {
  profile: "ordinary",
  issues: true,
  inventory: ["contents", "ownership", "equipment"],
};
const vehicle: DetailFeatures = { ...ordinary, profile: "vehicle" };
const cable: DetailFeatures = {
  ...ordinary,
  profile: "cable",
  missingSections: ["stock"],
};
const spool: DetailFeatures = { ...cable, missingSections: ["compatibility"] };
const id = "03c6e3c5-d064-4119-a761-92f29e066e9f";

describe("adaptive sections", () => {
  it("keeps the eight vehicle tabs stable even when tracking is paused", () => {
    expect(itemTabs({ ...vehicle, issues: false })).toEqual([
      "overview",
      "files",
      "service",
      "issues",
      "ownership",
      "equipment",
      "usage",
      "more",
      "history",
    ]);
  });
  it("starts an ordinary item with the same tabs as a vehicle", () => {
    expect(itemTabs(ordinary)).toEqual([
      "overview",
      "attachments",
      "maintenance",
      "issues",
      "ownership",
      "equipment",
      "contents",
      "history",
    ]);
    expect(itemTabs({ ...ordinary, issues: false })).not.toContain("issues");
  });
  it("puts what only a cable has after the tabs that every item has", () => {
    expect(itemTabs(cable)).toEqual([
      "overview",
      "files",
      "maintenance",
      "issues",
      "ownership",
      "equipment",
      "contents",
      "specifications",
      "history",
    ]);
    expect(itemTabs({ ...spool, inventory: [], issues: false })).toEqual([
      "overview",
      "files",
      "maintenance",
      "specifications",
      "history",
    ]);
  });
  it("fails closed on conflicting profiles", () =>
    expect(itemTabs({ ...vehicle, profile: "conflict" })).toEqual(["overview"]));
});

describe("A01, A02, A14 entry points", () => {
  it.each([
    ["/garage/i", "overview", undefined],
    ["/garage/i?tab=imports", "more", "imports"],
    ["/garage/i?tab=activity", "more", "activity"],
    ["/item/i?tab=contents", "more", "contents"],
    ["/item/i?tab=financial", "ownership", "financial"],
    ["/item/i?tab=attachments", "files", undefined],
    ["/item/i/maintenance", "service", undefined],
    ["/item/i#purchase-details", "ownership", "purchase"],
    ["/item/i#market-value-details", "ownership", "valuation"],
    ["/item/i#warranty-details", "ownership", "warranty"],
    ["/item/i#garage-ownership", "ownership", "warranties"],
    ["/item/i?tab=equipment#garage-ownership", "equipment", undefined],
    ["/garage/i?tab=usage&tab=service", "overview", undefined],
    ["/item/i?tab=__proto__", "overview", undefined],
  ])("%s resolves to %s", (path, tab, section) => {
    expect(resolveItemLink(path!, vehicle)).toMatchObject({ tab, section });
  });
  it.each([ordinary, cable, vehicle])("opens every old link to the money details in the Ownership tab", kind => {
    const cases = [
      ["/item/i?tab=financial", "financial", undefined, undefined],
      ["/item/i#purchase-details", "purchase", "#purchase-details", "#purchase-details"],
      ["/item/i#market-value-details", "valuation", "#market-value-details", "#market-value-details"],
      ["/item/i#warranty-details", "warranty", "#warranty-details", "#warranty-details"],
      ["/item/i#garage-ownership", "warranties", "#garage-ownership", "#garage-ownership"],
    ] as const;
    for (const [path, section, focus, anchor] of cases) {
      const link = resolveItemLink(path, kind);
      expect(link).toMatchObject({ tab: "ownership", section, unavailable: false });
      expect(link).toMatchObject({ focus, anchor });
      // The tidied address has no hash, and still leads to the same place.
      const tidy = itemPath(path, "i", link);
      expect(tidy).toBe("/item/i?tab=ownership&section=" + section);
      expect(resolveItemLink(tidy, kind)).toMatchObject({ tab: "ownership", section, unavailable: false, anchor });
      expect(requestedSections(tidy)).toEqual([section === "warranties" ? "ownership" : "financial"]);
    }
  });
  it("says when an item has no ownership records for a link to open", () => {
    const money = { ...ordinary, missingSections: ["warranties"] };
    expect(resolveItemLink("/item/i#garage-ownership", money)).toMatchObject({ tab: "ownership", unavailable: true });
    expect(resolveItemLink("/item/i?tab=ownership", money)).toMatchObject({ tab: "ownership", unavailable: false });
    expect(resolveItemLink("/item/i?tab=financial", { ...ordinary, inventory: [] })).toMatchObject({
      tab: "overview",
      unavailable: true,
    });
  });
  it("redirects bare Garage and retains ordinary maintenance", () => {
    expect(resolveItemLink("/garage/i", ordinary).tab).toBe("issues");
    expect(resolveItemLink("/item/i?tab=files", ordinary).tab).toBe("attachments");
    expect(resolveItemLink("/item/i/maintenance", ordinary).tab).toBe("maintenance");
  });
  it("routes service evidence on ordinary items and cables", () => {
    for (const profile of [ordinary, cable])
      for (const suffix of ["", "&visit=12345678-1234-1234-1234-123456789012"])
        expect(resolveItemLink("/item/i?tab=service" + suffix, profile)).toMatchObject({
          tab: "maintenance",
          unavailable: false,
        });
  });
  it("honors cable visibility, inventory equipment and setup", () => {
    expect(resolveItemLink("/item/i#cable-profile", cable).tab).toBe("specifications");
    expect(resolveItemLink("/item/i#cable-profile", ordinary).tab).toBe("equipment");
    expect(resolveItemLink("/item/i?tab=equipment", cable).tab).toBe("equipment");
    expect(resolveItemLink("/item/i?tab=equipment", { ...cable, inventory: [] }).tab).toBe("specifications");
  });
  it("opens the old cable tabs at their part of the tab that replaced them", () => {
    const cases = [
      ["testing", cable, "evidence", "#cable-evidence"],
      ["testing", spool, "evidence", "#cable-evidence"],
      ["compatibility", cable, "compatibility", "#cable-compatibility"],
      ["stock", spool, "stock", "#cable-stock"],
    ] as const;
    for (const [old, kind, section, anchor] of cases) {
      const link = resolveItemLink("/item/i?tab=" + old, kind);
      expect(link).toMatchObject({ tab: "specifications", section, anchor, unavailable: false });
      const tidy = itemPath("/item/i?tab=" + old, "i", link);
      expect(tidy).toBe("/item/i?tab=specifications&section=" + section);
      expect(resolveItemLink(tidy, kind)).toMatchObject({ section, anchor, unavailable: false });
    }
    expect(resolveItemLink("/item/i?tab=specifications", cable)).toMatchObject({
      section: undefined,
      anchor: undefined,
    });
  });
  it("says when a cable has no stock, a spool no ports, and another item neither", () => {
    for (const [old, kind] of [
      ["stock", cable],
      ["compatibility", spool],
    ] as const)
      expect(resolveItemLink("/item/i?tab=" + old, kind)).toMatchObject({
        tab: "specifications",
        section: undefined,
        unavailable: true,
      });
    expect(resolveItemLink("/item/i?tab=testing", ordinary)).toMatchObject({ tab: "overview", unavailable: true });
  });
  it("keeps only one well-formed record under its own tab", () => {
    const path = "/item/i?visit=" + id;
    expect(resolveItemLink(path + "#purchase-details", vehicle)).toMatchObject({
      tab: "service",
      record: { kind: "visit", id },
    });
    for (const suffix of ["&appointment=" + id, "&visit=" + id, "&tab=issues"]) {
      expect(resolveItemLink(path + suffix, vehicle)).toMatchObject({ unavailable: true, record: undefined });
    }
    expect(resolveItemLink("/garage/i?appointment=bad", vehicle).record).toBeUndefined();
  });
  it("preserves raw QR context and strips private and one-shot state", () => {
    expect(
      itemPath(
        "/base/garage/i?qr&x=a%20b&x=a+b&%74ab=more&visit=42&VIN=private&section=imports&token=secret#garage-ownership",
        "i"
      )
    ).toBe("/item/i?qr&x=a%20b&x=a+b");
    expect(itemPath("/item/i?x=%2f#custom", "i", { tab: "more", section: "contents" })).toBe(
      "/item/i?x=%2f&tab=more&section=contents#custom"
    );
  });
});

describe("sections an ordinary item shows only when asked", () => {
  it.each([
    ["/item/i", []],
    ["/item/i?tab=overview", []],
    ["/item/i?tab=equipment", ["equipment"]],
    ["/item/i?tab=equipment&section=wheels", ["equipment", "wheels"]],
    ["/item/i?tab=equipment&section=cable", ["equipment", "cable"]],
    ["/item/i?tab=equipment&tab=ownership", []],
    ["/item/i?tab=ownership&section=wheels", ["ownership"]],
    ["/item/i?tab=ownership&section=financial", ["financial"]],
    ["/item/i?tab=ownership&section=warranties", ["ownership"]],
    ["/item/i?tab=maintenance", []],
    ["/item/i?tab=maintenance&section=plans", ["plans"]],
    ["/item/i?tab=service&section=plans", ["plans"]],
    ["/item/i#cable-profile", ["equipment", "cable"]],
    ["/item/i#garage-ownership", ["ownership"]],
    ["/item/i#purchase-details", ["financial"]],
    ["/item/i#market-value-details", ["financial"]],
    ["/base/garage/i", ["issues"]],
    ["/garage/i?tab=ownership", ["ownership"]],
    ["/garage/i/more", []],
  ])("%s asks for %j", (path, sections) => {
    expect(requestedSections(path as string)).toEqual(sections);
  });
  it("still asks for cable setup once the address is tidied", () => {
    const equipment = { ...ordinary, inventory: ["equipment"] as const };
    const link = resolveItemLink("/item/i#cable-profile", equipment);
    expect(requestedSections(itemPath("/item/i#cable-profile", "i", link))).toEqual(["equipment", "cable"]);
  });
  it("says when an item cannot have the service plans a link asks for", () => {
    const link = "/item/i?tab=maintenance&section=plans";
    expect(resolveItemLink(link, { ...ordinary, missingSections: ["plans"] })).toMatchObject({
      tab: "maintenance",
      section: undefined,
      unavailable: true,
    });
    expect(resolveItemLink(link, { ...ordinary, missingSections: ["wheels"] }).unavailable).toBe(false);
  });
  it.each(["/item/i?tab=equipment&section=cable", "/item/i#cable-profile"])(
    "says when %s leads to an item that cannot become a cable",
    link => {
      const equipment = { ...ordinary, inventory: ["equipment"] as const };
      expect(resolveItemLink(link, equipment)).toMatchObject({ section: "cable", unavailable: false });
      expect(resolveItemLink(link, { ...equipment, missingSections: ["cable"] })).toMatchObject({
        tab: "equipment",
        section: undefined,
        unavailable: true,
      });
    }
  );
  it("opens service plans on ordinary items and keeps the section in the address", () => {
    const link = resolveItemLink("/item/i?tab=maintenance&section=plans", ordinary);
    expect(link).toMatchObject({ tab: "maintenance", section: "plans", unavailable: false });
    expect(itemPath("/item/i?tab=service&section=plans", "i", link)).toBe("/item/i?tab=maintenance&section=plans");
  });
});
