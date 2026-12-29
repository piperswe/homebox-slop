import { useEventBus } from "@vueuse/core";
import { useI18n } from "vue-i18n";
import { toast } from "@/components/ui/sonner";
import type { DialogID } from "~/components/ui/dialog-provider/utils";
import { useDialog } from "~/components/ui/dialog-provider/utils";

type AttachmentTarget = { itemId: string; attachmentId: string };
type AttachmentDeleted = AttachmentTarget & {
  tenant: string | null;
  session: number;
};
const eventKey = "homebox:viewer-attachment-deleted";

// Viewers can outlive the tab that opened them. Deliver the actual mutation to
// the mounted page, independently of whichever dialog currently owns onClose.
export function onViewerAttachmentDeleted(handler: (target: AttachmentTarget) => void) {
  const bus = useEventBus<AttachmentDeleted>(eventKey);
  const auth = useAuthContext();
  const prefs = useViewPreferences();
  bus.on(event => {
    if (event.session === auth.sessionVersion && event.tenant === (prefs.value.collectionId ?? null)) handler(event);
  });
}

export function useAttachmentViewerDeletion(
  dialogId: DialogID.ItemImage | DialogID.ItemDocument | DialogID.ItemVideo,
  selected: () => AttachmentTarget
) {
  const { t } = useI18n();
  const confirm = useConfirm();
  const { activeDialog, closeDialog } = useDialog();
  const prefs = useViewPreferences();
  const auth = useAuthContext();
  let openedTenant = prefs.value.collectionId ?? null;
  let openedSession = auth.sessionVersion;
  const api = useUserApi(null);
  const bus = useEventBus<AttachmentDeleted>(eventKey);
  let generation = 0;
  const pending = reactive(new Set<string>());
  const key = ({ itemId, attachmentId }: AttachmentTarget) => `${itemId}/${attachmentId}`;
  const invalidate = () => {
    generation++;
  };
  const opened = () => {
    invalidate();
    openedTenant = prefs.value.collectionId ?? null;
    openedSession = auth.sessionVersion;
  };
  watch(
    activeDialog,
    (value, previous) => {
      if (previous === dialogId && value !== dialogId) invalidate();
    },
    { flush: "sync" }
  );
  onBeforeUnmount(invalidate);

  async function deleteAttachment() {
    const { itemId, attachmentId } = selected();
    const target = { itemId, attachmentId };
    const start = generation;
    const tenant = openedTenant;
    const session = openedSession;
    const targetKey = key(target);
    const sameContext = () => auth.sessionVersion === session && (prefs.value.collectionId ?? null) === tenant;
    const current = () =>
      activeDialog.value === dialogId && generation === start && key(selected()) === targetKey && sameContext();
    if (!target.itemId || !target.attachmentId || !current() || pending.has(targetKey)) return;
    pending.add(targetKey);
    try {
      const result = await confirm.open({
        title: t("confirm.delete_attachment"),
        message: t("items.delete_attachment_confirm"),
        tone: "destructive",
      });
      // Closing/reopening (even the same ID) invalidates confirmation ownership.
      if (result.isCanceled || !current()) return;
      const response = await api.items.attachments
        .delete(target.itemId, target.attachmentId, tenant ?? undefined)
        .catch(() => null);
      if (response?.status !== 204 || response.error) {
        if (sameContext()) toast.error(t("items.toast.failed_delete_attachment"));
        return;
      }
      // A successful DELETE belongs to this entity, not the active dialog.
      bus.emit({ ...target, tenant, session });
      if (current()) closeDialog(dialogId);
      if (sameContext()) toast.success(t("items.toast.attachment_deleted"));
    } finally {
      pending.delete(targetKey);
    }
  }
  return {
    opened,
    deleteAttachment,
    deletionPending: computed(() => pending.has(key(selected()))),
  };
}
