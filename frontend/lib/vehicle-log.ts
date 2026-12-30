import type { EnergyEventView, ReadingView } from "./api/types/data-contracts";

export interface UsageRow {
  id: string;
  day: string;
  order?: number;
  time: string;
  reading?: ReadingView;
  events: EnergyEventView[];
}

/** Whether a stop needs its own time in a row that has the time of its reading. */
export function ownTime(row: UsageRow, event: EnergyEventView) {
  return event.localDate !== row.day || event.localTime.slice(0, 5) !== row.time.slice(0, 5);
}

// Links are explicit. Matching a day, amount or time never proves identity.
// Rebuild from both accumulated pages so a later page can complete an earlier row.
export function vehicleLog(
  readings: ReadingView[],
  events: EnergyEventView[],
  moreReadings = false,
  moreEnergy = false
): UsageRow[] {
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
  // A cursor may split a day. Until that day is complete either stream
  // could still supply a matching event or a higher same-day sequence.
  const oldest = readings.at(-1);
  const readingBoundary = oldest && moreReadings ? rows.get(oldest.id)?.day : undefined;
  const energyBoundary = moreEnergy ? events.at(-1)?.localDate : undefined;
  const days = new Map<string, UsageRow[]>();
  for (const row of rows.values()) {
    if ((readingBoundary && row.day <= readingBoundary) || (energyBoundary && row.day <= energyBoundary)) continue;
    const day = days.get(row.day) ?? [];
    day.push(row);
    days.set(row.day, day);
  }
  return [...days.keys()]
    .sort()
    .reverse()
    .flatMap(day => {
      const values = days.get(day)!;
      const ordered = values.filter(row => row.reading).sort((a, b) => b.order! - a.order! || a.id.localeCompare(b.id));
      // Merge timed events around the ordered readings. An untimed reading
      // keeps its sequence and is never assigned a fabricated clock time.
      const stops = values
        .filter(row => !row.reading)
        .sort((a, b) => b.time.localeCompare(a.time) || a.id.localeCompare(b.id));
      const result: UsageRow[] = [];
      let index = 0;
      for (const reading of ordered) {
        if (reading.time)
          while (index < stops.length && stops[index]!.time > reading.time) result.push(stops[index++]!);
        result.push(reading);
      }
      return result.concat(stops.slice(index));
    });
}
