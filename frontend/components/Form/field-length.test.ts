import { describe, expect, it } from "vitest";
import { fieldLengthIndicator, fieldLengthIssue } from "./field-length";

describe("form field length", () => {
  it("keeps optional fields empty and checks configured UTF-8 limits", () => {
    expect(fieldLengthIssue("", 5, 7)).toBeUndefined();
    expect(fieldLengthIssue("éé", 5, -1)).toBe("min");
    expect(fieldLengthIssue("ééé", -1, 5)).toBe("max");
    expect(fieldLengthIssue("😀😀😀", 8, 12)).toBeUndefined();
    expect(fieldLengthIssue("plain", 5, 5)).toBeUndefined();
  });

  it("shows a minimum on its own and alongside a maximum", () => {
    expect(fieldLengthIndicator("é", -1, "min 3")).toBe("2 (min 3)");
    expect(fieldLengthIndicator("é", 7, "min 3")).toBe("2/7 (min 3)");
    expect(fieldLengthIndicator("é", 7, "")).toBe("2/7");
    expect(fieldLengthIndicator("é", -1, "")).toBe("");
  });
});
