import { expect, it } from "vitest";
import { joinPath } from "./path";

it("writes a path, outermost first", () => {
  expect(joinPath(["House", "Garage", "Shelf"])).toBe("House > Garage > Shelf");
  expect(joinPath(["House"])).toBe("House");
  expect(joinPath([])).toBe("");
});
