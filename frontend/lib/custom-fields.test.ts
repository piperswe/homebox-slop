import { reactive } from "vue";
import { describe, expect, it } from "vitest";
import {
  customFieldDetail,
  customFieldText,
  fieldCalendarDay,
  invalidNumberField,
  setFieldCalendarDay,
} from "./custom-fields";
import { filterZeroValues } from "../components/global/DetailsSection/types";

const t = (key: string) => key;
const field = (values: Record<string, unknown>) => ({
  id: "field",
  name: "Fixture",
  type: "text",
  textValue: "",
  numberValue: 0,
  booleanValue: false,
  ...values,
});

describe("custom field display", () => {
  it("reads the value column that belongs to the type", () => {
    const stale = { textValue: "stale", numberValue: 3, booleanValue: true, timeValue: "2026-03-14T00:00:00Z" };
    expect(customFieldText(field({ ...stale, type: "number" }), t)).toBe("3");
    expect(customFieldText(field({ ...stale, type: "boolean" }), t)).toBe("global.yes");
    expect(customFieldText(field({ ...stale, type: "time" }), t)).toBe("2026-03-14");
    expect(customFieldText(field({ ...stale, type: "text" }), t)).toBe("stale");
  });

  it("keeps zero and No visible, and hides unset dates and empty text", () => {
    const details = [
      field({ type: "number" }),
      field({ type: "boolean" }),
      field({ type: "time" }),
      field({ type: "time", timeValue: null }),
      field({ type: "text" }),
    ].map(entry => customFieldDetail(entry, t));
    expect(filterZeroValues(details).map(detail => detail.text)).toEqual(["0", "global.no"]);
  });

  it("shows the UTC day of a time that carries an offset, and nothing for a zero time", () => {
    const day = (timeValue: string) => customFieldText(field({ type: "time", timeValue }), t);
    expect(day("2026-03-14T00:00:00+10:00")).toBe("2026-03-13");
    expect(day("2026-03-14T23:00:00-06:00")).toBe("2026-03-15");
    expect(day("0001-01-01T00:00:00Z")).toBe("");
  });

  it("shows dates as calendar days, not local instants", () => {
    expect(customFieldDetail(field({ type: "time", timeValue: "2026-03-14T00:00:00Z" }), t)).toEqual({
      id: "field",
      name: "Fixture",
      literalName: true,
      type: "date",
      date: true,
      text: "2026-03-14",
    });
  });
});

describe("custom field dates", () => {
  const stored = "2026-03-14T13:14:15.987654Z";

  it("reads only real calendar days", () => {
    expect(fieldCalendarDay(stored)).toBe("2026-03-14");
    for (const value of [undefined, null, "", "2026-02-30T00:00:00Z", "soon"]) expect(fieldCalendarDay(value)).toBe("");
  });

  it("keeps the stored time of day through every date change", () => {
    const draft = reactive(field({ type: "time", timeValue: stored })) as { timeValue?: string | null };
    setFieldCalendarDay(draft, "2026-03-14");
    expect(draft.timeValue).toBe(stored);
    setFieldCalendarDay(draft, "2026-04-01");
    expect(draft.timeValue).toBe("2026-04-01T13:14:15.987654Z");
    setFieldCalendarDay(draft, "2026-03-14");
    expect(draft.timeValue).toBe(stored);
    setFieldCalendarDay(draft, "");
    expect(draft.timeValue).toBe("");
    setFieldCalendarDay(draft, "2026-03-14");
    expect(draft.timeValue).toBe(stored);
  });

  it("uses midnight for a date that had no value", () => {
    const draft: { timeValue?: string | null } = {};
    setFieldCalendarDay(draft, "");
    expect(draft.timeValue).toBeUndefined();
    setFieldCalendarDay(draft, "2026-04-01");
    expect(draft.timeValue).toBe("2026-04-01T00:00:00Z");
  });
});

it("finds number fields the API cannot store", () => {
  const bad = (numberValue: unknown) => invalidNumberField([field({}), field({ type: "number", numberValue })]);
  for (const value of ["", null, undefined, 3.5, NaN, 2 ** 60]) expect(bad(value)?.name).toBe("Fixture");
  for (const value of [0, -4, 3]) expect(bad(value)).toBeUndefined();
  expect(invalidNumberField([field({ type: "text", numberValue: 3.5 })])).toBeUndefined();
});
