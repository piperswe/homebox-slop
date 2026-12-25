import type { InjectionKey, Ref } from "vue";
import { useI18n } from "vue-i18n";
import { toast } from "@/components/ui/sonner";
import { uploadBatch, type UploadBatchResult } from "~/lib/attachments/upload";
import type { AttachmentTypes } from "~~/lib/api/types/non-generated";
import type { EntityOut } from "~~/lib/api/types/data-contracts";

export type CompletedUpload = {
  /** Increases with every batch, so a page can tell whether one is newer than its data. */
  seq: number;
  entity: EntityOut;
  /** The batch was started from the edit form, which saves itself afterwards. */
  persistForm: boolean;
};

export type AttachmentUploader = ReturnType<typeof useAttachmentUploader>;

const uploaderKey: InjectionKey<AttachmentUploader> = Symbol("attachment-uploader");

/**
 * The upload state of one item page. It lives in the page that stays mounted
 * across the item's tabs, so a slow upload outlasts the controls that started
 * it. Components report nothing back: pages watch `completed`.
 */
export function useAttachmentUploader(itemId: Ref<string>) {
  const { t } = useI18n();
  const api = useUserApi();
  const publicApi = usePublicApi();

  const busy = ref(false);
  const progress = reactive({ current: 0, total: 0 });
  const completed = shallowRef<CompletedUpload | null>(null);
  const maxUploadMB = ref<number | null>(null);
  let seq = 0;

  onMounted(async () => {
    try {
      const { data, error } = await publicApi.status();
      if (!error && data.maxUploadSize > 0) {
        maxUploadMB.value = data.maxUploadSize;
      }
    } catch {
      // Without the limit, the server's own answer is the only check.
    }
  });

  async function upload(
    files: File[] | null,
    category: AttachmentTypes,
    { persistForm = false } = {}
  ): Promise<UploadBatchResult<EntityOut> | "busy" | null> {
    if (!files || files.length === 0) {
      return null;
    }
    if (busy.value) {
      toast.error(t("components.item.upload_controls.busy"));
      return "busy";
    }

    const id = itemId.value;
    busy.value = true;
    try {
      const result = await uploadBatch<EntityOut>(files, category, {
        send: (file, type) => api.items.attachments.add(id, file, file.name, type),
        maxUploadMB: maxUploadMB.value,
        onProgress: (current, total) => Object.assign(progress, { current, total }),
      });

      for (const { name, reason } of result.failures) {
        toast.error(t(`components.item.upload_controls.failure.${reason}`, { name, limit: maxUploadMB.value ?? 0 }));
      }

      if (result.entity) {
        toast.success(t("items.toast.attachment_uploaded"));
        const entity = await latestItem(id, result);
        if (entity) {
          completed.value = { seq: ++seq, entity, persistForm };
        }
      }
      return result;
    } finally {
      busy.value = false;
    }
  }

  // Fetched afresh: something may have been deleted since the last successful
  // upload answered, and its snapshot would bring that back.
  async function latestItem(id: string, { entity, failures }: UploadBatchResult<EntityOut>) {
    try {
      const { data, error } = await api.items.getFresh(id);
      if (!error && data.id === id) {
        return data;
      }
    } catch {
      // Fall through.
    }
    // With nothing failing after it, the last upload's answer is current enough.
    return failures.length === 0 ? entity : null;
  }

  const uploader = { busy, progress, completed, maxUploadMB, upload };
  provide(uploaderKey, uploader);
  return uploader;
}

export function useInjectedAttachmentUploader(): AttachmentUploader {
  const uploader = inject(uploaderKey);
  if (!uploader) {
    throw new Error("no attachment uploader provided");
  }
  return uploader;
}
