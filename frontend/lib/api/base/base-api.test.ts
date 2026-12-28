import { describe, expect, test, vi } from "vitest";
import { BaseAPI, hasKey, parseDate } from "./base-api";

describe("hasKey works as expected", () => {
  test("hasKey returns true if the key exists", () => {
    const obj = { createdAt: "2021-01-01" };
    expect(hasKey(obj, "createdAt")).toBe(true);
  });

  test("hasKey returns false if the key does not exist", () => {
    const obj = { createdAt: "2021-01-01" };
    expect(hasKey(obj, "updatedAt")).toBe(false);
  });
});

describe("parseDate should work as expected", () => {
  test("parseDate should set defaults", () => {
    const obj = { createdAt: "2021-01-01", updatedAt: "2021-01-01" };
    const result = parseDate(obj);
    expect(result.createdAt).toBeInstanceOf(Date);
    expect(result.updatedAt).toBeInstanceOf(Date);
  });

  test("parseDate should set passed in types", () => {
    const obj = { key1: "2021-01-01", key2: "2021-01-01" };
    const result = parseDate(obj, ["key1", "key2"]);
    expect(result.key1).toBeInstanceOf(Date);
    expect(result.key2).toBeInstanceOf(Date);
  });
});

test("date-only parsing is independent of month-end clock and time of day", () => {
  vi.useFakeTimers();
  try {
    vi.setSystemTime(new Date(2026, 0, 31, 18, 42, 55));
    const first = parseDate({ date: "2024-02-29" }, ["date"]).date as unknown as Date;
    vi.setSystemTime(new Date(2026, 7, 17, 7, 10, 42));
    const second = parseDate({ date: "2024-02-29" }, ["date"]).date as unknown as Date;
    expect(first).toEqual(new Date(2024, 1, 29));
    expect(second).toEqual(first);
    expect(first.getHours()).toBe(0);
  } finally {
    vi.useRealTimers();
  }
});

test("invalid dates remain invalid and timestamp instants are preserved", () => {
  const dates = parseDate({ date: "2025-02-29", createdAt: "2026-12-26T13:15:00-06:00", updatedAt: "" }, ["date"]);
  expect((dates.date as unknown as Date).getTime()).toBeNaN();
  expect(dates.createdAt).toEqual(new Date("2026-12-26T19:15:00Z"));
  expect(dates.updatedAt).toEqual(new Date("0001-01-01T00:00:00Z"));
});

test("drops requested properties independently of their value types", () => {
  class TestAPI extends BaseAPI {
    drop = this.dropFields;
  }
  const api = new TestAPI({} as ConstructorParameters<typeof BaseAPI>[0]);
  const source = { count: 3, updatedAt: new Date(), label: "kept" };
  expect(api.drop(source, ["count"])).toEqual({ label: "kept" });
  expect(source.count).toBe(3);
  expect(source.updatedAt).toBeInstanceOf(Date);
});
