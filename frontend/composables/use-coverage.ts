import type { CoverageItem, GarageWarrantyOverview, ValueLocation } from "~~/lib/api/types/data-contracts";
import { ServerEvent, onServerEvent } from "@/composables/use-server-events";
import { fmtMoney, fmtPlainMoney } from "./use-formatters";
import { loadCurrencyDecimals } from "./utils";
import type { MoneyAmount } from "~~/lib/money";
import { dayChanged } from "~~/lib/overview/dates";
import { midnightTimer } from "~~/lib/overview/midnight";

/** The owned items behind the insurance and warranty overviews. */
export function useCoverage(includeGarage = false) {
  const nuxt = useNuxtApp();
  const { tenant, session, readOnly } = useGarageContext();
  const items = shallowRef<CoverageItem[] | null>(null);
  /** Every location of the collection, for the paths of the items. */
  const locations = shallowRef<ValueLocation[]>([]);
  const failed = ref(false);
  /** Only the Garage warranties are missing. */
  const garageFailed = ref(false);
  const money = shallowRef<(value: MoneyAmount) => string>(fmtPlainMoney);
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
          await nuxt.runWithContext(loadCurrencyDecimals);
          if (!current()) return;
          money.value = value => nuxt.runWithContext(() => fmtMoney(value, currency)) as string;
        },
        () => {}
      );
    }
    refreshToday();
    const asked = new Date();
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
    // The two belong together: an item can be in both, and is then counted from the Garage. So an earlier
    // answer of one never stands next to a new one of the other.
    failed.value = !reportData;
    garageFailed.value = !!reportData && includeGarage && !garageData;
    if (reportData) {
      items.value = reportData.items;
      // A server of an older version does not send them.
      locations.value = reportData.locations ?? [];
      garage.value = garageData;
    }
    if (garageData) {
      collectionDay.schedule(garageData.timeZone);
      // The day ended there while the two were on their way, so what they say of it is out of date.
      if (dayChanged(garageData.timeZone, asked, new Date())) return newDay();
    }
    return failed.value || garageFailed.value ? "failed" : "ok";
  }

  function cancelReload() {
    clearTimeout(pendingReload);
    clearTimeout(retry);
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
      locations.value = [];
      garage.value = null;
      failed.value = false;
      garageFailed.value = false;
      money.value = fmtPlainMoney;
      reload();
    },
    { flush: "sync" }
  );
  // The server judges the Garage warranties by the day in the time zone of the collection, which can begin at another
  // time than the one here.
  const collectionDay = midnightTimer(() => void newDay());
  let retry: ReturnType<typeof setTimeout> | undefined;
  async function newDay(): Promise<"ok" | "failed" | "superseded"> {
    clearTimeout(retry);
    if (!mounted || readOnly.value) return "superseded";
    const outcome = await load();
    if (outcome === "failed" && mounted) retry = setTimeout(() => void newDay(), 60_000);
    return outcome;
  }
  onUnmounted(() => {
    collectionDay.dispose();
    clearTimeout(retry);
  });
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

  return { items, locations, failed, garageFailed, money, today, load, garage };
}
