import { describe, expect, test } from "vitest";
import type { ValueItem, ValueReport } from "../api/types/data-contracts";
import {
  type Filters,
  barWidth,
  buildIndex,
  filterItems,
  groupByLocation,
  groupByTag,
  inventoryRows,
  isCurrentReport,
  summarize,
  toCsv,
  treeOptions,
  valueParent,
} from "./model";

test("moves up only when the value hierarchy can reach a root", () => {
  const nodes = new Map(
    Object.entries({
      root: {},
      child: { parentId: "root" },
      self: { parentId: "self" },
      a: { parentId: "b" },
      b: { parentId: "a" },
      belowCycle: { parentId: "a" },
      orphan: { parentId: "deleted" },
      belowOrphan: { parentId: "orphan" },
    })
  );
  expect(valueParent(nodes, "child")).toBe("root");
  for (const id of ["root", "self", "a", "b", "belowCycle", "orphan", "belowOrphan", "deleted"]) {
    expect(valueParent(nodes, id)).toBe("");
  }
});

const tag = (id: string, name: string, parentId?: string, isVehicle = false) => ({
  id,
  name,
  parentId,
  isVehicle,
  color: "",
  icon: "",
});

const item = (id: string, value: number | undefined, more: Partial<ValueItem> = {}): ValueItem => ({
  id,
  name: id,
  quantity: 1,
  value,
  valueSource: value === undefined ? "" : "estimate",
  isVehicle: false,
  asOf: "",
  tagIds: [],
  ...more,
});

const report: ValueReport = {
  history: [],
  locations: [
    { id: "home", name: "Home" },
    { id: "garage", name: "Garage", parentId: "home" },
    { id: "shelf", name: "Shelf", parentId: "garage" },
    { id: "office", name: "Office", parentId: "home" },
  ],
  tags: [
    tag("auto", "Automotive"),
    tag("cars", "Vehicles", "auto", true),
    tag("parts", "Spares", "cars"),
    tag("tools", "Tools"),
  ],
  items: [
    item("Truck", 100, {
      locationId: "home",
      tagIds: ["parts"],
      isVehicle: true,
      asOf: "2026-01-02",
    }),
    item("Drill", 10, {
      quantity: 3,
      locationId: "shelf",
      tagIds: ["tools", "auto"],
      asOf: "2026-03-01",
    }),
    item("Jack", 5, {
      locationId: "garage",
      tagIds: ["auto", "cars"],
      isVehicle: true,
      valueSource: "purchase_price",
    }),
    item("Gift", 0, { locationId: "office", valueSource: "purchase_price" }),
    item("Box", undefined),
  ],
};
const index = buildIndex(report);
const all: Filters = {
  q: "",
  scope: "all",
  locationId: "",
  tagId: "",
  sort: "desc",
};
const names = (f: Partial<Filters>) => filterItems(index, { ...all, ...f }).map(i => i.name);
const brief = (groups: ReturnType<typeof groupByTag>) =>
  groups.map(g => [g.id, g.value, g.count, g.direct, g.selectable] as const);
const subItems = (value: number | null, includesPurchasePrices = false) => ({ value, includesPurchasePrices });

describe("filterItems", () => {
  test("a location or tag filter includes descendants", () => {
    expect(names({ locationId: "garage" })).toEqual(["Drill", "Jack"]);
    expect(names({ tagId: "cars" })).toEqual(["Truck", "Jack"]);
  });

  test("scope splits vehicles from household", () => {
    expect(names({ scope: "vehicles" })).toEqual(["Truck", "Jack"]);
    expect(names({ scope: "household" })).toEqual(["Drill", "Gift", "Box"]);
  });

  test("search covers name, location path, tags and ancestor tags", () => {
    expect(names({ q: "drIll" })).toEqual(["Drill"]);
    expect(names({ q: "home / office" })).toEqual(["Gift"]);
    expect(names({ q: "home > office" })).toEqual(["Gift"]);
    expect(names({ q: "spares" })).toEqual(["Truck"]);
    expect(names({ q: "automotive" })).toEqual(["Truck", "Drill", "Jack"]);
  });

  test("sorts, with unvalued and undated items last", () => {
    expect(names({ sort: "desc" })).toEqual(["Truck", "Drill", "Jack", "Gift", "Box"]);
    expect(names({ sort: "asc" })).toEqual(["Gift", "Jack", "Drill", "Truck", "Box"]);
    expect(names({ sort: "name" })).toEqual(["Box", "Drill", "Gift", "Jack", "Truck"]);
    expect(names({ sort: "date" }).slice(0, 2)).toEqual(["Drill", "Truck"]);
  });
});

