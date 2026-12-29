import { type ClassValue, clsx } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

/** A price of 0 is only a price when it was recorded as one. */
export function knownPrice(item: { purchasePrice?: number; purchasePriceKnown?: boolean }): number | null {
  return item.purchasePrice || (item.purchasePriceKnown ? 0 : null);
}

type Total =
  | { total: number; count: number; pricedCount?: number }
  | { totalSpend: number; matched: number; priced?: number };

/**
 * The sum of several prices, or null when none of the items has one. No items at all cost 0. An older
 * answer does not count the prices, so its 0 is not known either.
 */
export function knownTotal(sum: Total): number | null {
  const [total, count, priced] =
    "total" in sum ? [sum.total, sum.count, sum.pricedCount] : [sum.totalSpend, sum.matched, sum.priced];
  return total || (count === 0 || priced ? 0 : null);
}

/** An amount, or a dash when it is not known. */
export function formatMoney(value: number | null | undefined, currency = "USD"): string {
  if (value == null) return "—";
  const code = currency.trim().toUpperCase() || "USD";
  try {
    // Intl chooses the ISO currency's native fraction digits (JPY has zero,
    // KWD has three). A Homebox custom code may not be a recognized currency.
    if (Intl.supportedValuesOf("currency").includes(code)) {
      return new Intl.NumberFormat(undefined, { style: "currency", currency: code }).format(value);
    }
  } catch {
    // Invalid or custom code: preserve its label instead of substituting USD.
  }
  return `${code} ${new Intl.NumberFormat(undefined, { maximumFractionDigits: 20 }).format(value)}`;
}

export function buildHomeboxItemUrl(webUrl: string, appBase: string, id: string, isLocation = false): string {
  const base = webUrl.replace(/\/+$/, "");
  const normalizedAppBase = appBase && appBase !== "/" ? `/${appBase.replace(/^\/+|\/+$/g, "")}` : "";
  const kind = isLocation ? "location" : "item";
  return `${base}${normalizedAppBase}/${kind}/${encodeURIComponent(id)}`;
}

/** The line through the known points of a chart and the area below it, both open where a point is not known. */
export function linePaths(points: { x: number; y: number; known: boolean }[], floor: number) {
  const runs: { x: number; y: number }[][] = [];
  let open = false;
  for (const point of points) {
    if (point.known && !open) runs.push([]);
    if (point.known) runs[runs.length - 1].push(point);
    open = point.known;
  }
  const at = (x: number, y: number) => `${x.toFixed(1)} ${y.toFixed(1)}`;
  const line = (run: { x: number; y: number }[]) => "M " + run.map(({ x, y }) => at(x, y)).join(" L ");
  return {
    line: runs.map(line).join(" "),
    area: runs
      .map(run => `${line(run)} L ${at(run[run.length - 1].x, floor)} L ${at(run[0].x, floor)} Z`)
      .join(" "),
  };
}
