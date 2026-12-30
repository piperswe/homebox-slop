import { afterEach, describe, expect, it, vi } from "vitest";
import {
  createLabelPreview,
  labelCopyCount,
  labelSheetInfo,
  labelSkipCount,
  latestLabelRequest,
  packedPageCapacity,
  printLabelInBrowser,
} from "./label-printing";

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const sheet = {
  columns: 2,
  rows: 3,
  gutterH: 2,
  gutterV: 2,
  marginLeft: 5,
  marginTop: 5,
  pageWidth: 210,
  pageHeight: 297,
};
const blob = new Blob(["label"]);

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: Error) => void;
  const promise = new Promise<T>((done, fail) => {
    resolve = done;
    reject = fail;
  });
  return { promise, resolve, reject };
}

describe("label sheet and copy options", () => {
  it("uses a custom sheet with or without a preset", () => {
    expect(labelSheetInfo({ sheetLayout: sheet }, null)).toEqual({ isSheet: true, perSheet: 6 });
    expect(labelSheetInfo({ sheetLayout: sheet }, { kind: "sheet", perSheet: 30 })).toEqual({
      isSheet: true,
      perSheet: 6,
    });
    expect(labelSheetInfo({ sheetLayout: null }, { kind: "sheet", perSheet: 30 })).toEqual({
      isSheet: true,
      perSheet: 30,
    });
    expect(labelSheetInfo({ sheetLayout: null }, { kind: "continuous" })).toEqual({ isSheet: false, perSheet: 0 });
  });

  it("normalizes copies and skip count to valid integers", () => {
    expect(labelCopyCount(1.5)).toBe(1);
    expect(Array(labelCopyCount(2)).fill("id")).toEqual(["id", "id"]);
    expect(labelCopyCount(NaN)).toBe(1);
    expect(labelCopyCount(1000)).toBe(100);
    expect(labelSkipCount(29, 6)).toBe(5);
    expect(labelSkipCount(3.5, 6)).toBe(3);
    expect(labelSkipCount(5, 0)).toBe(0);
  });
});

describe("packedPageCapacity", () => {
  // The same numbers as TestPackedPageCapacity in backend/pkgs/labelmaker/pdf_renderer_test.go.
  it.each([
    [66.7, 25.4, 0, 0, "Letter", 16],
    [66.7, 25.4, 0, 25, "Letter", 14],
    [66.7, 25.4, 0, 0, "A4", 18],
    [62, 29, -5, 0, "Letter", 21],
    [250, 300, 0, 0, "Letter", 1],
  ] as const)("%f × %f mm, moved by %f and %f mm, on %s: %i", (width, height, offsetX, offsetY, page, capacity) => {
    expect(packedPageCapacity({ width, height, offsetX, offsetY }, page)).toBe(capacity);
  });
});

describe("latest label requests", () => {
  it("invalidates older searches before the next debounce runs", () => {
    const latest = latestLabelRequest();
    const old = latest.start();
    latest.invalidate();
    expect(latest.isCurrent(old)).toBe(false);
    const next = latest.start();
    expect(latest.isCurrent(next)).toBe(true);
    expect(latest.isCurrent(old)).toBe(false);
  });

  it("never creates a stale URL or overwrites the newer preview", async () => {
    const create = vi.spyOn(URL, "createObjectURL").mockReturnValueOnce("blob:latest");
    const revoke = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    const preview = createLabelPreview();
    const first = deferred<Blob>();
    const second = deferred<Blob>();
    const old = preview.update(() => first.promise);
    const latest = preview.update(() => second.promise);
    second.resolve(blob);
    await latest;
    first.resolve(blob);
    await old;
    expect(create).toHaveBeenCalledTimes(1);
    expect(preview.url.value).toBe("blob:latest");
    expect(preview.loading.value).toBe(false);
    preview.clear();
    expect(revoke).toHaveBeenCalledExactlyOnceWith("blob:latest");
  });

  it("clears an in-flight preview on disposal and never revokes a fallback URL", async () => {
    const create = vi.spyOn(URL, "createObjectURL");
    const revoke = vi.spyOn(URL, "revokeObjectURL");
    const preview = createLabelPreview();
    const pending = deferred<Blob>();
    const request = preview.update(() => pending.promise);
    preview.clear();
    pending.resolve(blob);
    await request;
    expect(create).not.toHaveBeenCalled();
    expect(preview.url.value).toBeNull();
    await preview.update(
      () => Promise.reject(new Error("offline")),
      () => "/api/preview"
    );
    expect(preview.url.value).toBe("/api/preview");
    preview.clear();
    expect(revoke).not.toHaveBeenCalled();
  });

  it("ignores an obsolete failure while the current render is pending", async () => {
    const preview = createLabelPreview();
    const first = deferred<Blob>();
    const second = deferred<Blob>();
    const old = preview.update(() => first.promise);
    const latest = preview.update(() => second.promise);
    first.reject(new Error("old"));
    await old;
    expect(preview.loading.value).toBe(true);
    expect(preview.error.value).toBe(false);
    second.reject(new Error("new"));
    await latest;
    expect(preview.error.value).toBe(true);
  });
});

