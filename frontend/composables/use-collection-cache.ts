import { getActivePinia } from "pinia";
import { useTagStore } from "~/stores/tags";
import { useLocationStore } from "~/stores/locations";
import { useEntityTypeStore } from "~/stores/entityTypes";
import { resetCurrency, useFormatCurrency } from "./use-formatters";

/**
 * The collection just became known, and what was read without naming one was for
 * it. Keep that, also what is still on its way, and name it from now on.
 */
export function adoptCollectionCaches() {
  const pinia = getActivePinia();
  if (!pinia) return;
  const tags = useTagStore(pinia);
  const types = useEntityTypeStore(pinia);
  for (const store of [tags, types, useLocationStore(pinia)]) store.renewClient();
  void Promise.allSettled([tags.ensureAllTagsFetched(), types.ensureFetched(), useFormatCurrency()]);
}

/** Forget collection-specific in-memory state and invalidate outstanding reads. */
export function resetCollectionCaches(refresh = false) {
  resetCurrency();
  const pinia = getActivePinia();
  if (!pinia) return;
  const tags = useTagStore(pinia);
  const locations = useLocationStore(pinia);
  const types = useEntityTypeStore(pinia);
  tags.resetForSession();
  locations.resetForSession();
  types.resetForSession();
  if (refresh) {
    // A selection also invalidates reads already started by the layout for
    // another collection. Refill the caches immediately.
    void Promise.allSettled([tags.ensureAllTagsFetched(), types.ensureFetched(), useFormatCurrency()]);
  }
}
