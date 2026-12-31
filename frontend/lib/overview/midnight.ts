import { msUntilTomorrow, msUntilTomorrowIn } from "./dates";

/** Calls back just after the next midnight, of the browser or of a time zone, until disposed of. */
export function midnightTimer(callback: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let disposed = false;
  return {
    schedule(timeZone?: string) {
      if (disposed) return;
      clearTimeout(timer);
      const now = new Date();
      const wait = timeZone ? msUntilTomorrowIn(timeZone, now) : msUntilTomorrow(now);
      // A second late, so that an early timer still lands in the new day.
      timer = setTimeout(callback, wait + 1000);
    },
    dispose() {
      disposed = true;
      clearTimeout(timer);
    },
  };
}
