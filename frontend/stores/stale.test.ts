import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { useEntityTypeStore } from "./entityTypes";
import { useLocationStore } from "./locations";
import { useTagStore } from "./tags";

type Result = { data: unknown; error: boolean; fromCache?: boolean };

const pending: ((result: Result) => void)[] = [];
const request = () => new Promise<Result>(resolve => pending.push(resolve));

const collection = vi.hoisted(() => ({ pending: null as Promise<boolean> | null }));
vi.mock("~/composables/use-collections", () => ({ collectionPending: () => collection.pending }));

vi.stubGlobal("useUserApi", () => ({
  tags: { getAll: request },
  items: { getLocations: request, getTree: request },
  entityTypes: { getAll: request },
}));

const resources = [
  ["tags", () => useTagStore(), "refresh", "allTags"],
  ["parent locations", () => useLocationStore(), "refreshParents", "parents"],
  ["all locations", () => useLocationStore(), "refreshChildren", "Locations"],
  ["location tree", () => useLocationStore(), "refreshTree", "tree"],
  ["entity types", () => useEntityTypeStore(), "refresh", "types"],
] as const;

describe.each(resources)("reloading %s", (_, useStore, action, field) => {
  beforeEach(() => {
    setActivePinia(createPinia());
    pending.length = 0;
  });

  function start() {
    const store = useStore() as unknown as Record<string, unknown> & Record<typeof action, () => Promise<Result>>;
    const older = store[action]();
    const newer = store[action]();
    return { store, older, newer };
  }

  test("a slow older response does not undo a newer one", async () => {
    const { store, older, newer } = start();

    pending[1]!({ data: ["new"], error: false });
    await newer;
    pending[0]!({ data: ["old"], error: false });
    await older;

    expect(store[field]).toEqual(["new"]);
  });

  test("responses in order are both applied", async () => {
    const { store, older, newer } = start();

    pending[0]!({ data: ["old"], error: false });
    await older;
    expect(store[field]).toEqual(["old"]);

    pending[1]!({ data: ["new"], error: false });
    await newer;
    expect(store[field]).toEqual(["new"]);
  });

  test("an older response still lands if the newer request failed", async () => {
    const { store, older, newer } = start();

    pending[1]!({ data: null, error: true });
    await newer.catch(() => {});
    pending[0]!({ data: ["old"], error: false });
    await older;

    expect(store[field]).toEqual(["old"]);
  });
});

describe("the first load of entity types", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    pending.length = 0;
  });

  test("is shared by callers that only need the types to be there", async () => {
    const store = useEntityTypeStore();
    const both = [store.ensureFetched(), store.ensureFetched()];
    expect(pending).toHaveLength(1);

    pending[0]!({ data: ["type"], error: false });
    await Promise.all(both);
  });

  test("can be retried after it fails", async () => {
    const store = useEntityTypeStore();
    const first = store.ensureFetched();
    pending[0]!({ data: null, error: true });
    await expect(first).rejects.toBeTruthy();

    const second = store.ensureFetched();
    expect(pending).toHaveLength(2);
    pending[1]!({ data: ["type"], error: false });
    await second;
    expect(store.types).toEqual(["type"]);
  });
});

describe.each([
  ["tags", () => useTagStore(), "ensureAllTagsFetched", "allTags"],
  ["locations", () => useLocationStore(), "ensureLocationsFetched", "Locations"],
] as const)("first load of %s", (_, useStore, action, field) => {
  test("retries a failed fetch while still sharing concurrent calls", async () => {
    setActivePinia(createPinia());
    pending.length = 0;
    const store = useStore() as unknown as Record<string, unknown> & Record<typeof action, () => Promise<void>>;
    const first = store[action]();
    const joined = store[action]();
    expect(pending).toHaveLength(1);
    pending[0]!({ data: null, error: true });
    await Promise.all([first, joined]);
    expect(store[field]).toBeNull();
    const retry = store[action]();
    expect(pending).toHaveLength(2);
    pending[1]!({ data: ["recovered"], error: false });
    await retry;
    expect(store[field]).toEqual(["recovered"]);
  });
});

test("restore invalidation cannot resurrect stale entity type IDs", async () => {
  setActivePinia(createPinia());
  pending.length = 0;
  const store = useEntityTypeStore();
  const before = store.refresh();
  const restore = store.reloadAfterImport();
  const createDialog = store.ensureFetched();
  expect(pending).toHaveLength(2);
  pending[0]!({ data: [{ id: "old" }], error: false });
  await before;
  expect(store.types).toBeNull();
  pending[1]!({ data: [{ id: "new" }], error: false });
  await Promise.all([restore, createDialog]);
  expect(store.types).toEqual([{ id: "new" }]);
});

describe.each(resources)("account changes clear %s", (_, useStore, action, field) => {
  test("an old response cannot restore the former account's cache", async () => {
    setActivePinia(createPinia());
    pending.length = 0;
    const store = useStore() as unknown as Record<string, unknown> &
      Record<typeof action, () => Promise<unknown>> & { resetForSession(): void };
    const old = store[action]();
    pending[0]!({ data: ["first account"], error: false });
    await old;
    expect(store[field]).toEqual(["first account"]);
    const late = store[action]();
    store.resetForSession();
    expect(store[field]).toBeNull();
    pending[1]!({ data: ["late first account"], error: false });
    await late;
    expect(store[field]).toBeNull();
    const newRead = store[action]();
    pending[2]!({ data: ["second account"], error: false });
    await newRead;
    expect(store[field]).toEqual(["second account"]);
  });
});

