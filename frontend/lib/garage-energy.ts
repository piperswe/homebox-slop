/** A collection-local date and time can map to zero, one or two instants. */
export function energyInstants(value: string, timeZone: string): string[] {
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2})?$/.test(value)) return [];
  const local = value.length === 16 ? value + ":00" : value;
  const nominal = Date.parse(local + "Z");
  if (Number.isNaN(nominal) || new Date(nominal).toISOString().slice(0, 19) !== local) return [];
  const formatter = new Intl.DateTimeFormat("en-CA", {
    timeZone,
    calendar: "iso8601",
    numberingSystem: "latn",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  });
  const localTime = (stamp: number) => {
    const parts = Object.fromEntries(formatter.formatToParts(stamp).map(part => [part.type, part.value]));
    return `${parts.year}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}:${parts.second}`;
  };
  const candidates = new Set<number>();
  for (const hours of [-24, 0, 24]) {
    const probe = nominal + hours * 3600000;
    candidates.add(nominal - (Date.parse(localTime(probe) + "Z") - probe));
  }
  return [...candidates]
    .sort((a, b) => a - b)
    .filter(stamp => localTime(stamp) === local)
    .map(stamp => new Date(stamp).toISOString().replace(".000Z", "Z"));
}

export function formatEnergyDecimal(value: string, locale: string, maximumFractionDigits = 3) {
  return new Intl.NumberFormat(locale, { maximumFractionDigits }).format(Number(value));
}

export function formatEnergyAmount(value: string, currency: string, locale: string) {
  const [whole = "0", fraction] = value.split(".");
  const formatter = new Intl.NumberFormat(locale, { maximumFractionDigits: 0 });
  const amount = formatter.format(BigInt(whole));
  if (!fraction) return `${amount} ${currency.toUpperCase()}`;
  const decimal = new Intl.NumberFormat(locale).formatToParts(1.1).find(part => part.type === "decimal")?.value ?? ".";
  const formatterDigit = new Intl.NumberFormat(locale, { useGrouping: false });
  const digits = Array.from(fraction, digit => formatterDigit.format(Number(digit))).join("");
  return `${amount}${decimal}${digits} ${currency.toUpperCase()}`;
}
