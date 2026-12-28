import { ref, type Ref } from "vue";

type TreeState = Record<string, boolean>;

const store = new Map<string, Ref<TreeState>>();

let nextTreeKey = 0;

export function newTreeKey(): string {
  let key: string = globalThis.crypto?.randomUUID?.() ?? "";
  while (!key || store.has(key) || showItemsStore.has(key)) key = `location-tree-${++nextTreeKey}`;
  return key;
}

export function useTreeState(key: string): Ref<TreeState> {
  let state = store.get(key);
  if (!state) {
    state = ref({});
    store.set(key, state);
  }
  return state;
}

const showItemsStore = new Map<string, Ref<boolean>>();

/**
 * Whether a location tree lists items as well as locations.
 *
 * Kept in the same module-level store as the tree's expanded state, so it
 * lasts exactly as long: leaving the Locations page and coming back keeps
 * both. It used to be a ref local to the page, so Expand/Collapse survived a
 * visit to another page while Show/Hide Items reset to "show" every time
 * (#1577).
 */
export function useShowItems(key: string): Ref<boolean> {
  let state = showItemsStore.get(key);
  if (!state) {
    state = ref(true);
    showItemsStore.set(key, state);
  }
  return state;
}