test("a live tag catalog request cannot install cached, malformed, or cancelled responses", async () => {
  setActivePinia(createPinia());
  pending.length = 0;
  const store = useTagStore();
  const first = store.refresh(true);
  pending[0]!({ data: [{ id: "known" }], error: false });
  await first;
  expect(store.tags).toEqual([{ id: "known" }]);
  const cached = store.refresh(true);
  pending[1]!({ data: [{ id: "stale" }], error: false, fromCache: true });
  await cached;
  expect(store.tags).toEqual([{ id: "known" }]);
  const malformed = store.refresh(true);
  pending[2]!({ data: { html: "Gateway" }, error: false });
  await malformed;
  expect(store.tags).toEqual([{ id: "known" }]);
  const controller = new AbortController();
  const cancelled = store.refresh(true, controller.signal);
  controller.abort();
  pending[3]!({ data: [{ id: "departed" }], error: false });
  await cancelled;
  expect(store.tags).toEqual([{ id: "known" }]);
});

test("location summary shares navigation reads but separates edits and collection changes", async () => {
  setActivePinia(createPinia());
  pending.length = 0;
  const store = useLocationStore();
  const initial = [store.loadTree(), store.loadTree()];
  expect(pending).toHaveLength(1);
  const edited = store.refreshTree();
  expect(pending).toHaveLength(2);
  store.resetForSession();
  const current = store.loadTree();
  expect(pending).toHaveLength(3);
  pending[2]!({ data: ["current"], error: false });
  await current;
  pending[1]!({ data: ["prior"], error: false });
  pending[0]!({ data: null, error: true });
  await Promise.all([...initial, edited]);
  expect(store.tree).toEqual(["current"]);
  expect(store.treeFailed).toBe(false);
});

test("location demand survives a failure and is dropped on reset", async () => {
  setActivePinia(createPinia());
  pending.length = 0;
  const store = useLocationStore();
  await store.refreshRequested();
  expect(pending).toHaveLength(0);
  const initial = [store.loadParents(), store.loadParents()];
  expect(pending).toHaveLength(1);
  pending[0]!({ error: true, data: null });
  await Promise.all(initial);
  const refresh = store.refreshRequested();
  expect(pending).toHaveLength(2);
  pending[1]!({ error: false, data: ["updated"] });
  await refresh;
  expect(store.parentLocations).toEqual(["updated"]);
  store.resetForSession();
  await store.refreshRequested();
  expect(pending).toHaveLength(2);
});

describe.each([
  ["tags", () => useTagStore(), "ensureAllTagsFetched", "allTags"],
  ["entity types", () => useEntityTypeStore(), "ensureFetched", "types"],
  ["locations", () => useLocationStore(), "ensureLocationsFetched", "Locations"],
  ["parent locations", () => useLocationStore(), "loadParents", "parents"],
  ["the location tree", () => useLocationStore(), "loadTree", "tree"],
] as const)("before the collection is known, %s", (_, useStore, action, field) => {
  function start() {
    setActivePinia(createPinia());
    pending.length = 0;
    const known = Promise.withResolvers<boolean>();
    collection.pending = known.promise;
    const store = useStore() as unknown as Record<string, unknown> &
      Record<typeof action, () => Promise<unknown>> & { resetForSession(): void };
    return { store, known };
  }

  test("are not asked for, and then once", async () => {
    const { store, known } = start();
    const early = [store[action](), store[action]()];
    await Promise.resolve();
    expect(pending).toHaveLength(0);
    // Selecting the collection empties the stores and asks again.
    collection.pending = null;
    store.resetForSession();
    const reload = store[action]();
    known.resolve(true);
    await vi.waitFor(() => expect(pending).toHaveLength(1));
    pending[0]!({ data: ["listed"], error: false });
    await Promise.all([...early, reload]);
    expect(store[field]).toEqual(["listed"]);
    expect(pending).toHaveLength(1);
  });

  test("are never asked for by a session that ended", async () => {
    const { store, known } = start();
    const early = store[action]();
    collection.pending = null;
    known.resolve(false);
    await early;
    expect(pending).toHaveLength(0);
    expect(store[field]).toBeNull();
  });
});

describe.each([
  ["tags", () => useTagStore()],
  ["entity types", () => useEntityTypeStore()],
  ["parent locations", () => useLocationStore(), "refreshParents"],
  ["all locations", () => useLocationStore(), "refreshChildren"],
  ["the location tree", () => useLocationStore(), "refreshTree"],
] as const)("refreshing %s", (_, useStore, action: string = "refresh") => {
  test.each([true, false])("waits until the collection is known (%s)", async known => {
    setActivePinia(createPinia());
    pending.length = 0;
    const wait = Promise.withResolvers<boolean>();
    collection.pending = wait.promise;
    const refresh = (useStore() as unknown as Record<string, () => Promise<unknown>>)[action]!();
    await Promise.resolve();
    expect(pending).toHaveLength(0);
    collection.pending = null;
    wait.resolve(known);
    await wait.promise;
    await Promise.resolve();
    expect(pending).toHaveLength(known ? 1 : 0);
    pending[0]?.({ data: ["listed"], error: false });
    await refresh;
  });
});

test("tags say that they could not be loaded until they are", async () => {
  setActivePinia(createPinia());
  pending.length = 0;
  collection.pending = null;
  const store = useTagStore();
  const failing = store.ensureAllTagsFetched();
  pending[0]!({ data: null, error: true });
  await failing;
  expect(store.failed).toBe(true);
  const again = store.ensureAllTagsFetched();
  pending[1]!({ data: [], error: false });
  await again;
  expect(store.failed).toBe(false);
  // A list that is there stays, whatever happens to a later request.
  const refresh = store.refresh();
  pending[2]!({ data: null, error: true });
  await refresh;
  expect(store.failed).toBe(false);
});
