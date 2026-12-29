import { cableUUID } from "~/lib/cable-profile";
import type { InjectionKey, Ref } from "vue";
import { useI18n } from "vue-i18n";
import { toast } from "@/components/ui/sonner";
import { uploadBatch, type UploadBatchResult } from "~/lib/attachments/upload";
import type { AttachmentUploadOutcome } from "~/lib/attachments/organization";
import type { AttachmentTypes } from "~~/lib/api/types/non-generated";
import type { EntityOut, ItemAttachment } from "~~/lib/api/types/data-contracts";

export type StoredUpload = {
  /** Increases with every file, so a page can tell what is newer than its data. */
  seq: number;
  itemId: string;
  attachment: ItemAttachment;
};

export type FinishedBatch = {
  itemId: string;
  needsRefresh: boolean;
  /** The edit form that started the batch and saves itself afterwards. */
  form?: symbol;
};

export type AttachmentUploader = ReturnType<typeof useAttachmentUploader>;

const uploaderKey: InjectionKey<AttachmentUploader> = Symbol("attachment-uploader");

function uploadRetryResolved(result: { error: unknown; status: number; data?: AttachmentUploadOutcome }) {
  return (
    (!result.error && typeof result.data?.attachmentId === "string") ||
    (result.status >= 400 && result.status < 500 && ![408, 425, 429].includes(result.status))
  );
}

export function useAttachmentUploadWithChoice(entityKind: "item" | "location" = "item") {
  const { t } = useI18n();
  const api = useUserApi();
  const confirmDuplicate = useConfirm();
  const base = useAppBase();
  const auth = useAuthContext();
  const preferences = useViewPreferences();
  // Keep a retry token only while the outcome of an explicitly confirmed upload is unknown.
  const keptBothKeys = new Map<string, { key: string; expires: number }>();
  watch(
    () => auth.sessionVersion,
    () => keptBothKeys.clear()
  );

  async function fileRetryKey(
    id: string,
    file: File,
    type: AttachmentTypes,
    customCategoryId?: string,
    primary?: boolean,
    tenant?: string
  ) {
    const { sha256 } = await import("@noble/hashes/sha2.js");
    const hash = sha256.create();
    const reader = file.stream().getReader();
    for (;;) {
      const chunk = await reader.read();
      if (chunk.done) break;
      hash.update(chunk.value);
    }
    const digest = Array.from(hash.digest(), byte => byte.toString(16).padStart(2, "0")).join("");
    return JSON.stringify([tenant, id, file.name, type, customCategoryId, primary, digest]);
  }

  async function sendWithDuplicateChoice(
    id: string,
    file: File,
    type: AttachmentTypes,
    {
      customCategoryId,
      primary,
      signal,
      tenant,
      filename = file.name,
      kind = entityKind,
    }: {
      customCategoryId?: string;
      primary?: boolean;
      signal?: AbortSignal;
      tenant?: string;
      filename?: string;
      kind?: "item" | "location";
    } = {}
  ) {
    if (filename !== file.name) file = new File([file], filename, { type: file.type, lastModified: file.lastModified });
    const session = auth.sessionVersion;
    const collection = preferences.value.collectionId;
    const requestTenant = tenant ?? collection ?? undefined;
    const isCurrent = () =>
      !signal?.aborted &&
      session === auth.sessionVersion &&
      (tenant !== undefined || collection === preferences.value.collectionId);
    const details = customCategoryId ? { customCategoryId } : undefined;
    for (const [key, entry] of keptBothKeys) {
      if (entry.expires <= Date.now()) keptBothKeys.delete(key);
    }
    let retryIndex: string | undefined;
    if (keptBothKeys.size) {
      retryIndex = await fileRetryKey(id, file, type, customCategoryId, primary, requestTenant);
      const previous = keptBothKeys.get(retryIndex);
      if (previous) {
        const result = await api.items.attachments.add(
          id,
          file,
          file.name,
          details ? null : type,
          primary,
          signal,
          requestTenant,
          {
            details,
            deduplicate: false,
            idempotencyKey: previous.key,
          }
        );
        if (uploadRetryResolved(result)) keptBothKeys.delete(retryIndex);
        return result;
      }
    }
    const result = await api.items.attachments.add(
      id,
      file,
      file.name,
      details ? null : type,
      primary,
      signal,
      requestTenant,
      { details }
    );
    const differs = result.status === 409 && !!result.data.differences?.length;
    if (!isCurrent() || !result.data?.attachmentId || (!differs && !result.data.deduplicated)) return result;
    const existing = result.data.attachmentId;
    const answer = await confirmDuplicate.open({
      title: t("confirm.duplicate_attachment"),
      tone: "default",
      message: differs
        ? t("attachment_catalog.duplicate_choice", { fields: result.data.differences?.join(", ") })
        : t("attachment_catalog.already_attached"),
      href: `${base.replace(/\/$/, "")}/${kind}/${id}/edit#attachment-${existing}`,
      confirmLabel: t("attachment_catalog.keep_both"),
      cancelLabel: t("attachment_catalog.keep_existing"),
      linkLabel: t("attachment_catalog.open_existing"),
    });
    if (!isCurrent()) return result;
    if (answer.isCanceled) {
      if (!differs) return result;
      const current = await api.items.getLive(id, requestTenant, signal);
      if (current.error || !current.data.attachments.some(attachment => attachment.id === existing)) return result;
      return {
        ...current,
        data: { ...current.data, attachmentId: existing, sha256: result.data.sha256, deduplicated: true },
      };
    }
    const key = cableUUID();
    retryIndex ??= await fileRetryKey(id, file, type, customCategoryId, primary, requestTenant);
    if (!isCurrent()) return result;
    keptBothKeys.set(retryIndex, { key, expires: Date.now() + 24 * 60 * 60 * 1000 });
    const kept = await api.items.attachments.add(
      id,
      file,
      file.name,
      details ? null : type,
      primary,
      signal,
      requestTenant,
      {
        details,
        deduplicate: false,
        idempotencyKey: key,
      }
    );
    if (uploadRetryResolved(kept)) keptBothKeys.delete(retryIndex);
    return kept;
  }

  return sendWithDuplicateChoice;
}

