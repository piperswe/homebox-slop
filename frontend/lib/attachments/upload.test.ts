import { describe, expect, test } from "vitest";
import { AttachmentTypes } from "../api/types/non-generated";
import { uploadBatch } from "./upload";

const file = (name: string, type: string, size = 4) => new File([new Uint8Array(size)], name, { type });
const item = (name: string) => ({ id: name, attachments: [] });

describe("uploadBatch", () => {
  test("uploads every file in order, filing each under the chosen category", async () => {
    const sent: [string, AttachmentTypes][] = [];
    const progress: string[] = [];

    const result = await uploadBatch(
      [file("a.jpg", "image/jpeg"), file("b.pdf", "application/pdf")],
      AttachmentTypes.Photo,
      {
        send: async (f, type) => {
          sent.push([f.name, type]);
          return { data: item(f.name), error: false, status: 201 };
        },
        onProgress: (current, total) => progress.push(`${current}/${total}`),
      }
    );

    expect(sent).toEqual([
      ["a.jpg", AttachmentTypes.Photo],
      ["b.pdf", AttachmentTypes.Attachment],
    ]);
    expect(progress).toEqual(["1/2", "2/2"]);
    expect(result).toEqual({ uploaded: 2, entity: item("b.pdf"), failures: [] });
  });

  test("carries on past failures and says why each happened", async () => {
    const sent: string[] = [];

    const result = await uploadBatch(
      [
        file("big.mp4", "video/mp4", 2 * 1024 * 1024 + 1),
        file("proxy.mp4", "video/mp4"),
        file("dropped.mp4", "video/mp4"),
        file("broken.mp4", "video/mp4"),
        file("ok.mp4", "video/mp4"),
      ],
      AttachmentTypes.Attachment,
      {
        maxUploadMB: 1,
        send: async f => {
          sent.push(f.name);
          if (f.name === "dropped.mp4") {
            throw new TypeError("Failed to fetch");
          }
          const status = f.name === "proxy.mp4" ? 413 : f.name === "broken.mp4" ? 500 : 201;
          return { data: item(f.name), error: status !== 201, status };
        },
      }
    );

    expect(sent).toEqual(["proxy.mp4", "dropped.mp4", "broken.mp4", "ok.mp4"]);
    expect(result).toEqual({
      uploaded: 1,
      entity: item("ok.mp4"),
      failures: [
        { name: "big.mp4", reason: "tooLarge" },
        { name: "proxy.mp4", reason: "rejectedTooLarge" },
        { name: "dropped.mp4", reason: "failed" },
        { name: "broken.mp4", reason: "failed" },
      ],
    });
  });

  // A proxy's sign-in page, or a body cut short, still says 200.
  test.each([null, {}, new ReadableStream()])("does not count a success without the item: %o", async data => {
    const result = await uploadBatch<unknown>([file("a.mp4", "video/mp4")], AttachmentTypes.Attachment, {
      send: async () => ({ data, error: false, status: 200 }),
    });

    expect(result).toEqual({ uploaded: 0, entity: null, failures: [{ name: "a.mp4", reason: "failed" }] });
  });
});
