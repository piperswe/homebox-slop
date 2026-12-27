import { type ClassValue, clsx } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

export function formatMoney(value: number, currency = "USD"): string {
  const code = currency.trim().toUpperCase() || "USD";
  const amount = value ?? 0;
  try {
    // Intl chooses the ISO currency's native fraction digits (JPY has zero,
    // KWD has three). A Homebox custom code may not be a recognized currency.
    if (Intl.supportedValuesOf("currency").includes(code)) {
      return new Intl.NumberFormat(undefined, { style: "currency", currency: code }).format(amount);
    }
  } catch {
    // Invalid or custom code: preserve its label instead of substituting USD.
  }
  return `${code} ${new Intl.NumberFormat(undefined, { maximumFractionDigits: 20 }).format(amount)}`;
}

export function buildHomeboxItemUrl(webUrl: string, appBase: string, id: string, isLocation = false): string {
  const base = webUrl.replace(/\/+$/, "");
  const normalizedAppBase = appBase && appBase !== "/" ? `/${appBase.replace(/^\/+|\/+$/g, "")}` : "";
  const kind = isLocation ? "location" : "item";
  return `${base}${normalizedAppBase}/${kind}/${encodeURIComponent(id)}`;
}
