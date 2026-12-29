import { describe, expect, it } from "vitest";
import en from "~/locales/en.json";
import { cableHistoryMessage, withReason } from "./request-error";

describe("withReason", () => {
  it.each([
    [
      "Could not save",
      "invalid service record: select an operation",
      "Could not save. Invalid service record: select an operation.",
    ],
    ["Could not save.", "Reload it first.", "Could not save. Reload it first."],
    ["Could not save.", "Unknown Error", "Could not save."],
    ["Could not save", undefined, "Could not save"],
    ["Could not save", { nested: true }, "Could not save"],
  ])("%s and %j", (message, error, shown) => {
    expect(withReason(message, { error })).toBe(shown);
  });
  it("copes with a response without a body", () => {
    expect(withReason("Could not save", null)).toBe("Could not save");
  });
});

it("has a message for each reason that keeps a cable as it is", () => {
  for (const code of ["cable_has_stock", "cable_has_tests", "cable_has_connections"] as const) {
    expect(cableHistoryMessage({ error: "x", code })).toBe("cables.history." + code);
    expect(en.cables.history[code]).toBeTruthy();
  }
  expect(cableHistoryMessage({ error: "x", code: "other" })).toBeUndefined();
  expect(cableHistoryMessage(undefined)).toBeUndefined();
});
