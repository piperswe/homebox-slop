import { expect, test } from "vitest";
import { AttachmentTypes } from "../api/types/non-generated";
import type { ItemAttachment } from "../api/types/data-contracts";
import { groupAttachments } from "./groups";

const attachment = (type: string, mimeType = "application/pdf") =>
  ({ id: type, type, mimeType, title: type, path: type }) as ItemAttachment;

test("groups every public non-photo category separately, excluding thumbnails", () => {
  const types = Object.values(AttachmentTypes).filter(type => type !== AttachmentTypes.Photo);
  const groups = groupAttachments([
    ...types.map(type => attachment(type)),
    attachment("photo", "image/png"),
    attachment("thumbnail"),
  ]);
  expect(groups.map(group => group.type).sort()).toEqual(types.sort());
  expect(groups.every(group => group.attachments.length === 1)).toBe(true);
});

test("keeps old videos and unknown categories visible without treating them as photos", () => {
  const legacyVideo = attachment("photo", "video/mp4");
  const unknown = attachment("future_type");
  const groups = groupAttachments([legacyVideo, unknown]);
  expect(groups).toMatchObject([{ type: AttachmentTypes.Attachment, attachments: [legacyVideo, unknown] }]);
});

test("lists text categorized as a photo while leaving SVG photos in the gallery", () => {
  const text = { ...attachment("photo", "text/plain; charset=utf-8"), id: "text", title: "workshop.txt" };
  const svg = { ...attachment("photo", "text/plain; charset=utf-8"), id: "svg", title: "logo.SVG" };
  expect(groupAttachments([text, svg])).toEqual([
    { type: AttachmentTypes.Attachment, label: "items.attachments", attachments: [text] },
  ]);
});
