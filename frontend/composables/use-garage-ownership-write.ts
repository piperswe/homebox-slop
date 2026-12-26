import { useI18n } from "vue-i18n";
export function useGarageOwnershipWrite(canWrite: () => boolean, committed: () => void) {
  const { t } = useI18n();
  const pending = ref(false);
  const error = ref("");
  let active: AbortController | undefined;
  onBeforeUnmount(() => active?.abort());

  async function save(run: (signal: AbortSignal) => Promise<{ error: boolean }>) {
    if (pending.value || !canWrite()) return;
    const ctl = new AbortController();
    active = ctl;
    error.value = "";
    pending.value = true;
    try {
      const result = await garageRequest(run(ctl.signal), ctl.signal);
      if (!result) return;
      if (result.error) error.value = t("garage.ownership.write_failed");
      else committed();
    } catch {
      if (!ctl.signal.aborted) error.value = t("garage.ownership.write_failed");
    } finally {
      if (!ctl.signal.aborted) pending.value = false;
    }
  }

  return { pending, error, save };
}
