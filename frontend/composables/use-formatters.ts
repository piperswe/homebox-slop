import { differenceInCalendarDays, formatDistance, startOfDay, type Locale } from "date-fns";
import { reactive } from "vue";
/* eslint import/namespace: ['error', { allowComputed: true }] */
import * as Locales from "date-fns/locale";
import { calendarTime, formatClock, formatDateValue, parsePartialDate } from "~/lib/datelib/formatDate";
import { loadCurrencyDecimals, validDate } from "./utils";
import { formatLocale } from "~~/lib/format-locale";
import { formatMinorMoney, formatMoney, type MoneyAmount } from "~~/lib/money";

const cache = reactive({
  currency: "",
});

let currencyGeneration = 0;

export function resetCurrency() {
  currencyGeneration++;
  cache.currency = "";
}

export function setCurrency(currency: string) {
  cache.currency = currency;
}

export async function useFormatCurrency() {
  if (cache.currency === "") {
    const generation = currencyGeneration;
    const client = useUserApi();

    const { data: group, error } = await client.group.get();

    // Leave it unset on failure, so it is asked for again.
    if (generation === currencyGeneration && !error && group && cache.currency === "") {
      cache.currency = group.currency;
    }
  }

  if (cache.currency) await loadCurrencyDecimals();

  return fmtOwnMoney;
}

/**
 * An amount in the collection's currency. The API sends some of these as text of any length, so they are
 * rounded to the currency's decimals. Until the currency is known the amount stands alone.
 */
function fmtOwnMoney(value: MoneyAmount): string {
  return fmtMoney(value == null || value === "" ? null : Number(value), cache.currency);
}

/** For templates: writes amounts in the collection's currency, and writes them again once that is known. */
export function useMoney() {
  void useFormatCurrency().catch(() => {});
  return fmtOwnMoney;
}

/** An amount with its currency, or a dash when it is not known. */
export function fmtMoney(value: MoneyAmount, currency: string, decimals?: number): string {
  return formatMoney(value, currency, getLocaleCode(), decimals);
}

/** An amount on its own, for as long as its currency is not known. */
export function fmtPlainMoney(value: MoneyAmount): string {
  return fmtMoney(value, "");
}

/** The same for an amount kept in minor units, such as cents. */
export function fmtMinorMoney(value: number | null | undefined, decimals: number, currency: string): string {
  return formatMinorMoney(value, decimals, currency, getLocaleCode());
}

/** "relative" says how long ago as well. */
export type DateTimeFormat = "relative" | "human";
export type DateTimeType = "date" | "time" | "datetime";

export function getLocaleCode() {
  const { $i18nGlobal } = useNuxtApp();
  const preferences = useViewPreferences();
  // TODO: make reactive
  if (preferences.value.overrideFormatLocale) {
    return formatLocale(preferences.value.overrideFormatLocale);
  }
  return formatLocale($i18nGlobal?.locale?.value as string);
}

function getLocaleForDate() {
  const localeCode = getLocaleCode();
  const lang = localeCode.length > 1 ? localeCode.substring(0, 2) : localeCode;
  const region = localeCode.length > 2 ? localeCode.substring(3) : "";
  return Locales[(lang + region) as keyof typeof Locales] ?? Locales[lang as keyof typeof Locales] ?? Locales.enUS;
}

/** The API's types say Date for some fields that hold text. */
type DateInput = string | Date | null | undefined;

/** How far away a day without a time is. It is counted in calendar days: tomorrow is "tomorrow" all day long. */
function calendarDistance(day: Date, locale: Locale): string {
  const today = startOfDay(new Date());
  const days = differenceInCalendarDays(day, today);
  if (Math.abs(days) > 1) return formatDistance(day, today, { locale, addSuffix: true });
  return new Intl.RelativeTimeFormat(locale.code, { numeric: "auto" }).format(days, "day");
}

/**
 * The only way the app writes a date. A calendar date from the API (2024-12-01,
 * or 2024-12 and 2024 when no more is known) is written as it is. Anything else is
 * an instant: it is shown in `timeZone`, or else in the browser's zone.
 */
export function fmtDate(
  value: DateInput | number,
  fmt: DateTimeFormat = "human",
  type: DateTimeType = "date",
  timeZone?: string
): string {
  if (value == null || value === "") return "";
  const locale = getLocaleForDate();
  // read here so that computed callers update when the preference changes
  const options = { preference: useViewPreferences().value.dateFormat, locale };

  const partial = typeof value === "string" ? parsePartialDate(value) : null;
  if (!partial && typeof value === "string" && /^\d{4}(-\d{2}){0,2}$/.test(value)) return "";
  const dt = partial?.day ?? new Date(value);
  if (!validDate(dt)) {
    // A year before 1000 is the API's empty date, except in a day someone wrote down.
    return partial && dt.getFullYear() >= 100 ? (value as string) : "";
  }

  const at = partial ? { day: partial.day, hour: 0, minute: 0 } : calendarTime(dt, timeZone);
  // How far away a month or a year is depends on a day that nobody knows.
  if (fmt === "relative" && (!partial || partial.precision === "day")) {
    const distance = partial
      ? calendarDistance(partial.day, locale)
      : formatDistance(dt, new Date(), { locale, addSuffix: true });
    return `${distance} (${formatDateValue(at, options)})`;
  }
  if (type === "time") return formatClock(at, locale);
  return formatDateValue(at, { ...options, precision: partial?.precision, withTime: type === "datetime" && !partial });
}

