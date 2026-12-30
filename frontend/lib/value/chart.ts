// The geometry of the value history chart. No Vue in here.
import { dateOrEmpty } from "../overview/dates";
import type { ValueSnapshot } from "../api/types/data-contracts";

export type ChartPoint = { x: number; y: number; snapshot: ValueSnapshot };
export type ChartSegment = {
  from: ChartPoint;
  to: ChartPoint;
  /** Both ends follow the rules of today, so that the difference between them is one in value. */
  comparable: boolean;
};
export type ValueChart = {
  points: ChartPoint[];
  segments: ChartSegment[];
  /** Amounts for the lines across, the lowest first. */
  ticks: { value: number; y: number }[];
};
type Box = { width: number; height: number; top: number; right: number; bottom: number; left: number };

/** Round amounts from the lowest to the highest value, with 0 always among them. */
export function niceTicks(low: number, high: number, wanted = 3): number[] {
  const [min, max] = [Math.min(0, low), Math.max(0, high)];
  if (min === max) return [0];
  const rough = (max - min) / wanted;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = [1, 2, 5, 10].map(n => n * power).find(n => n >= rough)!;
  const ticks: number[] = [];
  for (let i = Math.floor(min / step); i <= Math.ceil(max / step); i++) ticks.push(Number((i * step).toPrecision(12)));
  return ticks;
}

/** Null when fewer than two days have a total, which makes no line. */
export function valueChart(history: ValueSnapshot[], box: Box): ValueChart | null {
  const days = history
    .map(snapshot => ({ snapshot, day: Date.parse(dateOrEmpty(snapshot.date)) }))
    .filter(({ day }) => Number.isFinite(day))
    .sort((a, b) => a.day - b.day)
    // A day without a total has no point, and no line runs over it.
    .map((entry, order) => ({ ...entry, order }))
    .filter(({ snapshot }) => Number.isFinite(snapshot.total));
  const [first, last] = [days[0], days.at(-1)];
  if (!first || !last || first.day === last.day) return null;

  const totals = days.map(({ snapshot }) => snapshot.total);
  const ticks = niceTicks(Math.min(...totals), Math.max(...totals));
  const [low, high] = [ticks[0]!, ticks.at(-1)!];
  const plot = { width: box.width - box.left - box.right, height: box.height - box.top - box.bottom };
  // A history of nothing but 0 is a line along the bottom.
  const y = (value: number) => box.top + plot.height * (high === low ? 1 : (high - value) / (high - low));
  const points = days.map(({ snapshot, day }) => ({
    x: box.left + (plot.width * (day - first.day)) / (last.day - first.day),
    y: y(snapshot.total),
    snapshot,
  }));
  return {
    points,
    segments: points.slice(1).flatMap((to, i) => {
      const from = points[i]!;
      if (days[i + 1]!.order - days[i]!.order > 1) return [];
      return [{ from, to, comparable: from.snapshot.basis === "value" && to.snapshot.basis === "value" }];
    }),
    ticks: ticks.map(value => ({ value, y: y(value) })),
  };
}

/** The point whose day is closest to a place on the x axis. */
export function nearestPoint(points: ChartPoint[], x: number): number {
  let best = 0;
  points.forEach((point, i) => {
    if (Math.abs(point.x - x) < Math.abs(points[best]!.x - x)) best = i;
  });
  return best;
}
