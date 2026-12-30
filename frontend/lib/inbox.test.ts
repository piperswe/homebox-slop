import { effectScope, nextTick, ref } from "vue";
import { afterEach, expect, it, vi } from "vitest";
import { useInboxCount, useRefreshInboxCount } from "../composables/use-inbox-count";
import { useInbox } from "../composables/use-inbox";
import type { InboxEntry } from "./api/types/data-contracts";
import en from "../locales/en.json";

const keep = {
  id: "keep",
  kind: "answer",
  label: "inbox.actions.keep",
  href: "",
};
const entry: InboxEntry = {
  id: "enrichment:question",
  source: "enrichment",
  itemName: "Drill",
  itemId: "item",
  statement: "Rename?",
  detail: "Drill → Power drill",
  actions: [keep],
  evidence: [],
  at: "",
  requiresNote: false,
};

function setup(rows = [entry]) {
  const revision = ref(0);
  const tenant = ref("group");
  const scope = effectScope();
  const list = vi.fn().mockResolvedValue({ data: rows });
  const answer = vi.fn().mockResolvedValue({});
  const count = vi.fn().mockResolvedValue({ data: { count: rows.length } });
  const act = vi.fn().mockResolvedValue({}),
    snooze = vi.fn().mockResolvedValue({});
  const dismiss = vi.fn().mockResolvedValue({});
  const navigate = vi.fn();
  vi.stubGlobal("useState", () => revision);
  vi.stubGlobal("useGarageContext", () => ({
    tenant,
    session: ref("user"),
    readOnly: ref(false),
  }));
  vi.stubGlobal("useAuthContext", () => ({ sessionVersion: 1 }));
  vi.stubGlobal("useNuxtApp", () => ({
    runWithContext: (fn: () => unknown) => fn(),
  }));
  vi.stubGlobal("useUserApi", () => ({
    inbox: { list, count, act, snooze, dismiss },
    enrich: { answer },
  }));
  vi.stubGlobal("navigateTo", navigate);
  vi.stubGlobal("useRefreshInboxCount", useRefreshInboxCount);
  return { scope, tenant, list, answer, count, act, snooze, dismiss, navigate, revision };
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

it("polls every minute, refreshes on actions and stops on disposal", async () => {
  vi.useFakeTimers();
  const { scope, count, tenant } = setup();
  const badge = scope.run(useInboxCount)!;
  await nextTick();
  expect(badge.value).toBe(1);
  await vi.advanceTimersByTimeAsync(59999);
  expect(count).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(1);
  expect(count).toHaveBeenCalledTimes(2);
  count.mockResolvedValue({ data: { count: 0 } });
  useRefreshInboxCount()();
  await nextTick();
  await nextTick();
  expect(badge.value).toBe(0);
  tenant.value = "another";
  await nextTick();
  expect(count).toHaveBeenLastCalledWith("another", expect.any(AbortSignal));
  scope.stop();
  await vi.advanceTimersByTimeAsync(60000);
  expect(count).toHaveBeenCalledTimes(4);
});

it("answers by question ID, removes the row and refreshes the count", async () => {
  const { scope, answer, revision } = setup();
  const page = scope.run(useInbox)!;
  await nextTick();
  expect(page.entries.value).toEqual([entry]);
  await page.act(entry, keep);
  expect(answer).toHaveBeenCalledWith("group", "question", { choice: "keep", note: "" }, {}, expect.any(AbortSignal));
  expect(page.entries.value).toEqual([]);
  expect(revision.value).toBe(1);
  scope.stop();
});

it.each(["action", "entry"])("asks for a required note on the %s before sending", async where => {
  const row = { ...entry, requiresNote: where === "entry" };
  const action = where === "action" ? { ...keep, requiresNote: true } : keep;
  const { scope, answer } = setup([row]);
  const page = scope.run(useInbox)!;
  await page.act(row, action);
  for (const invalid of [" ", "a".repeat(501)]) {
    page.draft.value!.note = invalid;
    await page.act(row, action);
  }
  expect(answer).not.toHaveBeenCalled();
  page.draft.value!.note = " Confirmed on the receipt ";
  await page.act(row, action);
  expect(answer.mock.calls[0]![2]).toEqual({
    choice: "keep",
    note: "Confirmed on the receipt",
  });
  expect(page.draft.value).toBeUndefined();
  scope.stop();
});

it("reloads the latest projection after a proposal_changed conflict", async () => {
  const { scope, answer, list } = setup();
  const page = scope.run(useInbox)!;
  answer.mockResolvedValue({
    error: true,
    status: 409,
    data: { code: "proposal_changed" },
  });
  list.mockResolvedValue({ data: [{ ...entry, detail: "" }] });
  await page.act(entry, keep);
  expect(list).toHaveBeenCalledTimes(2);
  expect(page.entries.value?.[0]?.detail).toBe("");
  expect(page.notice.value).toBe("inbox.changed");
  scope.stop();
});

it("dismisses by full entry ID and removes the failure", async () => {
  const row = {
    ...entry,
    id: "enrichment_failed:run",
    source: "enrichment_failed",
  };
  const { scope, dismiss } = setup([row]);
  const page = scope.run(useInbox)!;
  await page.act(row, { ...keep, kind: "dismiss", id: "dismiss" });
  expect(dismiss).toHaveBeenCalledWith("group", row.id, expect.any(AbortSignal));
  expect(page.entries.value).toEqual([]);
  scope.stop();
});

it("distinguishes a loaded empty inbox from an unavailable list", async () => {
  const { scope, list } = setup([]);
  const page = scope.run(useInbox)!;
  await nextTick();
  expect(page.entries.value).toEqual([]);
  expect(en.inbox.empty).toBe("Nothing is waiting on you.");
  list.mockResolvedValue({ error: true });
  await page.load();
  expect(page.failed.value).toBe(true);
  expect(page.entries.value).toBeUndefined();
  scope.stop();
});

it("opens the item with the enrichment dialog requested", async () => {
  const { scope, navigate } = setup();
  const page = scope.run(useInbox)!;
  await page.act(entry, { ...keep, kind: "rerun" });
  expect(navigate).toHaveBeenCalledWith("/item/item?enrich=1");
  scope.stop();
});

it("counts before filtering, reloads stale actions and resets on tenant change", async () => {
  const row = { ...entry, id: "maintenance:abc", source: "maintenance" };
  const { scope, list, tenant, act, snooze } = setup([
    row,
    entry,
    { ...entry, source: "enrichment_failed", id: "enrichment_failed:abc" },
  ]);
  const page = scope.run(useInbox)!;
  await nextTick();
  page.filter.value = "maintenance";
  expect(page.filtered.value).toEqual([row]);
  expect(page.counts.value.enrichment).toBe(2);
  act.mockResolvedValueOnce({ error: true, status: 409 });
  await page.act(row, { ...keep, kind: "complete", id: "complete" });
  expect(act).toHaveBeenCalledWith("group", row.id, "complete", expect.any(AbortSignal));
  expect(list).toHaveBeenCalledTimes(2);
  expect(page.notice.value).toBe("inbox.stale");
  await page.act(row, { ...keep, kind: "snooze", id: "snooze" });
  expect(snooze).toHaveBeenCalledWith("group", row.id, 7, expect.any(AbortSignal));
  expect(page.filtered.value).toEqual([]);
  tenant.value = "other";
  await nextTick();
  expect(page.filter.value).toBe("all");
  scope.stop();
});
