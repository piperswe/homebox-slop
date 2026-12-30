import { ref, shallowRef } from "vue";
import type { TreeItem } from "~~/lib/api/types/data-contracts";

/**
 * Holds the location tree and reloads it whenever `subscribe` reports a change,
 * so entities created or moved elsewhere (another tab, the create dialog's
 * "create and add another", API clients) show up without a page reload.
 *
 * `load` returns null on failure, which keeps the last good tree; a thrown
 * error (e.g. the network is down) is treated the same way. Overlapping
 * refreshes are coalesced: a change that arrives mid-load triggers exactly one
 * more load afterwards, and a slow, older response can never overwrite a newer one.
 */
export function createLiveTree(
  load: (signal: AbortSignal) => Promise<TreeItem[] | null>,
  subscribe: (onChange: () => void) => void
) {
  const tree = shallowRef<TreeItem[] | null>(null);

  // whether the latest load failed (the last good tree stays on screen)
  const failed = ref(false);

  let pending: Promise<void> | null = null;
  let again = false;
  let controller: AbortController | null = null;

  function reset() {
    controller?.abort();
    controller = null;
    pending = null;
    again = false;
    tree.value = null;
    failed.value = false;
  }

  async function readTree(signal: AbortSignal) {
    try {
      return await load(signal);
    } catch {
      return null;
    }
  }

  function refresh(): Promise<void> {
    if (pending) {
      again = true;
      return pending;
    }

    controller = new AbortController();
    const { signal } = controller;
    pending = (async () => {
      try {
        do {
          again = false;
          const data = await readTree(signal);
          if (signal.aborted) return;
          failed.value = data === null;
          if (data) {
            tree.value = data;
          }
        } while (again);
      } finally {
        if (!signal.aborted) pending = null;
      }
    })();

    return pending;
  }

  subscribe(() => {
    void refresh();
  });

  return { tree, refresh, failed, reset };
}
