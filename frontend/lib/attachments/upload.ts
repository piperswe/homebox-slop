import { AttachmentTypes } from "../api/types/non-generated";
import { categoryFor, exceedsUploadLimit } from "./media";

/**
 * - `tooLarge`: over the limit Homebox reports, so it was never sent.
 * - `rejectedTooLarge`: answered 413, possibly by a proxy with a lower limit.
 * - `failed`: anything else, including a dropped connection and a success
 *   status that did not come with the item.
 */
export type UploadFailureReason = "tooLarge" | "rejectedTooLarge" | "failed";

export type UploadFailure = { name: string; reason: UploadFailureReason };

export type UploadBatchResult = {
  uploaded: number;
  reused?: number;
  failures: UploadFailure[];
  needsRefresh: boolean;
};

export type UploadBatchOptions<E> = {
  send: (
    file: File,
    type: AttachmentTypes
  ) => Promise<{ data: E; error: boolean; status: number; response?: Response }>;
  /** The item and exact attachment identified by the server for this upload. */
  onStored?: (entity: E, attachmentId: string) => void;
  maxUploadMB?: number | null;
  onProgress?: (current: number, total: number) => void;
};

/** No category chosen: each file is filed by its own kind. */
export const AUTOMATIC_CATEGORY = "";

const builtinCategories = new Set<string>(Object.values(AttachmentTypes));

/**
 * What a picked category sends. Photo already sorts by kind, because only images
 * can be photos: videos become videos and anything else a plain attachment.
 */
export function uploadCategory(choice: string): { type: AttachmentTypes; customCategoryId?: string } {
  if (choice === AUTOMATIC_CATEGORY) return { type: AttachmentTypes.Photo };
  if (builtinCategories.has(choice)) return { type: choice as AttachmentTypes };
  return { type: AttachmentTypes.Attachment, customCategoryId: choice };
}

/** A link has no file to go by, so without a choice it is a plain attachment. */
export function linkCategory(choice: string) {
  return uploadCategory(choice || AttachmentTypes.Attachment);
}

/**
 * Whether a response body is the item. A proxy's login page answers 200 too,
 * and counting that as stored would discard the only copy of a recording.
 */
function isItem(data: unknown): data is { id: string; attachments: unknown[] } {
  const item = data as { id?: unknown; attachments?: unknown } | null;
  return typeof item?.id === "string" && Array.isArray(item.attachments);
}

/** Uploads files one at a time under one category, carrying on past failures. */
export async function uploadBatch<E>(
  files: File[],
  category: AttachmentTypes,
  { send, onStored, maxUploadMB, onProgress }: UploadBatchOptions<E>
): Promise<UploadBatchResult> {
  const result: UploadBatchResult = { uploaded: 0, failures: [], needsRefresh: false };

  for (const [index, file] of files.entries()) {
    onProgress?.(index + 1, files.length);

    if (exceedsUploadLimit(file.size, maxUploadMB)) {
      result.failures.push({ name: file.name, reason: "tooLarge" });
      continue;
    }

    try {
      const { data, error, status, response } = await send(file, categoryFor(file, category));
      if (error || !isItem(data)) {
        result.failures.push({ name: file.name, reason: status === 413 ? "rejectedTooLarge" : "failed" });
        continue;
      }
      const outcome = data as { attachmentId?: string; deduplicated?: boolean };
      if (outcome.deduplicated) result.reused = (result.reused ?? 0) + 1;
      else result.uploaded++;
      const id = outcome.attachmentId ?? response?.headers.get("X-Homebox-Attachment-ID")?.trim();
      if (
        id &&
        /^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(id) &&
        id !== "00000000-0000-0000-0000-000000000000" &&
        data.attachments.some(attachment => (attachment as { id?: unknown } | null)?.id === id)
      ) {
        onStored?.(data, id);
      } else {
        result.needsRefresh = true;
      }
    } catch {
      // fetch rejects when the server drops the connection on an oversized body.
      result.failures.push({ name: file.name, reason: "failed" });
    }
  }

  return result;
}

/**
 * Adds uploads to a list a page already shows. Merging only what is new, rather
 * than taking a whole snapshot, cannot bring back something deleted meanwhile.
 */
export function withAdded<A extends { id: string }>(current: A[], added: A[]): A[] {
  const ids = new Set(added.map(attachment => attachment.id));
  return [...current.filter(attachment => !ids.has(attachment.id)), ...added];
}
