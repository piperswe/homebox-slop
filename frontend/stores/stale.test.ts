import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { useLocationStore } from "./locations";
import { useTagStore } from "./tags";

type Result = { data: unknown; error: boolean };

const pending: ((result: Result) => void)[] = [];
const request = () => new Promise<Result>(resolve => pending.push(resolve));

vi.stubGlobal("useUserApi", () => ({
  tags: { getAll: request },
  items: { getLocations: request, getTree: request },
}));

const resources = [
  ["tags", () => useTagStore(), "refresh", "allTags"],
  ["parent locations", () => useLocationStore(), "refreshParents", "parents"],
  ["all locations", () => useLocationStore(), "refreshChildren", "Locations"],
  ["location tree", () => useLocationStore(), "refreshTree", "tree"],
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
    await newer;
    pending[0]!({ data: ["old"], error: false });
    await older;

    expect(store[field]).toEqual(["old"]);
  });
});
