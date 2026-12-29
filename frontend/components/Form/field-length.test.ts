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

  it("counts only from 90% of the limit", () => {
    expect(fieldLengthIndicator("a".repeat(229), 255)).toBe("");
    expect(fieldLengthIndicator("a".repeat(230), 255)).toBe("230/255");
    expect(fieldLengthIndicator("é".repeat(130), 255)).toBe("260/255");
    expect(fieldLengthIndicator("é", -1)).toBe("");
  });
});
