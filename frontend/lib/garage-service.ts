export function minorUnits(value: string, exponent: number): number | null {
  if (value === "") return null;
  if (!/^-?\d{1,12}(\.\d+)?$/.test(value)) throw new Error("Enter an amount in the collection currency.");
  const negative = value.startsWith("-");
  const [whole, fraction = ""] = value.replace(/^-/, "").split(".");
  if (fraction.length > exponent) throw new Error("The amount has more decimal places than the currency supports.");
  const amount = Number(whole + fraction.padEnd(exponent, "0"));
  if (!Number.isSafeInteger(amount) || amount > 1_000_000_000_000) throw new Error("The amount is too large.");
  return negative ? -amount : amount;
}

export function decimalAmount(amount: number | null | undefined, exponent: number): string {
  return amount == null ? "" : (amount / 10 ** exponent).toFixed(exponent);
}

export function historicalBounds(precision: string, date: string, end: string) {
  if (precision === "unknown") return {};
  if (precision === "year" && /^\d{4}$/.test(date)) {
    return { dateFrom: `${date}-01-01`, dateTo: `${date}-12-31` };
  }
  if (precision === "month" && /^\d{4}-\d{2}$/.test(date)) {
    const [year = 0, month = 0] = date.split("-").map(Number);
    const last = new Date(Date.UTC(year, month, 0)).getUTCDate();
    return { dateFrom: `${date}-01`, dateTo: `${date}-${last}` };
  }
  return { dateFrom: date, dateTo: precision === "range" ? end : date };
}
