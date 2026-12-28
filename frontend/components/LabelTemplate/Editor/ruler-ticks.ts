import type { RulerUnit } from "./Ruler.vue";

const MM_PER_INCH = 25.4;
const MAX_TICK_INDEX = 1999;

export function rulerTicks(length: number, pixels: number, unit: RulerUnit) {
  if (
    !Number.isFinite(length) ||
    length <= 0 ||
    !Number.isFinite(pixels) ||
    pixels <= 0
  )
    return [];

  const imperial = unit === "imperial";
  const step = imperial ? MM_PER_INCH / 4 : 5;
  const majorEvery = imperial ? 4 : 2;
  const exactEnd = length / step;
  const roundedEnd = Math.round(exactEnd);
  const end =
    Math.abs(exactEnd - roundedEnd) < 1e-10 ? roundedEnd : Math.floor(exactEnd);

  return Array.from(
    { length: Math.min(end, MAX_TICK_INDEX) + 1 },
    (_, index) => {
      const labelled = index % majorEvery === 0;
      return {
        index,
        position: Math.min(1, (index * step) / length) * pixels,
        label: labelled ? String(imperial ? index / 4 : index * step) : "",
        isMajor: index % 2 === 0,
      };
    },
  );
}

export function rulerLabels(ticks: ReturnType<typeof rulerTicks>, pixels: number, vertical: boolean) {
  const labels: { text: string; position: number; index: number }[] = [];
  let spaceUsed = 0;
  for (const tick of ticks) {
    if (!tick.label) continue;
    const size = vertical ? 10 : tick.label.length * 6 + 2;
    if (size > pixels) continue;
    const start = Math.min(tick.position, pixels - size);
    if (start < spaceUsed) continue;
    labels.push({ text: tick.label, position: start + (vertical ? 8 : 1), index: tick.index });
    spaceUsed = start + size;
  }
  return labels;
}
