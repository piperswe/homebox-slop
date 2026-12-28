import { describe, expect, test } from "vitest";
import { AttachmentTypes } from "../api/types/non-generated";
import {
  categoryFor,
  exceedsUploadLimit,
  formatDuration,
  isExternalURLAttachment,
  isTextAttachment,
  isVideoAttachment,
  isVideoFile,
  isVideoTooLong,
} from "./media";

describe("isTextAttachment", () => {
  test.each([
    [{ mimeType: "text/plain", title: "notes" }, true],
    [{ mimeType: " TEXT/PLAIN ; charset=utf-16le", title: "notes.txt" }, true],
    [{ mimeType: "application/octet-stream", title: "NOTES.TXT" }, true],
    [{ title: "notes.txt" }, true],
    [{ mimeType: "text/html; charset=utf-8", title: "snippet.txt" }, true],
    [{ mimeType: "text/xml", title: "snippet.txt" }, true],
    [{ mimeType: "text/html", title: "page.html" }, false],
    [{ mimeType: "text/plain; charset=utf-8", title: "logo.SVG" }, false],
    [{ mimeType: "application/pdf", title: "manual.txt" }, false],
    [{ mimeType: "image/png", title: "photo.txt" }, false],
    [{ mimeType: "video/mp4", title: "clip.txt" }, false],
    [{ mimeType: "application/octet-stream", title: "data.bin" }, false],
    [{ mimeType: "link/url", title: "notes.txt" }, false],
    [{ mimeType: "text/plain", path: "https://example.test/notes.txt" }, false],
  ])("%o -> %s", (attachment, expected) => {
    expect(isTextAttachment(attachment)).toBe(expected);
  });
});

describe("isVideoAttachment", () => {
  test.each([
    [{ mimeType: "video/mp4", title: "clip" }, true],
    [{ mimeType: "video/quicktime", title: "IMG_1.MOV" }, true],
    [{ mimeType: "application/octet-stream", title: "IMG_1.MOV" }, true],
    [{ title: "clip.webm" }, true],
    [{ mimeType: "application/ogg", title: "clip.ogv" }, true],
    [{ mimeType: "application/ogg", title: "song.ogg" }, false],
    [{ mimeType: "application/pdf", title: "manual.mp4" }, false],
    [{ mimeType: "application/octet-stream", title: "data.bin" }, false],
    [{ mimeType: "link/url", title: "clip.mp4", path: "https://example.com/clip.mp4" }, false],
    [{ mimeType: "video/mp4", title: "clip.mp4", path: "http://example.com/clip.mp4" }, false],
  ])("%o -> %s", (attachment, expected) => {
    expect(isVideoAttachment(attachment)).toBe(expected);
  });
});

test("isVideoFile falls back to the extension when the browser gives no type", () => {
  expect(isVideoFile({ name: "a.3gp", type: "" })).toBe(true);
  expect(isVideoFile({ name: "a", type: "video/mp4" })).toBe(true);
  expect(isVideoFile({ name: "a.MOV", type: "application/octet-stream" })).toBe(true);
  expect(isVideoFile({ name: "a.3gp", type: "application/octet-stream" })).toBe(true);
  expect(isVideoFile({ name: "a.bin", type: "application/octet-stream" })).toBe(false);
  expect(isVideoFile({ name: "a.mp4", type: "text/plain" })).toBe(false);
});

test("categoryFor keeps only images as photos", () => {
  const image = { name: "a.heic", type: "" };
  const video = { name: "a.mp4", type: "video/mp4" };
  expect(categoryFor(image, AttachmentTypes.Photo)).toBe(AttachmentTypes.Photo);
  expect(categoryFor(video, AttachmentTypes.Photo)).toBe(AttachmentTypes.Video);
  expect(categoryFor(video, AttachmentTypes.Warranty)).toBe(AttachmentTypes.Warranty);
  expect(categoryFor(image, AttachmentTypes.Receipt)).toBe(AttachmentTypes.Receipt);
});

test("isVideoTooLong allows a little over five minutes and unknown lengths", () => {
  expect(isVideoTooLong(300.8)).toBe(false);
  expect(isVideoTooLong(302)).toBe(true);
  expect(isVideoTooLong(Infinity)).toBe(false);
  expect(isVideoTooLong(NaN)).toBe(false);
});

test("exceedsUploadLimit never refuses what the server might accept", () => {
  const mib = 1024 * 1024;
  expect(exceedsUploadLimit(11 * mib, 10)).toBe(false);
  expect(exceedsUploadLimit(11 * mib + 1, 10)).toBe(true);
  expect(exceedsUploadLimit(500 * mib, null)).toBe(false);
  expect(exceedsUploadLimit(500 * mib, undefined)).toBe(false);
});

test("formatDuration", () => {
  expect(formatDuration(0)).toBe("0:00");
  expect(formatDuration(65.4)).toBe("1:05");
  expect(formatDuration(300)).toBe("5:00");
});

test("classifies external attachment references like the storage API", () => {
  expect(isExternalURLAttachment({ mimeType: " LINK/URL ; charset=utf-8" })).toBe(true);
  expect(isExternalURLAttachment({ path: "https://example.test/receipt.pdf" })).toBe(true);
  expect(isExternalURLAttachment({ mimeType: "text/uri-list", path: "collection/documents/local.txt" })).toBe(false);
  expect(isExternalURLAttachment({ mimeType: "application/pdf", path: "collection/documents/file.pdf" })).toBe(false);
  expect(isExternalURLAttachment({})).toBe(false);
});
