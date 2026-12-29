import assert from "node:assert/strict";
import test from "node:test";
import { formatMoney, knownPrice, knownTotal, linePaths } from "../src/shared/cn.ts";

test("tells an unknown price from a price of 0", () => {
  assert.equal(formatMoney(knownPrice({}), "USD"), "—");
  assert.equal(formatMoney(knownPrice({ purchasePrice: 0, purchasePriceKnown: false }), "USD"), "—");
  assert.match(formatMoney(knownPrice({ purchasePrice: 0, purchasePriceKnown: true }), "USD"), /0[.,]00/);
  assert.match(formatMoney(knownPrice({ purchasePrice: 5 }), "USD"), /5[.,]00/);
});

test("tells a total that nobody recorded from a total of 0", () => {
  assert.equal(knownTotal({ total: 0, count: 2, pricedCount: 0 }), null);
  assert.equal(knownTotal({ total: 0, count: 2, pricedCount: 1 }), 0);
  assert.equal(knownTotal({ total: 5, count: 2, pricedCount: 1 }), 5);
  // A month without purchases.
  assert.equal(knownTotal({ total: 0, count: 0, pricedCount: 0 }), 0);
  // An answer from before the prices were counted.
  assert.equal(knownTotal({ total: 0, count: 2 }), null);
  assert.equal(knownTotal({ total: 5, count: 2 }), 5);
  assert.equal(knownTotal({ totalSpend: 0, matched: 1, priced: 0 }), null);
  assert.equal(knownTotal({ totalSpend: 0, matched: 0, priced: 0 }), 0);
});

test("draws no line through a month without a known price", () => {
  const at = (x: number, y: number, known = true) => ({ x, y, known });
  assert.deepEqual(linePaths([at(0, 5), at(1, 9, false), at(2, 3), at(3, 4)], 10), {
    line: "M 0.0 5.0 M 2.0 3.0 L 3.0 4.0",
    area: "M 0.0 5.0 L 0.0 10.0 L 0.0 10.0 Z M 2.0 3.0 L 3.0 4.0 L 3.0 10.0 L 2.0 10.0 Z",
  });
  assert.deepEqual(linePaths([at(0, 5, false)], 10), { line: "", area: "" });
});
