import { loadServiceRecords, type ServiceRecords } from "~/lib/garage-service-history";
import { MaintenanceFilterStatus } from "~~/lib/api/types/data-contracts";

/**
 * Every service record of one vehicle, published as one snapshot so that no part of
 * the page mixes two loads. A failed reload keeps the last complete snapshot.
 */
export function useVehicleServiceRecords(itemId: () => string) {
  const nuxt = useNuxtApp();
  const { tenant, session, readOnly } = useGarageContext();
  const { today, refresh: refreshToday } = useToday();
  const records = shallowRef<ServiceRecords & { readAt: number }>();
  const loading = ref(false);
  const failed = ref(false);
  let controller: AbortController | undefined;
  let requestedDay: string | undefined;

  async function load(): Promise<boolean> {
    refreshToday();
    controller?.abort();
    loading.value = false;
    const groupId = tenant.value;
    const item = itemId();
    const localDate = today.value;
    requestedDay = localDate;
    if (!groupId || !session.value || readOnly.value) return false;
    const ctl = new AbortController();
    controller = ctl;
    const { signal } = ctl;
    loading.value = true;
    // The log is read last, and the bookings are compared with the log.
    let readAt = performance.now();
    const api = await nuxt.runWithContext(() => useUserApi(groupId));
    const next = await loadServiceRecords(
      {
        history: params => api.garage.serviceHistory(groupId, item, params, signal),
        log: () => {
          readAt = performance.now();
          return api.items.maintenance.getLog(
            item,
            { status: MaintenanceFilterStatus.MaintenanceFilterStatusBoth, localDate },
            groupId,
            signal
          );
        },
      },
      { groupId, itemId: item },
      signal
    ).catch(() => undefined);
    if (signal.aborted) return true;
    loading.value = false;
    failed.value = !next?.complete;
    if (next && (next.complete || !records.value?.complete)) records.value = { ...next, readAt };
    return !failed.value;
  }

  watch(
    [tenant, session, itemId],
    () => {
      records.value = undefined;
      failed.value = false;
      void load();
    },
    { immediate: true, flush: "sync" }
  );
  watch(readOnly, () => void load());
  watch(today, day => {
    if (day !== requestedDay) void load();
  });
  onPageVisible(() => void load());
  onPageRefresh(async () => {
    if (!(await load())) throw new Error("failed to reload service records");
  });
  onScopeDispose(() => controller?.abort());

  return { records, loading, failed, today, load };
}
