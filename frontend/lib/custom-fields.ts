import { toRaw } from "vue";
import type { AnyDetail } from "../components/global/DetailsSection/types";
import { parseDateOnly } from "./datelib/dateOnly";

type CustomField = {
  id: string;
  name: string;
  type: string;
  textValue: string;
  numberValue?: number | null;
  booleanValue?: boolean | null;
  timeValue?: string | null;
};

/** The calendar day of a stored time field. Its UTC day is the one that was picked. */
export function fieldCalendarDay(value?: string | null) {
  const day = value?.slice(0, 10) ?? "";
  return parseDateOnly(day) ? day : "";
}

// Keyed by the draft's own field object, so the stored time of day outlives the
// control that edits it.
const loadedTimes = new WeakMap<object, string>();

/** Moves a time field to another day and keeps the time of day it was loaded with. */
export function setFieldCalendarDay(field: Pick<CustomField, "timeValue">, day: string) {
  if (day === fieldCalendarDay(field.timeValue)) return;
  const key = toRaw(field);
  if (!loadedTimes.has(key)) loadedTimes.set(key, field.timeValue ?? "");
  field.timeValue = parseDateOnly(day) ? day + (loadedTimes.get(key)!.slice(10) || "T00:00:00Z") : "";
}

/** The value of the column that belongs to the field's type; dates as YYYY-MM-DD. */
export function customFieldText(field: CustomField, t: (key: string) => string) {
  switch (field.type) {
    case "number":
      return String(field.numberValue ?? 0);
    case "boolean":
      return t(field.booleanValue ? "global.yes" : "global.no");
    case "time": {
      // A template can keep an offset; its items store the same instant in UTC.
      const instant = new Date(field.timeValue ?? "");
      return Number.isNaN(instant.getTime()) ? "" : fieldCalendarDay(instant.toISOString());
    }
    default:
      return field.textValue;
  }
}

export function customFieldDetail(field: CustomField, t: (key: string) => string): AnyDetail {
  const detail = { id: field.id, name: field.name, literalName: true, text: customFieldText(field, t) };
  return field.type === "time" ? { ...detail, type: "date", date: true } : detail;
}

/** The first number field that does not hold a whole number, which the API would refuse. */
export function invalidNumberField<T extends Pick<CustomField, "type" | "numberValue">>(fields: T[]) {
  return fields.find(field => field.type === "number" && !Number.isSafeInteger(field.numberValue));
}
