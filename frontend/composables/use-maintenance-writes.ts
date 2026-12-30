import { useI18n } from "vue-i18n";
import { useDialog } from "@/components/ui/dialog-provider";
import { DialogID } from "@/components/ui/dialog-provider/utils";
import { toast } from "@/components/ui/sonner";
import type { MaintenanceEntryWithDetails } from "~~/lib/api/types/data-contracts";
import { toDateOnlyString } from "~/lib/datelib/dateOnly";

/** The commands on a maintenance entry, for every list that shows one. */
export function useMaintenanceWrites(options: {
  itemId: () => string | undefined;
  /** Whether the entry is still in the caller's data, so a late confirmation cannot act on a replaced list. */
  isListed: (id: string) => boolean;
  openAppointment: (id: string) => Promise<unknown> | undefined;
  changed: () => void;
}) {
  const refreshCount = useRefreshInboxCount();
  function changed() {
    refreshCount();
    options.changed();
  }
  const nuxt = useNuxtApp();
  const { t } = useI18n();
  const confirm = useConfirm();
  const { openDialog } = useDialog();
  const { tenant, session, readOnly } = useGarageContext();
  let scopeRevision = 0;
  watch([tenant, session, options.itemId], () => scopeRevision++, { flush: "sync" });

  async function startWrite(entry: MaintenanceEntryWithDetails) {
    const collection = tenant.value;
    const owner = session.value;
    const item = options.itemId();
    if (!collection || !owner || readOnly.value) return;
    const revision = scopeRevision;
    return {
      api: await nuxt.runWithContext(() => useUserApi(collection)),
      collection,
      current: () =>
        revision === scopeRevision &&
        !readOnly.value &&
        tenant.value === collection &&
        session.value === owner &&
        options.itemId() === item &&
        options.isListed(entry.id),
    };
  }

  async function deleteEntry(entry: MaintenanceEntryWithDetails) {
    const action = await startWrite(entry);
    if (!action?.current()) return;
    const result = await confirm.open({
      title: t("confirm.delete_maintenance_entry"),
      message: t("maintenance.modal.delete_confirmation"),
      tone: "destructive",
    });
    if (result.isCanceled || !action.current()) return;
    const { error, refused } = await action.api.maintenance.delete(entry.id, action.collection);
    if (!action.current() || refused) return;
    if (error) toast.error(t("maintenance.toast.failed_to_delete"));
    else changed();
  }

  async function completeEntry(entry: MaintenanceEntryWithDetails) {
    const action = await startWrite(entry);
    if (!action?.current()) return;
    if (entry.appointmentId) {
      if (options.itemId()) await options.openAppointment(entry.appointmentId);
      else
        await navigateTo({
          path: `/item/${entry.itemID}/maintenance`,
          query: { appointment: entry.appointmentId },
        });
      return;
    }
    const { error, refused } = await action.api.maintenance.complete(
      entry.id,
      { completedDate: entry.today || toDateOnlyString(new Date()) },
      action.collection,
      entry.timeZone ? undefined : Intl.DateTimeFormat().resolvedOptions().timeZone
    );
    if (!action.current() || refused) return;
    if (error) toast.error(t("maintenance.toast.failed_to_update"));
    else changed();
  }

  function onClose(result?: boolean) {
    if (result) changed();
  }

  function createEntry() {
    const itemId = options.itemId();
    if (itemId) openDialog(DialogID.EditMaintenance, { params: { type: "create", itemId }, onClose });
  }

  function editEntry(entry: MaintenanceEntryWithDetails) {
    openDialog(DialogID.EditMaintenance, { params: { type: "update", maintenanceEntry: entry }, onClose });
  }

  function duplicateEntry(entry: MaintenanceEntryWithDetails) {
    openDialog(DialogID.EditMaintenance, {
      params: { type: "duplicate", maintenanceEntry: entry, itemId: options.itemId() ?? entry.itemID },
      onClose,
    });
  }

  return { createEntry, editEntry, duplicateEntry, completeEntry, deleteEntry };
}
