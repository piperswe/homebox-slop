import { useI18n } from "vue-i18n";
import type { TResponse } from "~/lib/requests";

export function useGarageRecordScope(groupId: string) {
  const { tenant, session, readOnly } = useGarageContext();
  const { t } = useI18n();
  const user = session.value;
  const controller = new AbortController();
  const pending = ref(0);
  const busy = computed(() => pending.value > 0);
  const error = ref("");
  const active = () =>
    !!user && tenant.value === groupId && session.value === user && !readOnly.value && !controller.signal.aborted;
  watch(
    [tenant, session, readOnly],
    () => {
      if (!active()) controller.abort();
    },
    { flush: "sync" }
  );
  onScopeDispose(() => controller.abort());

  async function run<T>(call: (signal: AbortSignal) => Promise<TResponse<T>>): Promise<T | undefined> {
    if (!active()) return;
    pending.value++;
    error.value = "";
    try {
      const result = await garageRequest(call(controller.signal), controller.signal);
      if (!result || !active()) return;
      if (result.error) {
        const response = result.data as { error?: string };
        error.value = response?.error || t("garage.issues.request_error");
        return;
      }
      if (result.data && typeof result.data === "object" && "groupId" in result.data && result.data.groupId !== groupId)
        return;
      return result.data;
    } catch {
      if (active()) error.value = t("garage.issues.request_error");
    } finally {
      pending.value--;
    }
  }

  return { run, busy, error };
}
