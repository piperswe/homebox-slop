import assert from "node:assert/strict";
import test from "node:test";
import { formatMoney, knownPrice, knownTotal } from "../src/shared/cn.ts";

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
  // A month without purchases, and a server that does not count yet.
  assert.equal(knownTotal({ total: 0, count: 0, pricedCount: 0 }), 0);
  assert.equal(knownTotal({ total: 0, count: 2 }), 0);
  assert.equal(knownTotal({ totalSpend: 0, matched: 1, priced: 0 }), null);
  assert.equal(knownTotal({ totalSpend: 0, matched: 0, priced: 0 }), 0);
});
