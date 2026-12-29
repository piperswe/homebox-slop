import { describe, expect, test } from "vitest";
import {
  canonicalRecordId,
  createRefusalMemory,
  isAssetId,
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

describe("a refused record", () => {
  const isRecord = (data: unknown) => typeof data === "string" && data.startsWith("record");
  const kept = { status: 200, error: false, fromCache: true, data: "record, old" };
  const live = { ...kept, fromCache: false, data: "record, new" };
  const refusal = { status: 403, error: true, data: "" };

  test("does not come back from a kept copy, but from the server", () => {
    const memory = createRefusalMemory();
    // Without a refusal, a kept copy is what offline use is for.
    expect(memory.check("a", kept, isRecord)).toBe(kept);

    memory.check("a", refusal, isRecord);
    expect(memory.check("a", kept, isRecord)).toMatchObject({ error: true, networkError: true });
    expect(memory.last("a")).toEqual({ status: 403 });

    expect(memory.check("a", live, isRecord)).toBe(live);
    expect(memory.last("a")).toBeNull();
    expect(memory.check("a", kept, isRecord)).toBe(kept);
  });

  test.each([
    ["a failure", { status: 500, error: true, data: "" }],
    ["a failure to connect", { status: 502, error: true, networkError: true, data: "" }],
    ["a login page", { status: 200, error: false, data: "<h1>Log in</h1>" }],
  ])("is still refused after %s", (_, response) => {
    const memory = createRefusalMemory();
    memory.check("a", refusal, isRecord);
    memory.check("a", response, isRecord);
    expect(memory.check("a", kept, isRecord).error).toBe(true);
  });

  test("is remembered beside the refusal of another", () => {
    const memory = createRefusalMemory();
    memory.check("a", refusal, isRecord);
    memory.check("b", { ...refusal, status: 404 }, isRecord);
    expect(memory.check("a", kept, isRecord).error).toBe(true);
    expect(memory.last("b")).toEqual({ status: 404 });
    memory.check("b", live, isRecord);
    expect(memory.last("a")).toEqual({ status: 403 });
    expect(memory.check("c", kept, isRecord)).toBe(kept);
  });
});
