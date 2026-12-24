import type { AttachmentTypes } from "../api/types/non-generated";
import { categoryFor, exceedsUploadLimit } from "./media";

/**
 * - `tooLarge`: over the limit Homebox reports, so it was never sent.
 * - `rejectedTooLarge`: answered 413, possibly by a proxy with a lower limit.
 * - `failed`: anything else, including a dropped connection.
 */
export type UploadFailureReason = "tooLarge" | "rejectedTooLarge" | "failed";

export type UploadFailure = { name: string; reason: UploadFailureReason };

export type UploadBatchResult<E> = {
  uploaded: number;
  /** The item as returned by the last successful upload. */
  entity: E | null;
  failures: UploadFailure[];
};

export type UploadBatchOptions<E> = {
  send: (file: File, type: AttachmentTypes) => Promise<{ data: E; error: boolean; status: number }>;
  maxUploadMB?: number | null;
  onProgress?: (current: number, total: number) => void;
};

/** Uploads files one at a time under one category, carrying on past failures. */
export async function uploadBatch<E>(
  files: File[],
  category: AttachmentTypes,
  { send, maxUploadMB, onProgress }: UploadBatchOptions<E>
): Promise<UploadBatchResult<E>> {
  const result: UploadBatchResult<E> = { uploaded: 0, entity: null, failures: [] };

  for (const [index, file] of files.entries()) {
    onProgress?.(index + 1, files.length);

    if (exceedsUploadLimit(file.size, maxUploadMB)) {
      result.failures.push({ name: file.name, reason: "tooLarge" });
      continue;
    }

    try {
      const { data, error, status } = await send(file, categoryFor(file, category));
      if (error) {
        result.failures.push({ name: file.name, reason: status === 413 ? "rejectedTooLarge" : "failed" });
        continue;
      }
      result.uploaded++;
      result.entity = data;
    } catch {
      // fetch rejects when the server drops the connection on an oversized body.
      result.failures.push({ name: file.name, reason: "failed" });
    }
  }

  return result;
}
