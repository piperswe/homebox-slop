import { toast } from "@/components/ui/sonner";
import { configureRequestHooks } from "~~/lib/requests/requests";
import { createMonitor } from "~~/lib/offline/monitor";
import { probeServer } from "~~/lib/offline/connectivity";
import { createRequestHooks } from "~~/lib/offline/guard";
import {
  clearInventoryCaches,
  LEGACY_CACHE,
  cacheStorage,
  loadRetention,
  refreshCachedData,
  storeRetention,
} from "~~/lib/offline/cache";
import {
  cacheOwner,
  connectMonitor,
  manualRefreshActive,
  offlineSession,
  onReconnect,
  publishStatus,
  publishConfirmedOnline,
  staleData,
} from "~~/composables/use-connectivity";
import { emitServerEvent, ServerEvent } from "~~/composables/use-server-events";

const UNREACHABLE_KEY = "hb.offline.unreachable";

function readSessionFlag(key: string): string | null {
  try {
    return sessionStorage.getItem(key);
  } catch {
    return null;
  }
}

function writeSessionFlag(key: string, value: string | null) {
  try {
    if (value === null) sessionStorage.removeItem(key);
    else sessionStorage.setItem(key, value);
  } catch {
    // Current state is held by this page when browser storage is unavailable.
  }
}
export const NETWORK_ONLY_KEY = "hb.offline.network-only-until";

export default defineNuxtPlugin({
  name: "connectivity",
  // After api-base, before anything that makes requests.
  order: -15,
  setup(nuxtApp) {
    const base = useAppBase();
    const statusUrl = `${base}api/v1/status`;
    const t = (key: string) => (nuxtApp.$i18nGlobal as { t: (k: string) => string }).t(key);

    let networkOnlyUntil = Number(readSessionFlag(NETWORK_ONLY_KEY));
    const monitor = createMonitor({
      probe: () => probeServer(window.fetch.bind(window), statusUrl),
      browserOnline: () => navigator.onLine,
      visible: () => document.visibilityState === "visible",
      startUnreachable: readSessionFlag(UNREACHABLE_KEY) === "1",
      onConfirmedOnline: publishConfirmedOnline,
      onChange(status, previous, answered) {
        writeSessionFlag(UNREACHABLE_KEY, status === "online" ? null : "1");
        publishStatus(status, previous, answered);
      },
    });
    connectMonitor(monitor);

    /** Fetches what offline browsing needs, filed under the current account. */
    const download = () => {
      const owner = cacheOwner.get();
      const tenant = useViewPreferences().value.collectionId;
      // The worker's inventory cache keys include both identity and tenant.
      // Adoption can happen before collection selection; wait until both exist.
      if (!useAuthContext().isAuthorized() || !owner || !tenant) return;
      void refreshCachedData({
        apiBase: `${base}api/v1`,
        owner,
        tenant,
        fetcher: window.fetch.bind(window),
      }).catch(() => undefined);
    };
    watch(
      () => useViewPreferences().value.collectionId,
      tenant => {
        if (tenant) void nuxtApp.runWithContext(download);
      }
    );
    useRouter().afterEach((to, from, failure) => {
      // A cancelled navigation leaves the form where it was.
      if (!failure && to.path !== from.path) staleData.leftPage();
    });

    configureRequestHooks(
      createRequestHooks({
        monitor,
        stale: staleData,
        owner: cacheOwner,
        clearCaches: () => clearInventoryCaches(),
        session: offlineSession,
        adopted: () => void nuxtApp.runWithContext(download),
        manualRefresh: manualRefreshActive,
        networkOnly: () => networkOnlyUntil > Date.now(),
        notify(kind) {
          if (kind === "stale") {
            toast.error(t("offline.stale_data"), {
              id: "offline-stale",
              duration: 15_000,
              action: {
                label: t("offline.reload"),
                onClick: () => {
                  // Wait for the server itself, however slow, not the cache.
                  networkOnlyUntil = Date.now() + 60_000;
                  writeSessionFlag(NETWORK_ONLY_KEY, String(networkOnlyUntil));
                  window.location.reload();
                },
              },
            });
            return;
          }
          toast.error(t(kind === "read-only" ? "offline.write_blocked" : "offline.write_failed"), {
            id: `offline-${kind}`,
          });
        },
      })
    );

    window.addEventListener("online", () => monitor.browserChanged(true));
    window.addEventListener("offline", () => monitor.browserChanged(false));
    document.addEventListener("visibilitychange", () => monitor.visibilityChanged());
    monitor.start();

    // What changed while we were away arrives the same way as a live update.
    onReconnect(() => {
      emitServerEvent(ServerEvent.EntityMutation);
      emitServerEvent(ServerEvent.TagMutation);
    });

    void storeRetention(loadRetention());
    void cacheStorage()
      ?.delete(LEGACY_CACHE)
      .catch(() => false);

    if (!import.meta.dev && "serviceWorker" in navigator) {
      void registerServiceWorker(base, () => void nuxtApp.runWithContext(download));
    }
  },
});

/** Registered here rather than by the PWA module, which ignores the sub-path HomeBox may be served under. */
async function registerServiceWorker(base: string, onFirstControl: () => void) {
  let controlled = !!navigator.serviceWorker.controller;
  let reloading = false;
  navigator.serviceWorker.addEventListener("controllerchange", () => {
    if (!controlled) {
      controlled = true;
      // The first visit's requests went out before the worker could cache them.
      onFirstControl();
    } else if (!reloading) {
      // An update took over; load the app that matches it.
      reloading = true;
      window.location.reload();
    }
  });
  try {
    await navigator.serviceWorker.register(`${base}sw.js`, { scope: base, updateViaCache: "none" });
  } catch (e) {
    console.warn("service worker registration failed", e);
  }
}
