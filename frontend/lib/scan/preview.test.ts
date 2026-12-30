import { expect, test, vi } from "vitest";
import { childPreview } from "./preview";

test.each([{ parentIds: ["room"] }, { parentItemIds: ["box"] }, { tags: ["label"] }])(
  "AR requests only three rows for %j",
  async filter => {
    const items = [{ id: "a" }, { id: "b" }, { id: "c" }];
    const getAll = vi.fn().mockResolvedValue({ data: { items, total: 2065 } });
    expect(await childPreview({ getAll }, filter)).toEqual({ childItems: items, totalItems: 2065 });
    expect(getAll).toHaveBeenCalledExactlyOnceWith({ ...filter, page: 1, pageSize: 3 });
  }
);
test("AR distinguishes failed and empty reads", async () => {
  const getAll = vi
    .fn()
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce({ data: { items: [], total: 0 } });
  expect(await childPreview({ getAll }, { tags: ["label"] })).toBeNull();
  expect(await childPreview({ getAll }, { tags: ["label"] })).toEqual({ childItems: [], totalItems: 0 });
});
