import type { EnergyEventView, ReadingView } from "./api/types/data-contracts";

export interface UsageRow {
  id: string;
  day: string;
  order?: number;
  time: string;
  reading?: ReadingView;
  events: EnergyEventView[];
}

// Links are explicit. Matching a day, amount or time never proves identity.
// Rebuild from both accumulated pages so a later page can complete an earlier row.
export function vehicleLog(readings: ReadingView[], events: EnergyEventView[]): UsageRow[] {
  const rows = new Map<string, UsageRow>();
  for (const reading of readings) {
    const { date, time, order } = reading.at;
    const day = typeof date === "string" ? date : date.toISOString().slice(0, 10);
    rows.set(reading.id, { id: reading.id, day, time: time ?? "", order, reading, events: [] });
  }
  for (const event of events) {
    const id = event.readingId || "energy-" + event.id;
    const row = rows.get(id) ?? { id, day: event.localDate, time: event.localTime, events: [] as EnergyEventView[] };
    if (!row.events.some(entry => entry.id === event.id)) row.events.push(event);
    rows.set(id, row);
  }
  return [...rows.values()].sort(
    (a, b) =>
      b.day.localeCompare(a.day) ||
      (b.order ?? -1) - (a.order ?? -1) ||
      b.time.localeCompare(a.time) ||
      a.id.localeCompare(b.id)
  );
}
