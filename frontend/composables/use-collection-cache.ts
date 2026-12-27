import { getActivePinia } from "pinia";
import { useTagStore } from "~/stores/tags";
import { useLocationStore } from "~/stores/locations";
import { useEntityTypeStore } from "~/stores/entityTypes";
import { resetCurrency, useFormatCurrency } from "./use-formatters";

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
    // First tenant selection also invalidates default-tenant reads already
    // started by the layout. Refill the caches immediately.
    void Promise.allSettled([
      tags.ensureAllTagsFetched(),
      locations.ensureLocationsFetched(),
      locations.refreshParents(),
      locations.refreshTree(),
      types.ensureFetched(),
      useFormatCurrency(),
    ]);
  }
}
