import { computed, ref } from "vue";
import type { ConnectivityStatus } from "../lib/offline/connectivity";
import type { ConnectivityMonitor } from "../lib/offline/monitor";
import { createStaleTracker } from "../lib/offline/stale";
import { clearInventoryCaches } from "../lib/offline/cache";

const OWNER_KEY = "hb.offline.owner";

const status = ref<ConnectivityStatus>("online");
const reconnectListeners = new Set<() => void>();
let monitor: ConnectivityMonitor | null = null;

export const staleData = createStaleTracker();

let session = 0;
export const offlineSession = () => session;

/** The account the cached data belongs to. */
export const cacheOwner = {
  get(): string | null {
    try {
      return localStorage.getItem(OWNER_KEY);
    } catch {
      return null;
    }
  },
  set(id: string | null) {
    try {
      if (id) localStorage.setItem(OWNER_KEY, id);
      else localStorage.removeItem(OWNER_KEY);
    } catch {
      // Storage can be unavailable; the owner is then simply not remembered.
    }
  },
};

/** Someone signed in: who has to be identified before cached data is shown. */
export function startOfflineSession() {
  session += 1;
  staleData.clear();
  cacheOwner.set(null);
}

/** Forget everything cached for this session: on sign-out and when it expires. */
export async function endOfflineSession() {
  session += 1;
  staleData.clear();
  cacheOwner.set(null);
  await clearInventoryCaches();
}

export function connectMonitor(next: ConnectivityMonitor) {
  monitor = next;
  status.value = next.status();
}

export function publishStatus(next: ConnectivityStatus, previous: ConnectivityStatus) {
  status.value = next;
  if (next === "online" && previous !== "online") {
    reconnectListeners.forEach(listener => listener());
  }
}

/** Calls back each time the server comes back. Returns the way to stop. */
export function onReconnect(listener: () => void): () => void {
  reconnectListeners.add(listener);
  return () => reconnectListeners.delete(listener);
}

export function useConnectivity() {
  return {
    status,
    /** HomeBox cannot be changed right now. */
    readOnly: computed(() => status.value !== "online"),
    retry: async () => (await monitor?.check()) ?? status.value,
  };
}