describe("inventoryRows", () => {
  test.each(["asc", "desc"] as const)("ranks both estimates independently in %s order", sort => {
    const items = [
      item("B", 50, { withSubItems: subItems(75) }),
      item("A", 100),
      item("Between", 60),
      item("C", 25),
      item("Unknown own", undefined, { withSubItems: subItems(10) }),
      item("Unknown both", undefined, { withSubItems: subItems(null) }),
      item("Zero", 0, { withSubItems: subItems(0) }),
    ];
    const ranked = ["A:own", "B:with-sub-items", "Between:own", "B:own", "C:own", "Unknown own:with-sub-items"];
    if (sort === "asc") ranked.reverse();
    const zero = "Zero:own";
    const unknown = ["Unknown own:own", "Unknown both:own"];
    expect(inventoryRows(items, sort).map(row => row.key)).toEqual(
      sort === "asc" ? [zero, ...ranked, ...unknown] : [...ranked, zero, ...unknown]
    );
    expect(items.map(i => i.id)).toEqual(["B", "A", "Between", "C", "Unknown own", "Unknown both", "Zero"]);
  });

  test.each([
    { own: 50, inclusive: 50, kinds: ["single"] },
    { own: 0, inclusive: -0, kinds: ["single"] },
    { own: undefined, inclusive: null, kinds: ["single"] },
    { own: undefined, inclusive: 0, kinds: ["item-only", "with-sub-items"] },
    { own: 50, inclusive: 40, kinds: ["item-only", "with-sub-items"] },
    { own: 50, inclusive: 75, kinds: ["item-only", "with-sub-items"] },
  ])("projects $own and $inclusive as $kinds", ({ own, inclusive, kinds }) => {
    const rows = inventoryRows([item("Kit", own, { asOf: "2026-01-01", withSubItems: subItems(inclusive) })], "date");
    expect(rows.map(row => row.kind)).toEqual(kinds);
    expect(rows[0]).toMatchObject({ key: "Kit:own", value: own, asOf: "2026-01-01" });
  });

  test("marks the rows that hold a purchase price", () => {
    const rows = inventoryRows(
      [
        item("Kit", 50, { withSubItems: subItems(75, true) }),
        item("Case", 20, { valueSource: "purchase_price", withSubItems: subItems(30, true) }),
        item("Plain", 10),
      ],
      "desc"
    );
    expect(rows.map(row => [row.key, row.fromPurchasePrice])).toEqual([
      ["Kit:with-sub-items", true],
      ["Kit:own", false],
      ["Case:with-sub-items", true],
      ["Case:own", true],
      ["Plain:own", false],
    ]);
  });

  test("keeps like-named pairs together and sorts inclusive rows as undated", () => {
    const items = [
      item("two", 2, { name: "Kit", asOf: "2026-02-01", withSubItems: subItems(4) }),
      item("one", 1, { name: "Kit", asOf: "2026-01-01", withSubItems: subItems(3) }),
      item("spare", 1, { name: "Anchor", asOf: "2026-03-01" }),
    ];
    expect(inventoryRows(items, "name").map(row => row.key)).toEqual([
      "spare:own",
      "two:own",
      "two:with-sub-items",
      "one:own",
      "one:with-sub-items",
    ]);
    expect(inventoryRows(items, "date").map(row => [row.key, row.asOf])).toEqual([
      ["spare:own", "2026-03-01"],
      ["two:own", "2026-02-01"],
      ["one:own", "2026-01-01"],
      ["two:with-sub-items", ""],
      ["one:with-sub-items", ""],
    ]);
  });
});

describe("summarize", () => {
  test("totals whole records and splits vehicles", () => {
    expect(summarize(report.items)).toEqual({
      total: 115,
      household: 10,
      vehicles: 105,
      count: 5,
      valued: 4,
      purchasePrices: 5,
      fromPurchasePrice: 2,
    });
  });

  // Adding the rounded household and vehicle totals gives 157.39499999999998.
  test("adds the items themselves, not subtotals", () => {
    const items = [item("a", 45.03), item("b", 12.345), item("c", 100.02, { isVehicle: true })];
    expect(summarize(items).total).toBe(157.395);
    expect(summarize([...items].reverse()).total).toBe(157.395);
  });

  // A Garage vehicle needs no tag, see the backend's ValueItem.IsVehicle.
  test("takes what is a vehicle from the server", () => {
    const camry = item("Camry", 18900, { isVehicle: true });
    expect(summarize([camry])).toMatchObject({ vehicles: 18900, household: 0 });
    expect(summarize([item("Model car", 20, { tagIds: ["cars"] })])).toMatchObject({ vehicles: 0, household: 20 });
  });
});

test("a total is unknown only when there are items and none has a value", () => {
  expect(summarize([])).toMatchObject({ total: 0, vehicles: 0 });
  expect(summarize([item("Lamp", undefined)])).toMatchObject({ total: null, household: null, vehicles: 0, valued: 0 });
  expect(summarize([item("Lamp", undefined), item("Gift", 0)])).toMatchObject({ total: 0, valued: 1 });
  expect(barWidth(null, 10)).toBe("0%");
});

