import { useConfirmDialog } from "@vueuse/core";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { nextTick, readonly, shallowRef } from "vue";

vi.stubGlobal("shallowRef", shallowRef);
vi.stubGlobal("readonly", readonly);
vi.stubGlobal("useConfirmDialog", useConfirmDialog);

type UseConfirm = (typeof import("./use-confirm"))["useConfirm"];
let useConfirm: UseConfirm;

beforeEach(async () => {
  vi.resetModules();
  ({ useConfirm } = await import("./use-confirm"));
});
afterEach(() => vi.clearAllMocks());

const remove = { title: "Delete tag", message: "Delete it?", tone: "destructive" } as const;

test("shows the request in the one shared dialog and reports the answer", async () => {
  const asked = useConfirm().open(remove);
  await nextTick();
  const modal = useConfirm();
  expect(modal.isRevealed.value).toBe(true);
  expect(modal.options.value).toEqual(remove);
  modal.confirm(true);
  await expect(asked).resolves.toEqual({ data: true, isCanceled: false });
});

test("does not carry labels, links or tone over to the next dialog", async () => {
  const modal = useConfirm();
  const first = modal.open({ ...remove, confirmLabel: "Delete", cancelLabel: "Keep", href: "/x", linkLabel: "Open" });
  await nextTick();
  modal.cancel(false);
  await expect(first).resolves.toMatchObject({ isCanceled: true });

  void modal.open({ title: "Archive entries", message: "Archive?", tone: "default" });
  await nextTick();
  await nextTick();
  expect(modal.options.value).toEqual({ title: "Archive entries", message: "Archive?", tone: "default" });
});

test("an alert has no decision and holds back the next request until it is closed", async () => {
  const modal = useConfirm();
  const alerted = modal.alert({ title: "Cannot wipe", message: "Demo mode" });
  const asked = modal.open(remove);
  await nextTick();
  expect(modal.options.value).toEqual({
    title: "Cannot wipe",
    message: "Demo mode",
    tone: "default",
    alert: true,
  });

  modal.cancel(false);
  await expect(alerted).resolves.toBeUndefined();
  await nextTick();
  expect(modal.options.value).toEqual(remove);
  modal.confirm(true);
  await expect(asked).resolves.toMatchObject({ isCanceled: false });
});
