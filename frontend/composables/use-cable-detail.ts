import type {
  CableDetail,
  CablesCatalog,
  CableConnections,
  CableHistory,
  CableStock,
  ItemDetailContext,
} from "~/lib/api/types/data-contracts";

export function useCableDetail(context: Ref<ItemDetailContext | undefined>) {
  const { items } = useUserApi();
  const { readOnly } = useGarageContext();
  const data = shallowRef<{
    detail: CableDetail;
    catalog: CablesCatalog;
    history: CableHistory;
    connections: CableConnections;
    stock?: CableStock;
  }>();
  const failed = ref(false);
  let version = 0;
  async function load() {
    const current = context.value;
    const request = ++version;
    failed.value = false;
    if (!current || current.profile !== "cable" || readOnly.value) {
      data.value = undefined;
      return;
    }
    const id = current.item.id;
    const spool = current.cableKind === "bulk_wire_spool";
    try {
      const [catalog, detail, history, connections, stock] = await Promise.all([
        items.cableCatalog(),
        items.cableProfile(id),
        items.cableHistory(id),
        items.cableConnections(id),
        spool ? items.wireStock(id) : undefined,
      ]);
      if (request !== version) return;
      if (
        catalog.error ||
        detail.error ||
        history.error ||
        connections.error ||
        stock?.error ||
        detail.data.entityId !== id ||
        detail.data.profile.kind !== current.cableKind
      )
        throw new Error();
      data.value = {
        catalog: catalog.data,
        detail: detail.data,
        history: history.data,
        connections: connections.data,
        stock: stock?.data,
      };
    } catch {
      if (request === version) {
        failed.value = true;
        data.value = undefined;
      }
    }
  }
  watch([context, readOnly], load, { immediate: true, flush: "sync" });
  onScopeDispose(() => version++);
  return { data, failed, load };
}
