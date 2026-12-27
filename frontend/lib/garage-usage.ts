import type { InjectionKey, Ref } from "vue";
import type { GarageUsagePoint } from "./api/types/data-contracts";

export const itemMeterRevision: InjectionKey<Readonly<Ref<number>>> = Symbol("itemMeterRevision");

export function usageDate(date: string | Date, locale: string) {
  const value = typeof date === "string" ? new Date(`${date}T00:00:00Z`) : date;
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" }).format(value);
}

function symbols(locale: string) {
  const formatter = new Intl.NumberFormat(locale);
  return {
    formatter,
    decimal: formatter.formatToParts(1.1).find(part => part.type === "decimal")?.value ?? ".",
  };
}

// Keep the full decimal string. A JS number can round a large counter or
// erase the trailing precision and leading zeroes from the original reading.
export function usageDecimal(value: string, locale: string) {
  const { formatter, decimal } = symbols(locale);
  const [whole = "0", fraction] = value.split(".");
  const integer = /^0\d/.test(whole)
    ? Array.from(whole, digit => formatter.format(Number(digit))).join("")
    : formatter.format(BigInt(whole));
  if (fraction == null) return integer;
  return integer + decimal + Array.from(fraction, digit => formatter.format(Number(digit))).join("");
}

// Round estimates half up in their display unit, keeping decimal arithmetic exact.
export function usageForecastDecimal(value: string, unit: string, locale: string) {
  const places = unit === "h" || unit === "L" || unit === "gal_us" ? 2 : 0;
  const [whole = "0", fraction = ""] = value.split(".");
  const digits = whole + fraction.slice(0, places).padEnd(places, "0");
  const roundUp = (fraction[places] ?? "0") >= "5";
  const rounded = (BigInt(digits) + (roundUp ? 1n : 0n)).toString().padStart(places + 1, "0");
  if (!places) return usageDecimal(rounded, locale);
  const decimals = rounded.slice(-places).replace(/0+$/, "");
  const integer = rounded.slice(0, -places);
  return usageDecimal(decimals ? `${integer}.${decimals}` : integer, locale);
}

export function inputUsageDecimal(value: string, locale: string) {
  const { formatter, decimal } = symbols(locale);
  let canonical = value.trim().replace(decimal, ".");
  for (let digit = 0; digit < 10; digit++) {
    canonical = canonical.replaceAll(formatter.format(digit), String(digit));
  }
  return canonical;
}

export function nextUsagePoints(today: string, latest: GarageUsagePoint | undefined, trip: boolean) {
  const previous = latest?.date === today ? latest.order : 0;
  const start = Math.max(1, previous);
  return {
    at: { date: today, order: trip ? start + 1 : previous + 1 },
    tripStart: { date: today, order: start },
  };
}

export function usageRequestKey() {
  return Array.from(crypto.getRandomValues(new Uint32Array(4)), value => value.toString(16).padStart(8, "0")).join("");
}
