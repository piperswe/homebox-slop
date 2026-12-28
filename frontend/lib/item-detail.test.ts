import { describe, expect, it } from "vitest";
import { legacyItemPath, itemPath, itemTabs, resolveItemLink, type DetailFeatures } from "./item-detail";

const ordinary: DetailFeatures = {
  profile: "ordinary",
  issues: true,
  inventory: ["contents", "financial", "ownership", "equipment"],
};
const vehicle: DetailFeatures = { ...ordinary, profile: "vehicle" };
const cable: DetailFeatures = {
  ...ordinary,
  profile: "cable",
  cable: { testing: true, compatibility: true, spool: false },
};
const id = "03c6e3c5-d064-4119-a761-92f29e066e9f";

describe("adaptive sections", () => {
  it("keeps the eight vehicle tabs stable even when tracking is paused", () => {
    expect(itemTabs({ ...vehicle, issues: false })).toEqual([
      "overview",
      "service",
      "issues",
      "equipment",
      "usage",
      "ownership",
      "files",
      "more",
    ]);
  });
  it("keeps ordinary history next to maintenance", () => {
    expect(itemTabs(ordinary)).toEqual([
      "overview",
      "attachments",
      "financial",
      "equipment",
      "ownership",
      "contents",
      "issues",
      "maintenance",
    ]);
    expect(itemTabs({ ...ordinary, issues: false })).not.toContain("issues");
  });
  it("orders cable capabilities and preserves device equipment", () => {
    expect(itemTabs(cable)).toEqual([
      "overview",
      "specifications",
      "testing",
      "compatibility",
      "issues",
      "files",
      "financial",
      "equipment",
      "ownership",
      "contents",
      "maintenance",
    ]);
    expect(
      itemTabs({ ...cable, cable: { testing: false, compatibility: false, spool: true }, inventory: [], issues: false })
    ).toEqual(["overview", "specifications", "stock", "files", "maintenance"]);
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
    ["/item/i#garage-ownership", "ownership", "warranties"],
    ["/item/i?tab=equipment#garage-ownership", "equipment", undefined],
    ["/garage/i?tab=usage&tab=service", "overview", undefined],
    ["/item/i?tab=__proto__", "overview", undefined],
  ])("%s resolves to %s", (path, tab, section) => {
    expect(resolveItemLink(path!, vehicle)).toMatchObject({ tab, section });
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
    expect(resolveItemLink("/item/i?tab=stock", cable).unavailable).toBe(true);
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

it.each([
  ["files", false, "/item/i?qr&tab=attachments"],
  ["testing", false, "/item/i?qr&tab=equipment#cable-profile"],
  ["service", false, "/item/i/maintenance?qr"],
  ["service", true, "/garage/i?qr&tab=service"],
  ["more&section=imports", true, "/garage/i?qr&tab=imports"],
  ["more&section=contents", true, "/item/i?qr&tab=contents"],
  ["equipment", true, undefined],
] as const)("resolves pilot tab %s after rollback", (tab, vehicle, expected) => {
  expect(legacyItemPath("/item/i?qr&tab=" + tab + "&vin=private", "i", vehicle)).toBe(expected);
});

it.each(["maintenance", "service"])("keeps ordinary %s record links after rollback", tab => {
  const id = "01234567-89ab-cdef-0123-456789abcdef";
  for (const key of ["visit", "appointment"]) {
    expect(legacyItemPath("/item/i?tab=" + tab + "&" + key + "=" + id, "i", false)).toBe(
      "/item/i/maintenance?" + key + "=" + id
    );
  }
  expect(legacyItemPath("/item/i?tab=issues", "i", false)).toBe("/garage/i?tab=issues");
});
