/** Date orders a user can pick; "locale-default" follows the date locale. */
export const DATE_FORMATS = [
  "locale-default",
  "YYYY-MM-DD",
  "MM/DD/YYYY",
  "DD/MM/YYYY",
  "DD.MM.YYYY",
  "MMM D, YYYY",
] as const;

export type DateFormatPreference = (typeof DATE_FORMATS)[number];

// date-fns tokens for each explicit choice
const PATTERNS: Record<Exclude<DateFormatPreference, "locale-default">, string> = {
  "YYYY-MM-DD": "yyyy-MM-dd",
  "MM/DD/YYYY": "MM/dd/yyyy",
  "DD/MM/YYYY": "dd/MM/yyyy",
  "DD.MM.YYYY": "dd.MM.yyyy",
  "MMM D, YYYY": "MMM d, yyyy",
};

// The same orders for a date that is known to the month only
const MONTH_PATTERNS: typeof PATTERNS = {
  "YYYY-MM-DD": "yyyy-MM",
  "MM/DD/YYYY": "MM/yyyy",
  "DD/MM/YYYY": "MM/yyyy",
  "DD.MM.YYYY": "MM.yyyy",
  "MMM D, YYYY": "MMM yyyy",
};

/** The date-fns pattern of an explicit choice, or null to use the locale's own. */
export function explicitDatePattern(preference: unknown, precision: "day" | "month" | "year" = "day"): string | null {
  if (typeof preference !== "string" || !Object.hasOwn(PATTERNS, preference)) return null;
  const key = preference as keyof typeof PATTERNS;
  return { day: PATTERNS[key], month: MONTH_PATTERNS[key], year: "yyyy" }[precision];
}
