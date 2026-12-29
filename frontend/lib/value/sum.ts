/**
 * Adds amounts exactly and rounds once, at the end, so a total is the same on
 * every page whatever order its items were added in. Add the items themselves,
 * never subtotals that were already rounded. The backend's ValueSum gives the
 * same results; both are tested against exact_sums.json.
 *
 * This is Shewchuk's error-free summation, as in Python's math.fsum: `partials`
 * holds non-overlapping parts, smallest first, whose sum is exact.
 */
export function exactSum(values: Iterable<number | null | undefined>): number {
  const partials: number[] = [];
  for (const value of values) {
    if (typeof value !== "number" || !Number.isFinite(value)) continue;
    let x = value;
    let kept = 0;
    for (let y of partials) {
      if (Math.abs(x) < Math.abs(y)) [x, y] = [y, x];
      const high = x + y;
      const low = y - (high - x);
      if (low) partials[kept++] = low;
      x = high;
    }
    partials.length = kept;
    partials.push(x);
  }

  let sum = partials.pop() ?? 0;
  let rest = 0;
  while (partials.length > 0 && !rest) {
    const x = sum;
    const y = partials.pop()!;
    sum = x + y;
    rest = y - (sum - x);
  }
  // What is left can tip a rounding that landed exactly half way.
  const next = partials.at(-1) ?? 0;
  if ((rest < 0 && next < 0) || (rest > 0 && next > 0)) {
    const twice = rest * 2;
    const rounded = sum + twice;
    if (twice === rounded - sum) sum = rounded;
  }
  return sum;
}

/** A total to show: null when there are amounts but none is known. The total of nothing is 0. */
export function knownSum(values: (number | null | undefined)[]): number | null {
  return values.length && values.every(value => value == null) ? null : exactSum(values);
}
