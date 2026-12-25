/**
 * Preference changes the server has not taken yet. Kept across reloads, so that
 * something changed offline is not undone by the server's older copy.
 */
const KEY = "homebox/preferences/unsynced";

type Store = Pick<Storage, "getItem" | "setItem" | "removeItem">;

function store(): Store | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

export function loadUnsynced(storage = store()): string[] {
  try {
    const parsed: unknown = JSON.parse(storage?.getItem(KEY) ?? "[]");
    return Array.isArray(parsed) ? parsed.filter(k => typeof k === "string") : [];
  } catch {
    return [];
  }
}

export function addUnsynced(keys: string[], storage = store()) {
  if (keys.length === 0) return;
  try {
    storage?.setItem(KEY, JSON.stringify([...new Set([...loadUnsynced(storage), ...keys])]));
  } catch {
    // Without storage the change simply is not remembered across reloads.
  }
}

export function clearUnsynced(storage = store()) {
  try {
    storage?.removeItem(KEY);
  } catch {
    // Nothing to do.
  }
}
