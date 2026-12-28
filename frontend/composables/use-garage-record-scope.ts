import type { MaybeRefOrGetter } from "vue";
import { useI18n } from "vue-i18n";
import type { TResponse } from "~/lib/requests";

export function useGarageRecordScope(groupId: MaybeRefOrGetter<string>) {
  const { tenant, session, readOnly } = useGarageContext();
  const { t } = useI18n();
  let controller = new AbortController();
  let disposed = false;
  let latest = 0;
  const pending = ref(0);
  const busy = computed(() => pending.value > 0);
  const error = ref("");
  const active = () => !disposed && !!session.value && tenant.value === toValue(groupId) && !readOnly.value;
  watch(
    [tenant, session, readOnly, () => toValue(groupId)],
    () => {
      controller.abort();
      controller = new AbortController();
      pending.value = 0;
      error.value = "";
    },
    { flush: "sync" }
  );
  onScopeDispose(() => {
    disposed = true;
    controller.abort();
    pending.value = 0;
  });

  async function run<T>(call: (signal: AbortSignal) => Promise<TResponse<T>>): Promise<T | undefined> {
    if (!active()) return;
    const ticket = ++latest;
    const { signal } = controller;
    pending.value++;
    error.value = "";
    try {
      const result = await garageRequest(call(signal), signal);
      if (!result || signal.aborted || !active()) return;
      if (result.error) {
        const response = result.data as { error?: string };
        if (ticket === latest) error.value = response?.error || t("garage.issues.request_error");
        return;
      }
      if (
        result.data &&
        typeof result.data === "object" &&
        "groupId" in result.data &&
        result.data.groupId !== toValue(groupId)
      )
        return;
      return result.data;
    } catch {
      if (!signal.aborted && active() && ticket === latest) error.value = t("garage.issues.request_error");
    } finally {
      if (!signal.aborted) pending.value--;
    }
  }

  return { run, busy, error };
}
