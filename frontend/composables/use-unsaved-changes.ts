import { useI18n } from "vue-i18n";
import { onBeforeCollectionSwitch } from "./use-collections";

/**
 * Asks before the changes of a form are lost: by leaving the page, by going to another record in the
 * same page, by switching the collection, or by closing the tab. Call `settled` once they are saved
 * and the page is left on purpose.
 */
export function useUnsavedChanges({ changed, busy }: { changed: () => boolean; busy?: () => boolean }) {
  const { t } = useI18n();
  const confirm = useConfirm();
  let done = false;

  async function mayLeave() {
    if (done) return true;
    if (busy?.()) return false;
    if (!changed()) return true;
    const { data } = await confirm.open({
      title: t("confirm.discard_changes"),
      message: t("detail_tabs.discard"),
      tone: "destructive",
    });
    return !!data;
  }

  onBeforeRouteLeave(mayLeave);
  onBeforeRouteUpdate((to, from) => to.params.id === from.params.id || mayLeave());
  // The page is loaded anew after a switch, which must not ask a second time.
  onBeforeCollectionSwitch(async () => (done = await mayLeave()));
  useEventListener(window, "beforeunload", (event: BeforeUnloadEvent) => {
    if (!done && (busy?.() || changed())) event.preventDefault();
  });

  return { settled: () => (done = true), reset: () => (done = false) };
}
