import type { CableDetail, CablesCatalog, ItemDetailContext } from "~/lib/api/types/data-contracts";

export function useCableDetail(context: Ref<ItemDetailContext | undefined>) {
  const { items } = useUserApi();
  const { readOnly } = useGarageContext();
  const data = shallowRef<{ detail: CableDetail; catalog: CablesCatalog }>();
  const failed = ref(false);
  let version = 0;
  async function load() {
    const current = context.value;
    const request = ++version;
    failed.value = false;
    // ItemShell is keyed by collection, session and item. Retain mounted forms
    // through transient failures but discard data immediately on revoked access.
    if (!current || current.profile !== "cable" || data.value?.detail.entityId !== current.item.id)
      data.value = undefined;
    if (!current || current.profile !== "cable" || readOnly.value) return;
    try {
      const [catalog, detail] = await Promise.all([items.cableCatalog(), items.cableProfile(current.item.id, true)]);
      if (request !== version) return;
      if (catalog.error || detail.error) {
        if ([catalog, detail].some(r => [401, 403, 404].includes(r.status))) data.value = undefined;
        throw new Error();
      }
      if (
        !detail.data.overview ||
        detail.data.entityId !== current.item.id ||
        detail.data.profile.kind !== current.cableKind
      )
        throw new Error();
      data.value = { catalog: catalog.data, detail: detail.data };
    } catch {
      if (request === version) failed.value = true;
    }
  }
  let pending: Promise<void>;
  watch(
    [context, readOnly],
    () => {
      pending = load();
    },
    { immediate: true, flush: "sync" }
  );
  onScopeDispose(() => version++);
  return { data, failed, settled: () => pending };
}
