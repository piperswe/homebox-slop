import { useDebounceFn } from "@vueuse/core";
import type { CoverageItem, GarageWarrantyOverview } from "~~/lib/api/types/data-contracts";
import { ServerEvent, onServerEvent } from "@/composables/use-server-events";

/** The owned items behind the insurance and warranty overviews. */
export function useCoverage(includeGarage = false) {
  const api = useUserApi();
  const items = shallowRef<CoverageItem[] | null>(null);
  const failed = ref(false);
  const money = shallowRef<(value: number) => string>(value => String(value));
  const { today, refresh: refreshToday } = useToday();
  const garage = shallowRef<GarageWarrantyOverview | null>(null);
  const garageContext = includeGarage ? useGarageContext() : null;

  let latest = 0;
  let active: AbortController | undefined;

  /** Says how this attempt went; "superseded" when a newer one took over. */
  async function load(): Promise<"ok" | "failed" | "superseded"> {
    const attempt = ++latest;
    const tenant = garageContext?.tenant.value;
    const session = garageContext?.session.value;
    active?.abort();
    active = new AbortController();
    const signal = active.signal;
    // Not awaited: a failure to format must not stop the list. It is asked for
    // on every load so that a retry picks up the currency too.
    useFormatCurrency().then(
      format => (money.value = format),
      () => {}
    );
    refreshToday();
    try {
      const [report, structured] = await Promise.all([
        api.coverage.get(tenant ?? undefined, signal),
        tenant && session && !garageContext?.readOnly.value ? api.coverage.warranties(tenant, signal) : undefined,
      ]);
      // A slow earlier load must not overwrite a newer one.
      if (attempt !== latest) return "superseded";
      failed.value = !!report.error || !!structured?.error;
      if (!report.error) items.value = report.data.items;
      if (structured && !structured.error) garage.value = structured.data;
      return failed.value ? "failed" : "ok";
    } catch {
      // The request itself rejects when the server cannot be reached.
      if (attempt !== latest) return "superseded";
      failed.value = true;
      return "failed";
    }
  }

  onMounted(load);
  onPageRefresh(async () => {
    if ((await load()) === "failed") throw new Error("failed to reload the coverage report");
  });
  onPageVisible(load);
  // A bulk edit sends many events; one reload after them is enough.
  onServerEvent(ServerEvent.EntityMutation, useDebounceFn(load, 2000));
  if (garageContext) {
    watch([garageContext.tenant, garageContext.session, garageContext.readOnly], () => {
      garage.value = null;
      items.value = null;
      void load();
    });
  }
  onBeforeUnmount(() => {
    ++latest;
    active?.abort();
  });

  return { items, failed, money, today, load, garage };
}
