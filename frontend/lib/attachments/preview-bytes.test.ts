import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { hashAttachment, readAttachment, readAttachmentRange } from "./preview-bytes";

const headers = { "Content-Disposition": "attachment; filename=test", "X-Content-Type-Options": "nosniff" };
const url = "/api/v1/entities/id/attachments/attachment";
const signal = new AbortController().signal;

beforeEach(() => {
  vi.stubGlobal("window", { location: { href: "http://localhost/home", origin: "http://localhost" } });
});
afterEach(() => vi.unstubAllGlobals());

test("validates exact range bounds and uses the same origin without following redirects", async () => {
  const request = vi.fn().mockResolvedValue(
    new Response("def", {
      status: 206,
      headers: { ...headers, "Content-Range": "bytes 3-5/6" },
    })
  );
  vi.stubGlobal("fetch", request);
  const result = await readAttachmentRange(url, signal, 3);
  expect(result).toMatchObject({ total: 6, offset: 3 });
  expect(new TextDecoder().decode(result.bytes)).toBe("def");
  expect(request).toHaveBeenCalledWith(
    new URL(url, "http://localhost"),
    expect.objectContaining({
      redirect: "error",
      credentials: "same-origin",
      headers: { Range: "bytes=-3" },
    })
  );
});

test("rejects a forged or incomplete range and a cross-origin URL", async () => {
  const request = vi.fn().mockResolvedValue(
    new Response("ab", {
      status: 206,
      headers: { ...headers, "Content-Range": "bytes 1-2/6" },
    })
  );
  vi.stubGlobal("fetch", request);
  await expect(readAttachmentRange(url, signal, 3, 0)).rejects.toThrow("Invalid attachment byte range");
  await expect(readAttachment("http://outside.test/evil", signal, 10)).rejects.toThrow("Invalid attachment URL");
  expect(request).toHaveBeenCalledTimes(1);
});

test("bounds a server without range support and cancels the rest of the response", async () => {
  const cancel = vi.fn();
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(new Uint8Array(1000).fill(42));
    },
    cancel,
  });
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue(
      new Response(stream, {
        headers: { ...headers, "Content-Length": "1000" },
      })
    )
  );
  expect(await readAttachmentRange(url, signal, 32, 0)).toMatchObject({
    bytes: new Uint8Array(32).fill(42),
    total: 1000,
    offset: 0,
  });
  expect(cancel).toHaveBeenCalledOnce();
});

test("hashes the complete validated attachment and rejects a sign-in page", async () => {
  const progress = vi.fn();
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(new Response("abc", { headers: { ...headers, "Content-Length": "3" } }))
    .mockResolvedValueOnce(new Response("<html>Sign in</html>", { headers: { "Content-Type": "text/html" } }));
  vi.stubGlobal("fetch", fetch);
  expect(await hashAttachment(url, signal, progress)).toBe(
    "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
  );
  expect(progress).toHaveBeenCalledWith(3, 3);
  await expect(readAttachment(url, signal, 400)).rejects.toThrow("Attachment response unavailable");
});
