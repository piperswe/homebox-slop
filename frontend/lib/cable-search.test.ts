import { it, expect } from "vitest";
import { emptyQuery, filterCount, forInventory, parseCableQuery, requirement } from "./cable-search";
const connectors = [
  { key: "usb.c", label: "USB Type-C", aliases: ["USB-C"], mate: "usb.c", revision: 1, requirements: "" },
];
it("keeps a repeated pair, normalizes thresholds and preserves strict boundaries", () => {
  const { query, warnings } = parseCableQuery("USB-C to USB-C, at least 40 Gbps and 100 W, under 2m", connectors);
  expect(warnings).toEqual([]);
  expect([query.from.connector, query.to.connector]).toEqual(["usb.c", "usb.c"]);
  expect(query.maximumMm).toBe(1999);
  expect(query.requirements).toMatchObject([
    { property: "data.negotiated", numberValue: 40000000000 },
    { property: "power.sustained", numberValue: 100000 },
  ]);
});
it("separates declarations, negatives, unknowns and unrecognized words", () => {
  const { query, warnings } = parseCableQuery("marker 240W without video unknown continuity purple", connectors);
  expect(query.requirements).toMatchObject([
    { comparator: "unsupported" },
    { comparator: "unknown" },
    { evidence: "marker", property: "power.rating" },
  ]);
  expect(warnings).toEqual([{ kind: "unrecognized", text: "purple" }]);
  expect(query.rankText).toBe("");
});

it.each(["2.5", "3.5", "6.35"])("protects the %s mm jack label from length parsing", size => {
  const label = size + " mm jack";
  const key = "audio." + size.replace(".", "_");
  const catalog = [...connectors, { key, label, aliases: [], mate: "", requirements: "", revision: 1 }];
  const { query, warnings } = parseCableQuery("USB-C to " + label, catalog);
  expect(warnings).toEqual([]);
  expect([query.from.connector, query.to.connector]).toEqual(["usb.c", key]);
  expect(query.minimumMm).toBeUndefined();
  expect(query.maximumMm).toBeUndefined();
  const reversed = parseCableQuery("2m " + label + " to USB-C", catalog);
  expect(reversed.query).toMatchObject({
    from: { connector: key },
    to: { connector: "usb.c" },
    minimumMm: 2000,
    maximumMm: 2000,
  });
});

it("uses remaining stock for a cut request and an exact wire gauge", () => {
  const { query, warnings } = parseCableQuery("16 AWG spool with enough wire for 10 ft", connectors);
  expect(warnings).toEqual([]);
  expect(query.stock).toBe(true);
  expect(query.remainingMm).toBe(3048);
  expect(query.minimumMm).toBeUndefined();
  expect(query.maximumMm).toBeUndefined();
  expect(query.requirements).toMatchObject([
    { property: "wire.gauge", evidence: "any", numberValue: 16, comparator: "eq" },
  ]);
});
it("keeps a finished lead separate from uncut stock", () => {
  const { query } = parseCableQuery("marked 16 AWG cable 2m", connectors);
  expect(query.stock).toBe(false);
  expect(query.minimumMm).toBe(2000);
  expect(query.requirements[0]?.evidence).toBe("claimed");
});

it("requires an available tip configuration for a modular cable query", () => {
  const { query, warnings } = parseCableQuery("2m USB-C cable with appropriate detachable tip", connectors);
  expect(warnings).toEqual([]);
  expect(query).toMatchObject({
    from: { connector: "usb.c" },
    minimumMm: 2000,
    maximumMm: 2000,
    requireTip: true,
    availability: "available",
  });
});

it("resolves location suffixes before connectors and lengths without guessing duplicate names", () => {
  const locations = [
    { id: "a", name: "HDMI 2m", treeString: "Desk > HDMI 2m" },
    { id: "b", name: "HDMI 2m", treeString: "Hall > HDMI 2m" },
    { id: "c", name: "Workshop", treeString: "Workshop" },
  ];
  const parse = (text: string) => parseCableQuery(text, connectors, locations);
  expect(parse("USB-C in Workshop").query).toMatchObject({ locationId: "c", subtree: false });
  const scoped = parse('USB-C under location "Desk > HDMI 2m"');
  expect(scoped.query).toMatchObject({ locationId: "a", subtree: true, from: { connector: "usb.c" } });
  expect(scoped.query.minimumMm).toBeUndefined();
  expect(parse("in HDMI 2m").warnings).toEqual([{ kind: "ambiguous_location", name: "hdmi 2m" }]);
  expect(parse("in USB-C").query.from.connector).toBe("");
  expect(parse("in USB-C").warnings).toEqual([{ kind: "unknown_location", name: "usb-c" }]);
});

it("finds a cable of 6 ft with at least and with at most 6 ft", () => {
  // Such a cable is saved as 1829 mm.
  expect(parseCableQuery("at least 6 ft", connectors).query.minimumMm).toBe(1829);
  expect(parseCableQuery("at most 6 ft", connectors).query.maximumMm).toBe(1829);
  expect(parseCableQuery("6 ft", connectors).query).toMatchObject({ minimumMm: 1829, maximumMm: 1829 });
  expect(parseCableQuery("under 6 ft", connectors).query.maximumMm).toBe(1828);
  expect(parseCableQuery("over 6 ft", connectors).query.minimumMm).toBe(1829);
  // 3 ft is 914.4 mm and is saved as 914 mm, which is less than what a cut of 3 ft takes.
  expect(parseCableQuery("at least 3 ft", connectors).query.minimumMm).toBe(914);
  expect(parseCableQuery("spool with enough wire for 3 ft", connectors).query.remainingMm).toBe(915);
});

it("counts the filters, but not what is beside the list", () => {
  const none = emptyQuery();
  expect(filterCount(none)).toBe(0);
  expect(filterCount({ ...none, text: "usb", sort: "length", stock: true, offset: 25 })).toBe(0);
  expect(
    filterCount({
      ...none,
      from: { ...none.from, connector: "usb.c" },
      minimumMm: 0,
      includeSold: true,
      signals: ["D+", "D-"],
      requirements: [requirement("usb.rate", "bit/s"), requirement("usb.pd", "")],
    })
  ).toBe(6);
});

it("drops the filters that the other kind of inventory does not have", () => {
  const query = {
    ...emptyQuery(),
    kind: "cable",
    directional: true,
    minimumMm: 1000,
    text: "blue",
    locationId: "place",
    requirements: [requirement("wire.gauge", "AWG")],
  };
  const stock = forInventory(query, true);
  expect(stock).toMatchObject({ stock: true, kind: "", directional: false, minimumMm: null });
  expect(stock).toMatchObject({ text: "blue", locationId: "place", requirements: query.requirements });
  expect(query.kind).toBe("cable");
});
