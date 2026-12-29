export const GARAGE_MAX_CURRENCY_EXPONENT = 8;

export function garageFormatLocale(locale?: string): string | undefined {
  try {
    return locale ? Intl.getCanonicalLocales(locale.split("@")[0]?.replaceAll("_", "-") || "en")[0] : undefined;
  } catch {
    return "en";
  }
}

export function formatGarageTotal(amount: string, currency: string, locale?: string): string {
  const [integral = "0", fraction = ""] = amount.split(".");
  const code = currency.toUpperCase();
  const lang = garageFormatLocale(locale);
  const recognized = /^[A-Z]{3}$/.test(code);
  const format = new Intl.NumberFormat(lang, {
    ...(recognized ? { style: "currency", currency: code } : {}),
    minimumFractionDigits: fraction.length,
    maximumFractionDigits: fraction.length,
  });
  const localizedDigits = new Intl.NumberFormat(lang, { useGrouping: false });
  const localFraction = fraction.replace(/\d/g, digit => localizedDigits.format(Number(digit)));
  const whole = integral === "-0" ? -0 : BigInt(integral);
  const text = format
    .formatToParts(whole)
    .map(({ type, value }) => (type === "fraction" ? localFraction : value))
    .join("");
  return recognized ? text : `${text} ${code}`;
}

// Legacy inventory prices are major-unit numbers, unlike Garage's exact
// decimal-string totals. Keep currency-specific display precision while using
// the same custom-code fallback as the Garage ownership reports.
export function formatGarageInventoryAmount(
  amount: number,
  currency: string,
  locale?: string,
  /** The collection's own decimals. Without it, the ones that are usual for the currency. */
  exponent?: number
): string {
  const code = currency.toUpperCase();
  const recognized = /^[A-Z]{3}$/.test(code);
  const digits = exponent ?? (recognized ? undefined : 2);
  const text = new Intl.NumberFormat(garageFormatLocale(locale), {
    ...(recognized ? { style: "currency", currency: code } : {}),
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(amount);
  return recognized ? text : `${text} ${code}`;
}
