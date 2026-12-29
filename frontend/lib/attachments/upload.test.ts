import { describe, expect, test } from "vitest";
import { AttachmentTypes } from "../api/types/non-generated";
import { AUTOMATIC_CATEGORY, linkCategory, uploadBatch, uploadCategory, withAdded } from "./upload";

const file = (name: string, type: string, size = 4) => new File([new Uint8Array(size)], name, { type });
const item = (name: string) => ({ id: name, attachments: [] });
const uploadId = "9bdfff07-cc23-4bbf-b0f6-0b6a2d678879";
const otherId = "600f0222-26f5-4009-a3b5-d05e222ccd2e";
const reply = (id: string | null) =>
  new Response(null, { status: 201, headers: id === null ? {} : { "X-Homebox-Attachment-ID": id } });

describe("uploadBatch", () => {
  test("uploads every file in order, filing each under the chosen category", async () => {
    const sent: [string, AttachmentTypes][] = [];
    const progress: string[] = [];
    const stored: string[] = [];

    const result = await uploadBatch(
      [file("a.jpg", "image/jpeg"), file("b.pdf", "application/pdf")],
      AttachmentTypes.Photo,
      {
        send: async (f, type) => {
          sent.push([f.name, type]);
          const attachments = [
            { id: uploadId, createdAt: "2026-01-01T00:00:00Z" },
            { id: otherId, createdAt: "2026-02-01T00:00:00Z" },
          ];
          if (f.name === "b.pdf") attachments.reverse();
          return { data: { id: f.name, attachments }, error: false, status: 201, response: reply(uploadId) };
        },
        onProgress: (current, total) => progress.push(`${current}/${total}`),
        onStored: (data, id) => stored.push(`${data.id}:${id}`),
      }
    );

    expect(sent).toEqual([
      ["a.jpg", AttachmentTypes.Photo],
      ["b.pdf", AttachmentTypes.Attachment],
    ]);
    expect(progress).toEqual(["1/2", "2/2"]);
    expect(stored).toEqual([`a.jpg:${uploadId}`, `b.pdf:${uploadId}`]);
    expect(result).toEqual({ uploaded: 2, failures: [], needsRefresh: false });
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
      needsRefresh: true,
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

    expect(result).toEqual({ uploaded: 0, failures: [{ name: "a.mp4", reason: "failed" }], needsRefresh: false });
  });

  test.each([null, "", "invalid", "00000000-0000-0000-0000-000000000000", otherId])(
    "requests a fresh snapshot for an upload with unusable header %s",
    async id => {
      const stored: string[] = [];
      const result = await uploadBatch([file("new.pdf", "application/pdf")], AttachmentTypes.Attachment, {
        send: async () => ({
          data: { id: "item", attachments: [{ id: uploadId }] },
          error: false,
          status: 201,
          response: reply(id),
        }),
        onStored: (_, attachmentId) => stored.push(attachmentId),
      });

      expect(stored).toEqual([]);
      expect(result).toEqual({ uploaded: 1, failures: [], needsRefresh: true });
    }
  );
});

test("withAdded appends only what is new and restores nothing else", () => {
  expect(withAdded([{ id: "a" }, { id: "b" }], [{ id: "b" }, { id: "c" }])).toEqual([
    { id: "a" },
    { id: "b" },
    { id: "c" },
  ]);
});

describe("category choices", () => {
  const files = [
    file("a.jpg", "image/jpeg"),
    file("scan.HEIC", ""),
    file("clip.mov", "video/quicktime"),
    file("manual.pdf", "application/pdf"),
  ];
  async function filed(choice: string) {
    const { type, customCategoryId } = uploadCategory(choice);
    const types: AttachmentTypes[] = [];
    await uploadBatch(files, type, {
      send: async (_, category) => {
        types.push(category);
        return { data: null, error: true, status: 500 };
      },
    });
    return { types, customCategoryId };
  }
  const { Photo, Video, Attachment, Receipt } = AttachmentTypes;

  test("without a choice every file is filed by its own kind", async () => {
    expect(await filed(AUTOMATIC_CATEGORY)).toEqual({ types: [Photo, Photo, Video, Attachment] });
  });
  test("an explicit choice applies to the whole batch, except that only images can be photos", async () => {
    expect((await filed(Receipt)).types).toEqual([Receipt, Receipt, Receipt, Receipt]);
    expect((await filed(Attachment)).types).toEqual([Attachment, Attachment, Attachment, Attachment]);
    expect((await filed(Photo)).types).toEqual([Photo, Photo, Video, Attachment]);
  });
  test("a custom category goes along as such", async () => {
    expect(await filed(uploadId)).toEqual({
      types: [Attachment, Attachment, Attachment, Attachment],
      customCategoryId: uploadId,
    });
  });
  test("a link without a choice is a plain attachment", () => {
    expect(linkCategory(AUTOMATIC_CATEGORY)).toEqual({ type: Attachment });
    expect(linkCategory(Receipt)).toEqual({ type: Receipt });
    expect(linkCategory(uploadId)).toEqual({ type: Attachment, customCategoryId: uploadId });
  });
});
