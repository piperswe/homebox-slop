import { describe, expect, test } from "vitest";
import { isAssetId, isRecordId, recordFailure, RecordError } from "./record-state";

test.each([
  [{ status: 404 }, "missing"],
  [{ status: 0, networkError: true }, "failed"],
  [{ status: 401 }, "failed"],
  [{ status: 403 }, "failed"],
  [{ status: 500 }, "failed"],
  [{ status: 503 }, "failed"],
  [{ status: 200 }, "failed"],
  [null, "failed"],
])("a valid id answered with %o is %s", (response, expected) => {
  expect(recordFailure(response, true)).toBe(expected);
});

test("an id that cannot exist is missing, whatever the server says", () => {
  expect(recordFailure({ status: 400 }, false)).toBe("missing");
  expect(recordFailure({ status: 0, networkError: true }, false)).toBe("missing");
});

describe("ids", () => {
  test("records use UUIDs", () => {
    expect(isRecordId("0d562ec8-8e3f-4e96-9c97-62cf8ea9376c")).toBe(true);
    expect(isRecordId("0D562EC88E3F4E969C9762CF8EA9376C")).toBe(true);
    expect(isRecordId("not-a-real-id")).toBe(false);
    expect(isRecordId("000-001")).toBe(false);
  });

  test("assets use numbers, as ParseAssetID reads them", () => {
    for (const id of ["1", "000001", "000-001", "9223372036854775807"]) expect(isAssetId(id), id).toBe(true);
    for (const id of ["", "-1", "1-", "1-2-3", "abc", "12a", "9223372036854775808"]) {
      expect(isAssetId(id), id).toBe(false);
    }
  });
});

test("RecordError keeps the status and the network flag", () => {
  const error = new RecordError("Failed", { status: 404 });
  expect(error).toBeInstanceOf(Error);
  expect(recordFailure(error, true)).toBe("missing");
  expect(new RecordError("Failed", { networkError: true })).toMatchObject({ status: 0, networkError: true });
});
