import { describe, expect, test } from "vitest";
import {
  canonicalRecordId,
  createRefusalMemory,
  isAssetId,
  isLiveAnswer,
  isRecordId,
  isRefusal,
  recordFailure,
  RecordError,
} from "./record-state";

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
    expect(isRecordId("undefined")).toBe(false);
    // uuid.Parse wants every hyphen or none.
    expect(isRecordId("0d562ec88e3f-4e96-9c97-62cf8ea9376c")).toBe(false);
    expect(isRecordId("0d562ec8-8e3f4e969c9762cf8ea9376c")).toBe(false);
  });

  test("every accepted spelling of an ID is compared as the server writes it", () => {
    const id = "0d562ec8-8e3f-4e96-9c97-62cf8ea9376c";
    const bare = id.replaceAll("-", "");
    for (const spelling of [id, id.toUpperCase(), bare, bare.toUpperCase(), `{${id}}`, `urn:uuid:${id}`]) {
      expect(isRecordId(spelling), spelling).toBe(true);
      expect(canonicalRecordId(spelling)).toBe(id);
    }
    for (const wrong of [`{${bare}}`, `urn:uuid:${bare}`, `{${id}`]) expect(isRecordId(wrong), wrong).toBe(false);
    expect(canonicalRecordId("Undefined")).toBe("Undefined");
  });

  test("assets use numbers, as ParseAssetID reads them", () => {
    for (const id of ["1", "000001", "000-001", "9223372036854775807"]) expect(isAssetId(id), id).toBe(true);
    for (const id of ["", "-1", "1-", "1-2-3", "abc", "12a", "9223372036854775808"]) {
      expect(isAssetId(id), id).toBe(false);
    }
  });
});

test("only the server's own answer takes a shown record away", () => {
  for (const status of [401, 403, 404]) expect(isRefusal({ status }), String(status)).toBe(true);
  for (const status of [200, 400, 500, 503]) expect(isRefusal({ status }), String(status)).toBe(false);
  expect(isRefusal({ status: 404, networkError: true })).toBe(false);
  expect(isRefusal({ status: 0, networkError: true })).toBe(false);
});

test("RecordError keeps the status and the network flag", () => {
  const error = new RecordError("Failed", { status: 404 });
  expect(error).toBeInstanceOf(Error);
  expect(recordFailure(error, true)).toBe("missing");
  expect(new RecordError("Failed", { networkError: true })).toMatchObject({ status: 0, networkError: true });
});

test("a kept copy does not bring back a refused record, but the server does", () => {
  const memory = createRefusalMemory();
  const kept = { status: 200, error: false, fromCache: true, data: "old" };
  const live = { ...kept, fromCache: false, data: "new" };
  // Without a refusal, a kept copy is what offline use is for.
  expect(memory.check("a", kept)).toBe(kept);

  memory.check("a", { status: 403, error: true });
  expect(memory.check("a", kept)).toMatchObject({ error: true, networkError: true });
  expect(memory.last("a")).toEqual({ status: 403 });
  expect(memory.check("b", kept), "another record").toBe(kept);

  // A failure says nothing about the record.
  memory.check("a", { status: 500, error: true });
  memory.check("a", { status: 502, error: true, networkError: true });
  expect(memory.check("a", kept).error).toBe(true);

  expect(memory.check("a", live)).toBe(live);
  expect(memory.last("a")).toBeNull();
  expect(memory.check("a", kept)).toBe(kept);
});

test.each([
  [{ status: 200, error: false }, true],
  [{ status: 404, error: true }, true],
  [{ status: 200, error: false, fromCache: true }, false],
  [{ status: 500, error: true }, false],
  [{ status: 502, error: true, networkError: true }, false],
])("%o counts as a live answer: %s", (response, expected) => {
  expect(isLiveAnswer(response)).toBe(expected);
});
