import assert from "node:assert/strict";
import test from "node:test";
import { formatMoney, knownPrice } from "../src/shared/cn.ts";

test("tells an unknown price from a price of 0", () => {
  assert.equal(formatMoney(knownPrice({}), "USD"), "—");
  assert.equal(formatMoney(knownPrice({ purchasePrice: 0, purchasePriceKnown: false }), "USD"), "—");
  assert.match(formatMoney(knownPrice({ purchasePrice: 0, purchasePriceKnown: true }), "USD"), /0[.,]00/);
  assert.match(formatMoney(knownPrice({ purchasePrice: 5 }), "USD"), /5[.,]00/);
});
