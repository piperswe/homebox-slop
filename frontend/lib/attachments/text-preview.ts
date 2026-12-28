const PREVIEW_BYTES = 256 * 1024;

export async function readTextPreview(body: ReadableStream<Uint8Array>) {
  const reader = body.getReader();
  const bytes = new Uint8Array(PREVIEW_BYTES);
  let length = 0;
  let truncated = false;

  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;

      const remaining = bytes.length - length;
      const chunk = value.subarray(0, remaining);
      bytes.set(chunk, length);
      length += chunk.length;
      if (value.length > remaining) {
        truncated = true;
        await reader.cancel();
        break;
      }
    }
  } finally {
    reader.releaseLock();
  }

  let encoding = "utf-8";
  if (bytes[0] === 0xff && bytes[1] === 0xfe) encoding = "utf-16le";
  if (bytes[0] === 0xfe && bytes[1] === 0xff) encoding = "utf-16be";
  // Don't emit a replacement character for a character cut off by the preview limit.
  const text = new TextDecoder(encoding).decode(bytes.subarray(0, length), { stream: truncated });
  return { text, truncated };
}
