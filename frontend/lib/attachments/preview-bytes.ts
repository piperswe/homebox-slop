import { sha256 } from "@noble/hashes/sha2.js";
import { bytesToHex } from "@noble/hashes/utils.js";

export const ATTACHMENT_HEAD_BYTES = 64 * 1024;
export const ATTACHMENT_TAIL_BYTES = 65_557;

function sizeOf(value: string | null) {
  if (!value || !/^\d+$/.test(value)) return undefined;
  const size = Number(value);
  return Number.isSafeInteger(size) ? size : undefined;
}

async function fetchOriginal(source: string, signal: AbortSignal, range?: string) {
  const url = new URL(source, window.location.href);
  if (url.origin !== window.location.origin || !/^https?:$/.test(url.protocol))
    throw new Error("Invalid attachment URL");
  let response = await fetch(url, {
    signal,
    credentials: "same-origin",
    redirect: "error",
    cache: "no-store",
    headers: range ? { Range: range } : undefined,
  });
  if (response.status === 416 && range === `bytes=0-${ATTACHMENT_HEAD_BYTES - 1}`) {
    await response.body?.cancel();
    response = await fetch(url, { signal, credentials: "same-origin", redirect: "error", cache: "no-store" });
  }
  const disposition = response.headers.get("Content-Disposition");
  if (
    ![200, 206].includes(response.status) ||
    !/^(attachment|inline);/i.test(disposition ?? "") ||
    response.headers.get("X-Content-Type-Options") !== "nosniff" ||
    !response.body
  ) {
    await response.body?.cancel();
    throw new Error("Attachment response unavailable");
  }
  return { response, body: response.body };
}

async function readBounded(body: ReadableStream<Uint8Array>, max: number) {
  const reader = body.getReader();
  const chunks = [];
  let size = 0;
  try {
    while (size < max) {
      const { done, value } = await reader.read();
      if (done) break;
      const chunk = value.subarray(0, max - size);
      chunks.push(chunk);
      size += chunk.byteLength;
    }
  } finally {
    await reader.cancel();
    reader.releaseLock();
  }
  const buffer = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) {
    buffer.set(chunk, offset);
    offset += chunk.length;
  }
  return buffer;
}

/** Request either an explicit bounded range, or a suffix up to the given size. */
export async function readAttachmentRange(source: string, signal: AbortSignal, length: number, start?: number) {
  const range = start === undefined ? `bytes=-${length}` : `bytes=${start}-${start + length - 1}`;
  const { response, body } = await fetchOriginal(source, signal, range);
  const mimeType = response.headers.get("Content-Type") ?? "";
  if (response.status === 200) {
    const total = sizeOf(response.headers.get("Content-Length"));
    const prefix = await readBounded(body, length);
    return { bytes: start === 0 ? prefix : new Uint8Array(), offset: 0, total, mimeType };
  }
  const match = /^bytes (\d+)-(\d+)\/(\d+)$/.exec(response.headers.get("Content-Range") ?? "");
  const offset = sizeOf(match?.[1] ?? null);
  const last = sizeOf(match?.[2] ?? null);
  const total = sizeOf(match?.[3] ?? null);
  if (
    offset === undefined ||
    last === undefined ||
    total === undefined ||
    last >= total ||
    offset !== (start ?? Math.max(0, total - length)) ||
    last !== (start === undefined ? total - 1 : Math.min(total - 1, start + length - 1)) ||
    last < offset
  ) {
    await body.cancel();
    throw new Error("Invalid attachment byte range");
  }
  const bytes = await readBounded(body, length + 1);
  if (bytes.length !== last - offset + 1) throw new Error("Incomplete attachment byte range");
  return { bytes, offset, total, mimeType };
}

export async function readAttachment(source: string, signal: AbortSignal, limit: number) {
  const { response, body } = await fetchOriginal(source, signal);
  const size = sizeOf(response.headers.get("Content-Length"));
  if (response.status !== 200 || (size !== undefined && size > limit)) {
    await body.cancel();
    throw new Error("Attachment exceeds the preview limit");
  }
  const bytes = await readBounded(body, limit + 1);
  if (bytes.length > limit || (size !== undefined && bytes.length !== size)) {
    throw new Error("Incomplete or oversized attachment");
  }
  return bytes;
}

export async function hashAttachment(
  source: string,
  signal: AbortSignal,
  progress: (read: number, total?: number) => void
) {
  const { response, body } = await fetchOriginal(source, signal);
  if (response.status !== 200) {
    await body.cancel();
    throw new Error("Whole attachment is unavailable");
  }
  const expected = sizeOf(response.headers.get("Content-Length"));
  const hash = sha256.create();
  const reader = body.getReader();
  let read = 0;
  let reported = 0;
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;
      hash.update(value);
      read += value.byteLength;
      if (read - reported >= 1024 * 1024) {
        progress(read, expected);
        reported = read;
      }
    }
    if (expected !== undefined && read !== expected) throw new Error("Incomplete attachment");
    signal.throwIfAborted();
    progress(read, expected);
    return bytesToHex(hash.digest());
  } finally {
    reader.releaseLock();
    hash.destroy();
  }
}