/**
 * A date that a person or a scan wrote as text. Only a calendar date is formatted: "03/04/2026" means
 * a different day to different readers, so it stays as it was written.
 */
export function fmtWrittenDate(text: string): string {
  return parsePartialDate(text) ? fmtDate(text) || text : text;
}

/** A calendar day with the time a person noted, when there is one. */
export function fmtDayTime(day: string | Date, time?: string | null): string {
  const at = typeof day === "string" ? parsePartialDate(day) : null;
  const clock = /^(\d{2}):(\d{2})/.exec(time ?? "");
  if (!at || !clock || !validDate(at.day)) return fmtDate(day);
  return formatDateValue(
    { day: at.day, hour: Number(clock[1]), minute: Number(clock[2]) },
    { withTime: true, preference: useViewPreferences().value.dateFormat, locale: getLocaleForDate() }
  );
}

/**
 * A date from inside a file, such as when a PDF was made or a photo was taken. With a zone it is an instant. A camera
 * writes 2024:12:01 09:30:00, the time on its own clock, perhaps with its offset after it. Other text stays as it is.
 */
export function fmtFileDate(text: string): string {
  // JavaScript reads 30 February as 2 March, so the day is checked first.
  if (/^\d{4}-\d{2}-\d{2}T[\d:.]+(Z|[+-]\d{2}:?\d{2})$/.test(text) && parsePartialDate(text.slice(0, 10)))
    return fmtDate(text, "human", "datetime") || text;
  const clock =
    /^(\d{4})[-:](\d{2})[-:](\d{2})[T ]((?:[01]\d|2[0-3]):[0-5]\d)(?::[0-5]\d(?:\.\d+)?)?( [+-]\d{2}:\d{2})?$/.exec(
      text
    );
  if (!clock) return fmtWrittenDate(text);
  const written = fmtDayTime(`${clock[1]}-${clock[2]}-${clock[3]}`, clock[4]);
  return written ? written + (clock[5] ?? "") : text;
}

/** Two dates, or one when they are the same or only one is known. */
export function fmtDateRange(from?: DateInput, to?: DateInput): string {
  const [first, last] = [fmtDate(from), fmtDate(to)];
  return first && last && first !== last ? `${first} – ${last}` : first || last;
}

type KnownDate = { precision?: string | null; dateFrom?: string | null; dateTo?: string | null };

/** A reported date, as precisely as it is known and no more. */
export function fmtKnownDate({ precision, dateFrom, dateTo }: KnownDate): string {
  if (!dateFrom || precision === "unknown") return "";
  // The API fills in a day for a date that is known to the month or year.
  if (precision === "year") return fmtDate(dateFrom.slice(0, 4));
  if (precision === "month") return fmtDate(dateFrom.slice(0, 7));
  return fmtDateRange(dateFrom, dateTo);
}

type ActivityEvent = { kind: string; at: string | Date; precision?: string | null };

/** Whether an activity's own date is only the day on which it was recorded. */
export function isRecordedDate({ kind, precision }: Pick<ActivityEvent, "kind" | "precision">): boolean {
  return kind === "historical" || kind === "reading" || !["instant", "day"].includes(precision ?? "");
}

/**
 * Garage activity has calendar days and instants in the same field. A purchase,
 * finished work and a sale on a known day are days. The rest say when something was
 * recorded or last changed, in the collection's time zone.
 */
export function fmtActivityDate(event: ActivityEvent, timeZone: string): string {
  const day =
    event.kind === "purchased" ||
    event.kind === "maintenance" ||
    (["sold", "disposition"].includes(event.kind) && event.precision === "day");
  if (!day) return fmtDate(event.at, "human", "date", timeZone);
  // As a calendar date, so that a day before the year 1000 is not taken for the API's empty date.
  const at = new Date(event.at);
  return Number.isNaN(at.getTime()) ? "" : fmtDate(at.toISOString().slice(0, 10));
}

/** Names or counts in one sentence: "A, B and C". */
export function fmtList(parts: string[]): string {
  return new Intl.ListFormat(getLocaleCode(), { type: "conjunction" }).format(parts);
}
