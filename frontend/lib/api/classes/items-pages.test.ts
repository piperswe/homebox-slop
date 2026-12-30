import { expect, it, vi } from "vitest";
import { ItemsApi } from "./items";
import { Requests } from "../../requests";

it("collects every page and computes the exact owned value across pages", async () => {
  const pages = [
    [
      { id: "a", purchasePrice: 1e16 },
      { id: "b", estimatedMarketValue: 1, purchasePrice: 4 },
    ],
    [
      { id: "c", purchasePrice: -1e16 },
      { id: "d", purchasePrice: 11, dispositionRecorded: true },
      { id: "e", purchasePrice: 13, soldDate: "2025-01-01" },
      { id: "f", purchasePrice: 16, entityType: { isLocation: true } },
    ],
  ];
  const api = new ItemsApi(new Requests(""), "");
  const load = vi.fn(async (page: number) => ({
    data: { items: pages[page - 1]!, total: 6, totalPrice: 1e16, page, pageSize: 500 },
  }));
  const result = await api.collectPages(load as unknown as () => ReturnType<typeof api.getAll>);
  expect(result.data.items).toHaveLength(6);
  expect(result.data.totalPrice).toBe(1);
  expect(load).toHaveBeenCalledTimes(2);
});

it("knows the total when any page has a known value, also when that is 0", async () => {
  const api = new ItemsApi(new Requests(""), "");
  const total = async (...known: boolean[]) => {
    const load = async (page: number) => ({
      data: {
        items: [{ id: String(page), purchasePrice: 0 }],
        total: known.length,
        totalPrice: 0,
        totalPriceKnown: known[page - 1],
      },
    });
    const { data } = await api.collectPages(load as unknown as () => ReturnType<typeof api.getAll>);
    return [data.totalPrice, data.totalPriceKnown];
  };
  expect(await total(false, false, true)).toEqual([0, true]);
  expect(await total(true, false)).toEqual([0, true]);
  expect(await total(false, false)).toEqual([0, false]);
});

it("rejects duplicates across pages", async () => {
  const api = new ItemsApi(new Requests(""), "");
  const load = async () => ({ data: { items: [{ id: "same" }], total: 2 } });
  await expect(api.collectPages(load as unknown as () => ReturnType<typeof api.getAll>)).rejects.toThrow("changed");
});
