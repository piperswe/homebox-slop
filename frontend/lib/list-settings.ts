export const PAGE_SIZES = [12, 24, 48, 96, 200, 500];

/** Choices for how long a list must be to get the A–Z jump rail; 0 is never. */
export const RAIL_THRESHOLDS = [0, 10, 25, 50, 100];

export const DEFAULT_RAIL_THRESHOLD = 25;

export function alphabetRailThreshold(value: unknown): number {
  return typeof value === "number" && Number.isInteger(value) && value >= 0 ? value : DEFAULT_RAIL_THRESHOLD;
}

export function showAlphabetRail(count: number, threshold: unknown): boolean {
  const value = alphabetRailThreshold(threshold);
  return value > 0 && count >= value;
}
