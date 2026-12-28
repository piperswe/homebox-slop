import assert from "node:assert/strict";
import test from "node:test";
import {
  createRequestTracker,
  inventoryInputDefaults,
  spendInputDefaults,
  withPendingItem,
} from "../src/shared/requestState.ts";
import { requireResultData } from "../src/shared/result.ts";
import { formatMoney } from "../src/shared/cn.ts";

test("new host tool input resets previously set filters to defaults", () => {
  assert.deepEqual(inventoryInputDefaults({q: "cables", page: 5, pageSize: 100, includeArchived: true}), {
    query: "cables", page: 5, pageSize: 100, includeArchived: true,
  });
  assert.deepEqual(inventoryInputDefaults({}), {query: "", page: 1, pageSize: 50, includeArchived: false});
  assert.deepEqual(spendInputDefaults({startDate: "2026-01-01", endDate: "2026-02-01"}), {
    startDate: "2026-01-01", endDate: "2026-02-01",
  });
  assert.deepEqual(spendInputDefaults({}), {startDate: "", endDate: ""});
});

test("new requests and closing a drill invalidate delayed results", () => {
  const tracker = createRequestTracker();
  const first = tracker.start();
  const second = tracker.start();
  assert.equal(tracker.isCurrent(first), false);
  assert.equal(tracker.isCurrent(second), true);
  tracker.invalidate();
  assert.equal(tracker.isCurrent(second), false);
});

test("quantity writes on distinct items can overlap but a duplicate cannot", async () => {
  const pending = new Set<string>();
  let finishA!: () => void;
  let finishB!: () => void;
  const a = withPendingItem(pending, "A", () => new Promise<void>(resolve => { finishA = resolve; }));
  const b = withPendingItem(pending, "B", () => new Promise<void>(resolve => { finishB = resolve; }));
  assert.deepEqual(pending, new Set(["A", "B"]));
  await withPendingItem(pending, "A", async () => assert.fail("second A write started"));
  finishB();
  await b;
  assert.deepEqual(pending, new Set(["A"]));
  finishA();
  await a;
  assert.equal(pending.size, 0);
  await assert.rejects(withPendingItem(pending, "A", async () => { throw new Error("write failed"); }), /write failed/);
  assert.equal(pending.size, 0);
});

test("host result parsing propagates remote errors and rejects missing data", () => {
  assert.deepEqual(requireResultData({structuredContent: {items: []}}), {items: []});
  assert.deepEqual(requireResultData({content: [{type: "text", text: '{"items":[]}'}]}), {items: []});
  assert.throws(() => requireResultData({isError: true, structuredContent: {items: []}, content: [{type: "text", text: "Denied"}]}), /Denied/);
  assert.throws(() => requireResultData({content: [{type: "text", text: "Not JSON"}]}), /no structured data/);
});

test("currency formatting retains native precision and custom currency labels", () => {
  for (const code of ["USD", "JPY", "KWD"]) {
    assert.equal(formatMoney(123.456, code), new Intl.NumberFormat(undefined, {style: "currency", currency: code}).format(123.456));
  }
  assert.equal(formatMoney(1.234567, "credits"), `CREDITS ${new Intl.NumberFormat(undefined, {maximumFractionDigits: 20}).format(1.234567)}`);
});

test("tool result parsing skips non-JSON and null text blocks", () => {
  const content = [
    { type: "text", text: "Processed inventory" },
    { type: "text", text: "null" },
    { type: "text", text: "{\"items\":[]}" },
  ];
  assert.deepEqual(requireResultData({ content }), { items: [] });
  assert.deepEqual(requireResultData({ content, structuredContent: { count: 3 } }), { count: 3 });
});
