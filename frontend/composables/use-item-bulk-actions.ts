import { useI18n } from "vue-i18n";
import { toast } from "~/components/ui/sonner";
import { useDialog } from "~/components/ui/dialog-provider";
import { DialogID } from "~/components/ui/dialog-provider/utils";
import { hasGarageDeletionHistory } from "~/lib/garage";
import {
  bulkActionTitleKey,
  countLocations,
  deleteWithCurrentLinks,
  needsArchiveChange,
  runSequentially,
} from "~/lib/item-selection";
import { itemWrites } from "~/lib/serial-queue";
import type { SelectionItem } from "~/lib/item-selection";

// Shared by every caller so that two bulk runs can't interleave their writes.
const busy = ref(false);

export function useItemBulkActions() {
  const { t } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();
  const confirmGarageResume = useConfirmGarageResume();
  const preferences = useViewPreferences();
  const { openDialog } = useDialog();

  const key = (name: string) => `components.item.view.table.dropdown.${name}`;

  /** Runs `action` unless another one is running. Resolves to false if nothing was mutated. */
  async function exclusively(action: () => Promise<boolean>): Promise<boolean> {
    if (busy.value) return false;
    busy.value = true;
    try {
      return await action();
    } finally {
      busy.value = false;
    }
  }

  async function confirmed(
    action: "archive" | "restore" | "delete" | "duplicate",
    items: SelectionItem[],
    message: string
  ) {
    const { isCanceled } = await confirm.open({
      title: t(bulkActionTitleKey(action, items)),
      message,
      tone: action === "delete" ? "destructive" : "default",
    });
    return !isCanceled;
  }

  function withLocationNote(message: string, items: SelectionItem[], note: string) {
    const count = countLocations(items);
    return count > 0 ? `${message} ${t(key(note), { count })}` : message;
  }

  function write<T>(values: T[], fn: (value: T) => Promise<{ error?: unknown }>) {
    return itemWrites.run(() => runSequentially(values, fn));
  }

  function report(result: { succeeded: number; failed: number }, success: string) {
    if (result.failed > 0) {
      toast.error(
        t(key("bulk_failed"), {
          failed: result.failed,
          total: result.succeeded + result.failed,
        })
      );
      return;
    }
    toast.success(t(key(success), { count: result.succeeded }));
  }

  function setArchived(items: SelectionItem[], archived: boolean) {
    const targets = needsArchiveChange(items, archived);
    return exclusively(async () => {
      if (targets.length === 0) return false;

      // Archiving a location hides it from the location pickers, so that is confirmed even for one.
      if (targets.length > 1 || (archived && countLocations(targets) > 0)) {
        const message = t(key(archived ? "archive_confirmation" : "restore_confirmation"), { count: targets.length });
        const accepted = archived
          ? await confirmed("archive", targets, withLocationNote(message, targets, "archive_locations_note"))
          : await confirmed("restore", targets, message);
        if (!accepted) return false;
      }

      const result = await write(targets, async ({ id }) => {
        const response = await api.items.patch(id, { id, archived });
        return !archived && (await confirmGarageResume(id, response))
          ? api.items.patch(id, { id, archived, confirmGarageResume: true })
          : response;
      });
      report(result, archived ? "archive_success" : "restore_success");
      return result.succeeded > 0;
    });
  }

  function deleteItems(items: SelectionItem[]) {
    return exclusively(async () => {
      const previews: Awaited<ReturnType<typeof api.items.deletionPreview>>[] = [];
      for (let i = 0; i < items.length; i += 4) {
        previews.push(...(await Promise.all(items.slice(i, i + 4).map(item => api.items.deletionPreview(item.id)))));
      }
      if (previews.some(preview => !preview.data || preview.error)) {
        toast.error(t("items.toast.failed_delete_item"));
        return false;
      }
      if (previews.some(preview => (preview.data?.garageDocumentOwners.length ?? 0) > 0)) {
        toast.error(t("garage.ownership.original_in_use"));
        return false;
      }
      const garageHistory = new Set(
        items.filter((_, i) => hasGarageDeletionHistory(previews[i]?.data)).map(item => item.id)
      );
      const message =
        items.length > 1 || countLocations(items) > 0
          ? withLocationNote(
              t(key("delete_count_confirmation"), { count: items.length }),
              items,
              "delete_locations_note"
            )
          : t(key("delete_confirmation"));
      const historyMessage = garageHistory.size
        ? `

${t("garage.delete.bulk_preview", { count: garageHistory.size })}`
        : "";
      if (previews.some(preview => preview.data?.cableEvidenceInUse)) {
        toast.error(t("cables.evidence_in_use"));
        return false;
      }
      const cables = new Map(items.map((item, i) => [item.id, previews[i]?.data?.cables]));
      const connections = previews.flatMap(preview => preview.data?.cables?.connections ?? []).join(", ");
      const cableMessage = connections ? "\n\n" + t("cables.disconnect", { connections }) : "";
      if (!(await confirmed("delete", items, message + historyMessage + cableMessage))) return false;

      const result = await write(items, item =>
        deleteWithCurrentLinks(
          cables.get(item.id),
          () => api.items.deletionPreview(item.id),
          links => confirmed("delete", [item], t("cables.disconnect", { connections: links.join(", ") })),
          token => api.items.delete(item.id, garageHistory.has(item.id), token)
        )
      );
      if (result.failed > 0) report(result, "");
      return result.succeeded > 0;
    });
  }

  function duplicateItems(items: SelectionItem[], { confirmFirst = false } = {}) {
    return exclusively(async () => {
      if (confirmFirst) {
        const message = t(key("duplicate_confirmation"), {
          count: items.length,
        });
        if (!(await confirmed("duplicate", items, message))) return false;
      }

      const settings = preferences.value.duplicateSettings;
      const result = await write(items, item =>
        api.items.duplicate(item.id, {
          copyMaintenance: settings.copyMaintenance,
          copyAttachments: settings.copyAttachments,
          copyCustomFields: settings.copyCustomFields,
          copyPrefix: settings.copyPrefixOverride ?? t("items.duplicate.prefix"),
        })
      );
      if (result.failed > 0) report(result, "");
      return result.succeeded > 0;
    });
  }

  function changeLocation(items: SelectionItem[], onDone: () => void) {
    if (busy.value) return;
    openDialog(DialogID.ItemChangeDetails, {
      params: { items, changeLocation: true, onDone },
    });
  }

  function changeTags(items: SelectionItem[], onDone: () => void) {
    if (busy.value) return;
    openDialog(DialogID.ItemChangeDetails, {
      params: { items, addTags: true, removeTags: true, onDone },
    });
  }

  return {
    busy,
    setArchived,
    deleteItems,
    duplicateItems,
    changeLocation,
    changeTags,
  };
}
