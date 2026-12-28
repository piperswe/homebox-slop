import { describe, expect, it } from "vitest";
import { dataURLtoFile } from "./photo-uploader";

describe("dataURLtoFile", () => {
  it("decodes a multi-megabyte base64 image", async () => {
    const file = dataURLtoFile("data:image/png;base64," + "AAEC".repeat(1 << 20), "photo.png");
    expect(file.name).toBe("photo.png");
    expect(file.type).toBe("image/png");
    expect(file.size).toBe(3 << 20);
    expect(new Uint8Array(await file.slice(-3).arrayBuffer())).toEqual(Uint8Array.of(0, 1, 2));
  });

  it("handles percent-escaped base64 padding", async () => {
    expect(await dataURLtoFile("data:image/png;base64,AA%3D%3D", "photo.png").arrayBuffer()).toEqual(
      Uint8Array.of(0).buffer
    );
  });

  it("preserves arbitrary escaped bytes, literal UTF-8, and commas", async () => {
    const data = new Uint8Array(await dataURLtoFile("data:image/svg+xml,é,%ff%00", "photo.svg").arrayBuffer());
    expect(data).toEqual(Uint8Array.of(0xc3, 0xa9, 0x2c, 0xff, 0x00));
    expect(() => dataURLtoFile("data:image/png,%f", "photo.png")).toThrow("Invalid data URL escape");
  });
});