describe("browser label printing", () => {
  it("reports a blocked popup without rendering or allocating a URL", async () => {
    vi.stubGlobal("window", { open: vi.fn().mockReturnValue(null) });
    const load = vi.fn();
    const create = vi.spyOn(URL, "createObjectURL");
    expect(await printLabelInBrowser(load)).toBe(false);
    expect(load).not.toHaveBeenCalled();
    expect(create).not.toHaveBeenCalled();
  });

  it("opens synchronously, reports the opened document, and cleans up on close", async () => {
    vi.useFakeTimers();
    const popup = {
      closed: false,
      location: { href: "about:blank", replace: vi.fn() },
      print: vi.fn(),
      close: vi.fn(),
      addEventListener: vi.fn(),
      onload: undefined as (() => void) | undefined,
    };
    const open = vi.fn().mockReturnValue(popup);
    vi.stubGlobal("window", { open });
    const create = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:print");
    const revoke = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
    const pending = deferred<Blob>();
    const printing = printLabelInBrowser(() => pending.promise);
    expect(open).toHaveBeenCalledExactlyOnceWith("", "_blank");
    expect(create).not.toHaveBeenCalled();
    pending.resolve(blob);
    expect(await printing).toBe(true);
    expect(popup.location.replace).toHaveBeenCalledExactlyOnceWith("blob:print");
    popup.onload?.();
    expect(popup.print).not.toHaveBeenCalled();
    popup.location.href = "blob:print";
    popup.onload?.();
    expect(popup.print).toHaveBeenCalledTimes(1);
    popup.closed = true;
    vi.advanceTimersByTime(500);
    expect(revoke).toHaveBeenCalledExactlyOnceWith("blob:print");
  });

  describe("when the page is left", () => {
    function printer() {
      vi.useFakeTimers();
      const popup = {
        closed: false,
        location: { href: "about:blank", replace: vi.fn() },
        print: vi.fn(),
        close: vi.fn(() => void (popup.closed = true)),
        addEventListener: vi.fn(),
        onload: undefined as (() => void) | undefined,
      };
      vi.stubGlobal("window", { open: () => popup });
      vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:print");
      const revoke = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
      return { popup, revoke, leaving: new AbortController() };
    }

    it("closes the empty window, and labels that arrive later are not shown", async () => {
      const { popup, leaving } = printer();
      const pending = deferred<Blob>();
      const printing = printLabelInBrowser(() => pending.promise, leaving.signal);
      leaving.abort();
      expect(popup.close).toHaveBeenCalledTimes(1);
      pending.resolve(blob);
      await expect(printing).rejects.toThrow(/aborted/);
      expect(popup.location.replace).not.toHaveBeenCalled();
    });

    it("does not print labels that have not been shown yet", async () => {
      const { popup, revoke, leaving } = printer();
      await printLabelInBrowser(async () => blob, leaving.signal);
      leaving.abort();
      expect(popup.close).toHaveBeenCalledTimes(1);
      expect(revoke).toHaveBeenCalledExactlyOnceWith("blob:print");
      popup.location.href = "blob:print";
      popup.onload?.();
      expect(popup.print).not.toHaveBeenCalled();
    });

    it("leaves a window alone that shows its labels", async () => {
      const { popup, leaving } = printer();
      await printLabelInBrowser(async () => blob, leaving.signal);
      popup.location.href = "blob:print";
      popup.onload?.();
      leaving.abort();
      expect(popup.print).toHaveBeenCalledTimes(1);
      expect(popup.close).not.toHaveBeenCalled();
    });

    it("leaves a window alone whose viewer never said that it has loaded", async () => {
      const { popup, leaving } = printer();
      await printLabelInBrowser(async () => blob, leaving.signal);
      vi.advanceTimersByTime(10_000);
      leaving.abort();
      expect(popup.close).not.toHaveBeenCalled();
    });
  });
});
