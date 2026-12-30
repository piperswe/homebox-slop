import { expect, test } from "vitest";
import { oneOf, pageNumber, readQuery, recordId, searchText, writeQuery } from "./query-state";

const fields = {
  tab: oneOf(["expiring", "active"]),
  days: oneOf([90, 30]),
  q: searchText,
  place: recordId,
  page: pageNumber,
};

test("reads what an address says, and the initial value for all else", () => {
  expect(readQuery(fields, {})).toEqual({ tab: "expiring", days: 90, q: "", place: "", page: 1 });
  expect(readQuery(fields, { tab: "active", days: "30", q: "a b", place: "id", page: "12" })).toEqual({
    tab: "active",
    days: 30,
    q: "a b",
    place: "id",
    page: 12,
  });
  for (const page of ["0", "-1", "1.5", "x", "", "1e3", "9999999", null]) {
    expect(readQuery(fields, { page, tab: "nonsense", days: "45" })).toMatchObject({
      page: 1,
      tab: "expiring",
      days: 90,
    });
  }
  expect(readQuery(fields, { tab: ["active", "expiring"] }).tab).toBe("active");
});

test("writes only what differs from the initial values, next to the rest of the address", () => {
  const values = readQuery(fields, {});
  expect(writeQuery(fields, values, { page: "3", other: "x" })).toEqual({ other: "x" });
  expect(writeQuery(fields, { ...values, days: 30, page: 2, q: "tv" }, { other: "x" })).toEqual({
    other: "x",
    days: "30",
    page: "2",
    q: "tv",
  });
});
