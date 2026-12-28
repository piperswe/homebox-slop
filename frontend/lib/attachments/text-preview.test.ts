import { expect, test, vi } from "vitest";
import { readTextPreview } from "./text-preview";

const CAP = 256 * 1024;

function stream(...chunks: Uint8Array[]) {
  return new ReadableStream<Uint8Array>({
    start(controller) {
      for (const chunk of chunks) controller.enqueue(chunk);
      controller.close();
    },
  });
}

test.each([Uint8Array.of(0xff, 0xfe, 0xa9, 0x03), Uint8Array.of(0xfe, 0xff, 0x03, 0xa9)])(
  "decodes BOM-marked UTF-16 even when the BOM spans chunks",
  async bytes => {
    await expect(readTextPreview(stream(bytes.subarray(0, 1), bytes.subarray(1)))).resolves.toEqual({
      text: "Ω",
      truncated: false,
    });
  }
);

test("reads an empty file", async () => {
  await expect(readTextPreview(stream())).resolves.toEqual({ text: "", truncated: false });
});

test("a complete preview at exactly the cap is not truncated", async () => {
  const text = "a".repeat(CAP - 4) + "🙂";
  await expect(readTextPreview(stream(new TextEncoder().encode(text)))).resolves.toEqual({ text, truncated: false });
});

test("cancels an oversized response and omits a character split at the cap", async () => {
  const text = "a".repeat(CAP - 1);
  const bytes = new TextEncoder().encode(text + "🙂");
  const cancel = vi.fn();
  const result = await readTextPreview(
    new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(bytes.subarray(0, CAP));
        controller.enqueue(bytes.subarray(CAP));
      },
      cancel,
    })
  );
  expect(result).toEqual({ text, truncated: true });
  expect(cancel).toHaveBeenCalledOnce();
});
