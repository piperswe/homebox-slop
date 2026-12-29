import type { CoverageItem, GarageWarrantyOverview } from "~~/lib/api/types/data-contracts";
import { ServerEvent, onServerEvent } from "@/composables/use-server-events";
import { getLocaleCode } from "./use-formatters";
import { fmtCurrency, fmtCurrencyAsync } from "./utils";

/** The owned items behind the insurance and warranty overviews. */
export function useCoverage(includeGarage = false) {
  const nuxt = useNuxtApp();
  const { tenant, session, readOnly } = useGarageContext();
  const items = shallowRef<CoverageItem[] | null>(null);
  const failed = ref(false);
  const money = shallowRef<(value: number) => string>(value => String(value));
  const { today, refresh: refreshToday } = useToday();
  const garage = shallowRef<GarageWarrantyOverview | null>(null);

  let active: AbortController | undefined;
  let pendingReload: ReturnType<typeof setTimeout> | undefined;
  let mounted = false;

  async function load(): Promise<"ok" | "failed" | "superseded"> {
    const group = tenant.value;
    const owner = session.value;
    if (!mounted || !group || !owner || readOnly.value) return "failed";

    active?.abort();
    const controller = new AbortController();
    active = controller;
    const { signal } = controller;
    const current = () => !signal.aborted && tenant.value === group && session.value === owner && !readOnly.value;
    const api = await nuxt.runWithContext(() => useUserApi(group));
    if (!current()) return "superseded";
    if (!includeGarage) {
      void api.group.get(group, true, signal).then(
        async response => {
          if (!current() || response.error || response.fromCache || !response.data.currency) return;
          const { currency } = response.data;
          // Loads how many decimals each currency has, which fmtCurrency needs.
          await nuxt.runWithContext(() => fmtCurrencyAsync(0, currency, getLocaleCode()));
          if (!current()) return;
          money.value = value => fmtCurrency(value, currency, getLocaleCode());
        },
        () => {}
      );
    }
    refreshToday();
    const [report, structured] = await Promise.allSettled([
      api.coverage.get(group, signal),
      includeGarage ? api.coverage.warranties(group, signal) : undefined,
    ]);
    if (!current()) return "superseded";

    const reportData =
      report.status === "fulfilled" && !report.value.error && !report.value.fromCache ? report.value.data : null;
    const garageData =
      structured.status === "fulfilled" && structured.value && !structured.value.error && !structured.value.fromCache
        ? structured.value.data
        : null;
    if (reportData) items.value = reportData.items;
    if (garageData) garage.value = garageData;
    failed.value = !reportData || (includeGarage && !garageData);
    return failed.value ? "failed" : "ok";
  }

  function cancelReload() {
    clearTimeout(pendingReload);
    active?.abort();
  }

  function reload() {
    void load();
  }

  onMounted(() => {
    mounted = true;
    reload();
  });
  watch(
    [tenant, session],
    () => {
      cancelReload();
      items.value = null;
      garage.value = null;
      failed.value = false;
      money.value = value => String(value);
      reload();
    },
    { flush: "sync" }
  );
  watch(
    readOnly,
    offline => {
      if (offline) cancelReload();
      else reload();
    },
    { flush: "sync" }
  );
  onPageRefresh(async () => {
    if ((await load()) !== "ok") throw new Error("failed to reload the coverage report");
  });
  onPageVisible(reload);
  onServerEvent(ServerEvent.EntityMutation, () => {
    if (!mounted || readOnly.value) return;
    clearTimeout(pendingReload);
    pendingReload = setTimeout(reload, 2000);
  });
  onBeforeUnmount(() => {
    mounted = false;
    cancelReload();
  });

  return { items, failed, money, today, load, garage };
}
