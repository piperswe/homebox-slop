import { describe, expect, test } from "vitest";
import { addUnsynced, clearUnsynced, loadUnsynced } from "./preference-sync";

function storage() {
  const items = new Map<string, string>();
  return {
    getItem: (key: string) => items.get(key) ?? null,
    setItem: (key: string, value: string) => void items.set(key, value),
    removeItem: (key: string) => void items.delete(key),
  };
}

describe("unsynced preference changes", () => {
  test("accumulate until saved", () => {
    const store = storage();
    addUnsynced(["theme"], store);
    addUnsynced(["language", "theme"], store);
    expect(loadUnsynced(store)).toEqual(["theme", "language"]);
    clearUnsynced(store);
    expect(loadUnsynced(store)).toEqual([]);
  });

  test("tolerate broken or missing storage", () => {
    const store = storage();
    store.setItem("homebox/preferences/unsynced", "{not json");
    expect(loadUnsynced(store)).toEqual([]);
    expect(() => addUnsynced(["theme"], undefined)).not.toThrow();
  });
});
