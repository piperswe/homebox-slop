import { describe, expect, test } from "vitest";
import { sameNameIn } from "./same-name";

const shelves = [
  { id: "1", name: "Shelf 1" },
  { id: "2", name: "Étagère" },
];

describe("sameNameIn", () => {
  test("finds the name whatever its case and outer spaces", () => {
    expect(sameNameIn(shelves, " shelf 1 ")?.id).toBe("1");
    expect(sameNameIn(shelves, "ÉTAGÈRE")?.id).toBe("2");
  });

  test("leaves other names, nothing, and the record itself alone", () => {
    expect(sameNameIn(shelves, "Shelf 10")).toBeUndefined();
    expect(sameNameIn(shelves, "Etagere")).toBeUndefined();
    expect(sameNameIn(shelves, "  ")).toBeUndefined();
    expect(sameNameIn(shelves, null)).toBeUndefined();
    expect(sameNameIn(shelves, "Shelf 1", "1")).toBeUndefined();
  });
});