/**
 * The upload state of one item page. It lives in the page that stays mounted
 * across the item's tabs, so a slow upload outlasts the controls that started
 * it. Components report nothing back: pages watch `stored`, `removed` and
 * `finished`. Each file is published as soon as the server has it, so nothing is
 * held back that could undo a later delete or rename.
 */
export function useAttachmentUploader(itemId: Ref<string>, entityKind: "item" | "location" = "item") {
  const { t } = useI18n();
  const api = useUserApi();
  const publicApi = usePublicApi();
  const { readOnly } = useConnectivity();

  const busy = ref(false);
  const progress = reactive({ current: 0, total: 0 });
  const stored = shallowRef<StoredUpload | null>(null);
  const finished = shallowRef<FinishedBatch | null>(null);
  const removed = shallowRef<ReadonlySet<string>>(new Set());
  const maxUploadMB = ref<number | null>(null);
  const history: StoredUpload[] = [];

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

  const sendWithDuplicateChoice = useAttachmentUploadWithChoice(entityKind);

  async function upload(
    files: File[] | null,
    category: AttachmentTypes,
    { form, customCategoryId, deferFinish }: { form?: symbol; customCategoryId?: string; deferFinish?: boolean } = {}
  ): Promise<UploadBatchResult | "busy" | null> {
    if (!files || files.length === 0) {
      return null;
    }
    // Every way in ends here, including dropped and pasted files, which have no button to disable.
    if (readOnly.value) {
      toast.error(t("offline.write_blocked"), { id: "offline-read-only" });
      return null;
    }
    if (busy.value) {
      toast.error(t("components.item.upload_controls.busy"));
      return "busy";
    }

    const id = itemId.value;
    busy.value = true;
    try {
      const result = await uploadBatch<EntityOut & AttachmentUploadOutcome>(files, category, {
        send: (file, type) => sendWithDuplicateChoice(id, file, type, { customCategoryId }),
        maxUploadMB: maxUploadMB.value,
        onStored: (entity, attachmentId) => {
          const attachment = entity.attachments.find(a => a.id === attachmentId);
          if (attachment && entity.id === id && !removed.value.has(attachmentId)) {
            stored.value = { seq: history.length + 1, itemId: id, attachment };
            history.push(stored.value);
          }
        },
        onProgress: (current, total) => Object.assign(progress, { current, total }),
      });

      for (const { name, reason } of result.failures) {
        toast.error(t(`components.item.upload_controls.failure.${reason}`, { name, limit: maxUploadMB.value ?? 0 }));
      }

      if (!deferFinish) finishBatch(id, result.uploaded, result.reused ?? 0, form, result.needsRefresh);
      return result;
    } finally {
      busy.value = false;
    }
  }

  function finishBatch(id: string, uploaded: number, reused: number, form?: symbol, needsRefresh = false) {
    if (id !== itemId.value) return;
    if (reused) toast.info(t("attachment_catalog.already_attached"));
    if (uploaded) toast.success(t("items.toast.attachment_uploaded"));
    if (uploaded || reused) finished.value = { itemId: id, form, needsRefresh };
  }

  /** Tells whichever tab is mounted that an attachment is gone. */
  function remove(attachmentId: string) {
    removed.value = new Set([...removed.value, attachmentId]);
  }

  /** Uploads newer than `seq`, for a page whose data was fetched before them. */
  function storedSince(seq: number, forItem: string): ItemAttachment[] {
    return history
      .filter(entry => entry.seq > seq && entry.itemId === forItem && !removed.value.has(entry.attachment.id))
      .map(entry => entry.attachment);
  }

  const withoutRemoved = (attachments: ItemAttachment[]) => attachments.filter(a => !removed.value.has(a.id));

  async function addLink(url: string, title: string, type: string, customCategoryId?: string) {
    if (readOnly.value || busy.value) return false;
    const id = itemId.value;
    const result = await api.items.attachments.addExternalLink(
      id,
      "link",
      url,
      title,
      type,
      customCategoryId ? { customCategoryId } : undefined
    );
    const attachment = !result.error && result.data.attachments.find(entry => entry.id === result.data.attachmentId);
    if (!attachment) {
      toast.error(t("items.toast.failed_upload_attachment"));
      return false;
    }
    stored.value = { seq: history.length + 1, itemId: id, attachment };
    history.push(stored.value);
    toast.success(t("items.toast.attachment_uploaded"));
    return true;
  }

  const uploader = {
    busy,
    progress,
    stored,
    finished,
    removed: readonly(removed),
    maxUploadMB,
    upload,
    finishBatch,
    itemId,
    addLink,
    remove,
    storedSince,
    withoutRemoved,
  };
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
