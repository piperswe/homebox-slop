// The only place that writes an amount of money. Components use fmtMoney or <Currency>, which add the
// user's language and the collection's currency.
import { shallowReactive } from "vue";
import { formatLocale } from "./format-locale";

/** A number, or an exact decimal ("12.50") as the Garage API sends. null and "" are not known. */
export type MoneyAmount = number | string | null | undefined;

/** What the app writes for an amount that nobody recorded. An amount of 0 is "$0.00". */
export const NO_AMOUNT = "—";

/** The decimals of each currency in the server's registry, by upper-case code. What is shown follows it. */
export const currencyDecimals = shallowReactive<Record<string, number>>({});

// Intl accepts any three letters. The registry also has longer codes, such as SLSH.
const isoCode = (code: string) => /^[A-Z]{3}$/.test(code);

function usualDecimals(code: string): number {
  const known = currencyDecimals[code];
  if (known !== undefined) return known;
  if (!isoCode(code)) return 2;
  return (
    new Intl.NumberFormat("en", { style: "currency", currency: code }).resolvedOptions().maximumFractionDigits ?? 2
  );
}

/**
 * Writes an amount. `decimals` is how many the record was stored with; without it the currency's own number
 * is used. An exact decimal keeps every digit it has, however long.
 */
export function formatMoney(amount: MoneyAmount, currency: string, locale?: string | null, decimals?: number): string {
  if (amount == null || amount === "" || Number.isNaN(Number(amount))) return NO_AMOUNT;
  const code = currency.trim().toUpperCase();
  const digits = decimals ?? usualDecimals(code);
  const lang = formatLocale(locale);
  const format = (fraction: number) =>
    new Intl.NumberFormat(lang, {
      ...(isoCode(code) ? { style: "currency", currency: code } : {}),
      minimumFractionDigits: fraction,
      maximumFractionDigits: fraction,
    });

  let text: string;
  const exact = typeof amount === "string" ? /^(-?)(\d+)(?:\.(\d*))?$/.exec(amount) : null;
  if (exact) {
    const [, sign, whole, written = ""] = exact;
    const fraction = written.padEnd(digits, "0");
    const digit = new Intl.NumberFormat(lang, { useGrouping: false });
    // Intl allows only so many decimals. The digits themselves are put in below.
    text = format(Math.min(fraction.length, 20))
      .formatToParts(sign && !Number(whole) ? -0 : BigInt(sign + whole!))
      .map(part => (part.type === "fraction" ? fraction.replace(/\d/g, d => digit.format(Number(d))) : part.value))
      .join("");
  } else {
    text = format(digits).format(Number(amount));
  }
  return isoCode(code) ? text : `${text} ${code}`.trim();
}

/** Minor units as an exact decimal: 1234 with 2 decimals is "12.34". */
export function minorToDecimal(amount: number, decimals: number): string {
  const digits = BigInt(Math.abs(amount))
    .toString()
    .padStart(decimals + 1, "0");
  const sign = amount < 0 ? "-" : "";
  return sign + (decimals ? `${digits.slice(0, -decimals)}.${digits.slice(-decimals)}` : digits);
}

/** Writes an amount that is kept in minor units, such as cents. */
export function formatMinorMoney(
  amount: number | null | undefined,
  decimals: number,
  currency: string,
  locale?: string | null
): string {
  return formatMoney(amount == null ? null : minorToDecimal(amount, decimals), currency, locale, decimals);
}

/** The API sends 0 for a price that was not recorded, and says beside it when a 0 is a real one. */
export function knownAmount(amount: number | null | undefined, known: boolean | null | undefined): number | null {
  return amount || (known ? 0 : null);
}
