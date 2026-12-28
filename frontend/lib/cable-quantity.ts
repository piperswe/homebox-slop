type Scale = readonly [divisor: number, unit: string];

const scales: Readonly<Record<string, readonly Scale[]>> = {
  mW: [[1e3, "W"]],
  mV: [[1e3, "V"]],
  mA: [[1e3, "A"]],
  mm: [[1e3, "m"]],
  "bit/s": [
    [1e9, "Gbit/s"],
    [1e6, "Mbit/s"],
    [1e3, "kbit/s"],
  ],
};

export function formatCableQuantity(
  value: number | readonly [number, number],
  unit: string,
  locale: string
): { values: string[]; unit: string } {
  const values = typeof value === "number" ? [value] : value;
  const magnitude = Math.max(...values.map(Math.abs));
  // Refresh rates are stored as millihertz regardless of how small they are.
  const [divisor, displayUnit] =
    unit === "mHz"
      ? [1e3, "Hz"]
      : Object.hasOwn(scales, unit)
        ? (scales[unit]?.find(([factor]) => magnitude >= factor) ?? [1, unit])
        : [1, unit];
  const formatter = new Intl.NumberFormat(locale, { maximumFractionDigits: divisor === 1 ? 3 : Math.log10(divisor) });
  return { values: values.map(number => formatter.format(number / divisor)), unit: displayUnit };
}
