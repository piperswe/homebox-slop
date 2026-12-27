import { expect, it } from "vitest";
import { formatCableAmount } from "./cable-money";

it("preserves configured minor units in batch and cut previews", () => {
  expect(formatCableAmount(51, 0)).toBe("51");
  expect(formatCableAmount(123, 2)).toBe("1.23");
  expect(formatCableAmount(-5, 3)).toBe("-0.005");
  expect(formatCableAmount(1, 18)).toBe("0.000000000000000001");
});