describe("groupByLocation", () => {
  test("unfiltered groups are at depth two", () => {
    const groups = groupByLocation(index, report.items, "");
    expect(brief(groups)).toEqual([
      ["home", 100, 1, true, true],
      ["garage", 15, 2, false, true],
      ["office", 0, 1, false, true],
      // None of its items has a known value, which is not the same as being worth nothing.
      ["", null, 1, false, false],
    ]);
    expect(groups[1]!.label).toBe("Home > Garage");
  });

  test("a root without places in it is a whole location", () => {
    const shed = buildIndex({ ...report, locations: [{ id: "shed", name: "Shed" }] });
    expect(brief(groupByLocation(shed, [item("Rake", 7, { locationId: "shed" })], ""))).toEqual([
      ["shed", 7, 1, false, true],
    ]);
  });

  test("a selected location shows children and its own items", () => {
    const groups = groupByLocation(index, filterItems(index, { ...all, locationId: "garage" }), "garage");
    expect(brief(groups)).toEqual([
      ["shelf", 10, 1, false, true],
      ["garage", 5, 1, true, false],
    ]);
    expect(groups[0]!.label).toBe("Shelf");
  });
});

describe("groupByTag", () => {
  test("unfiltered groups are root tags, each item once per root", () => {
    expect(brief(groupByTag(index, report.items, ""))).toEqual([
      ["auto", 115, 3, false, true],
      ["tools", 10, 1, false, true],
      ["", 0, 2, false, false],
    ]);
  });

  test("a selected tag counts an item under its child, not also directly", () => {
    const items = filterItems(index, { ...all, tagId: "auto" });
    expect(brief(groupByTag(index, items, "auto"))).toEqual([
      ["cars", 105, 2, false, true],
      ["auto", 10, 1, true, false],
    ]);
  });
});

test("a missing parent is a root and a cycle terminates", () => {
  const broken = buildIndex({
    history: [],
    locations: [{ id: "a", name: "A", parentId: "gone" }],
    tags: [tag("x", "X", "y"), tag("y", "Y", "x")],
    items: [item("i", 1, { locationId: "a", tagIds: ["x"] })],
  });
  expect(groupByLocation(broken, [item("i", 1, { locationId: "a" })], "")[0]!.label).toBe("A");
  expect(filterItems(broken, { ...all, tagId: "y" })).toHaveLength(1);
});

test("toCsv quotes, neutralizes formulas in text and links under a sub-path", () => {
  const csv = toCsv(
    index,
    [
      item("id1", -2, {
        name: '=SUM("A1")',
        valueSource: "purchase_price",
        locationId: "shelf",
        tagIds: ["tools"],
        asOf: "2026-03-01",
        withSubItems: subItems(999),
      }),
      item("id2", undefined, { name: "@x" }),
    ],
    "https://host/homebox/"
  );
  expect(csv.split("\r\n")).toEqual([
    '"Name","Location","Tags","Quantity","Value","As of","HomeBox link","Value source"',
    `"'=SUM(""A1"")","Home / Garage / Shelf","Tools","1","-2","2026-03-01","https://host/homebox/item/id1","Purchase price"`,
    `"'@x","","","1","","","https://host/homebox/item/id2",""`,
  ]);
});

test("isCurrentReport rejects a report cached by a version that knew only estimates", () => {
  const point = { date: "2026-01-31", total: 1, itemCount: 1, basis: "value" as const };
  expect(isCurrentReport({ ...report, history: [point] })).toBe(true);
  const { valueSource: _source, ...oldItem } = item("old", 1);
  expect(isCurrentReport({ ...report, items: [oldItem as ValueItem] })).toBe(false);
  const { basis: _basis, ...oldPoint } = point;
  expect(isCurrentReport({ ...report, history: [oldPoint as typeof point] })).toBe(false);
});

test("treeOptions lists each node under its parent, by name", () => {
  expect(treeOptions(index.locations)).toEqual([
    { id: "home", name: "Home", depth: 0 },
    { id: "garage", name: "Garage", depth: 1 },
    { id: "shelf", name: "Shelf", depth: 2 },
    { id: "office", name: "Office", depth: 1 },
  ]);
  const cycle = new Map([
    ["x", { id: "x", name: "X", parentId: "y" }],
    ["y", { id: "y", name: "Y", parentId: "x" }],
  ]);
  expect(treeOptions(cycle)).toHaveLength(2);
});

test.each(["=", "+", "-", "@", " =", "\n+", "\t-", "\r\n@", "\t", "\r", "'=", "'' \t@"])(
  "toCsv neutralizes %j in item, location and tag names",
  start => {
    const name = `${start}1`;
    const nasty = buildIndex({
      history: [],
      locations: [{ id: "l", name }],
      tags: [tag("t", name)],
      items: [item("i", 1, { name, locationId: "l", tagIds: ["t"] })],
    });
    const csv = toCsv(nasty, nasty.items, "https://host");
    expect(csv.split(`"'${name}"`)).toHaveLength(4);
  }
);

test("barWidth is a share of the largest group, never negative", () => {
  expect(barWidth(5, 10)).toBe("50%");
  expect(barWidth(-5, 10)).toBe("0%");
  expect(barWidth(0, 0)).toBe("0%");
  expect(barWidth(0.25, 0.5)).toBe("50%");
});
