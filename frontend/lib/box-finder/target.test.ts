import { describe, expect, test } from "vitest";
import {
  assetIdFromInput,
  assetIdFromQuery,
  assetIdFromLabel,
  emptyTarget,
  matchesTarget,
  normalizeAssetId,
  parseEntityUrl,
} from "./target";

const ID = "0f8fad5b-d9cb-469f-a165-70867728950e";
const target = (patch: Partial<ReturnType<typeof emptyTarget>>) => ({
  ...emptyTarget(),
  ...patch,
});

describe("asset ids", () => {
  test("normalises the printed forms", () => {
    for (const value of ["000-012", "#12", "12", "#000-012"]) {
      expect(normalizeAssetId(value)).toBe("12");
    }
    expect(normalizeAssetId("123-4567")).toBe("1234567");
    expect(normalizeAssetId("000-000")).toBeNull();
    expect(normalizeAssetId("abc")).toBeNull();
  });

  test("a label needs the dash or #, typed input may be six digits", () => {
    expect(assetIdFromLabel("000-012")).toBe("12");
    expect(assetIdFromLabel("#12")).toBe("12");
    expect(assetIdFromLabel("000012")).toBeNull();
    expect(assetIdFromLabel("12")).toBeNull();
    expect(assetIdFromInput("000012")).toBe("12");
    expect(assetIdFromInput("12")).toBeNull();
    expect(assetIdFromInput("123-4567")).toBe("1234567");
  });
});

describe("parseEntityUrl", () => {
  test("reads item, location and asset paths, with a subpath install", () => {
    expect(parseEntityUrl(`https://box.example/item/${ID.toUpperCase()}`)).toMatchObject({ kind: "entity", id: ID });
    expect(parseEntityUrl(`https://box.example/homebox/location/${ID}/`)).toMatchObject({ kind: "entity", id: ID });
    expect(parseEntityUrl("/a/000-012")).toEqual({
      kind: "asset",
      id: "000-012",
      sameOrigin: true,
    });
    expect(parseEntityUrl("BOX-12")).toBeNull();
    expect(parseEntityUrl("https://box.example/tags/abc")).toBeNull();
  });
});

describe("matchesTarget", () => {
  test("matches entity urls from any origin and bare uuids", () => {
    const t = target({ entityIds: [ID] });
    expect(matchesTarget(`https://elsewhere.example/item/${ID}`, t)).toBe(true);
    expect(matchesTarget(ID.toUpperCase(), t)).toBe(true);
    expect(matchesTarget("https://elsewhere.example/item/other", t)).toBe(false);
  });

  test("does not mistake digits for an asset id", () => {
    const t = target({ assetIds: ["12"] });
    expect(matchesTarget("000-012", t)).toBe(true);
    expect(matchesTarget("#12", t)).toBe(true);
    expect(matchesTarget("12", t)).toBe(false);
    expect(matchesTarget("000012", t)).toBe(false);
  });

  test("a foreign /a/ link must use the printed form", () => {
    const t = target({ assetIds: ["12"] });
    expect(matchesTarget("https://elsewhere.example/a/12", t)).toBe(false);
    expect(matchesTarget("https://elsewhere.example/a/000-012", t)).toBe(true);
    expect(matchesTarget("/a/12", t)).toBe(true);
    expect(matchesTarget("//elsewhere.example/a/12", t)).toBe(false);
    expect(matchesTarget("//elsewhere.example/a/000-012", t)).toBe(true);
  });

  test("an empty target matches nothing", () => {
    expect(matchesTarget("", emptyTarget())).toBe(false);
    expect(matchesTarget("anything", emptyTarget())).toBe(false);
  });
});

test("non-native labels do not match an asset", () => {
  expect(matchesTarget("CRATE:000-012", target({ assetIds: ["12"] }))).toBe(false);
});

test("retains all positive signed 64-bit asset IDs without rounding them", () => {
  expect(assetIdFromQuery("123")).toBe("123");
  expect(assetIdFromInput("900-7199254740992")).toBe("9007199254740992");
  expect(assetIdFromQuery("9007199254740992")).toBe("9007199254740992");
  expect(assetIdFromQuery("9223372036854775807")).toBe("9223372036854775807");
  expect(assetIdFromQuery("9223372036854775808")).toBeNull();
  expect(assetIdFromInput("922-3372036854775808")).toBeNull();
});
