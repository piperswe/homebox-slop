/** How long a label whose lookup failed is left alone before it is asked about again. */
export const RETRY_AFTER_MS = 3000;
/** How long an unseen label stays suppressed before returning it to view re-processes it. */
export const FORGET_AFTER_MS = 1500;

/**
 * Keeps the camera from asking about the same label over and over: settled
 * labels stay suppressed while they remain in view (and briefly after leaving),
 * so multiple codes in one frame do not evict each other while panning away
 * from A to B and back to A re-processes A. Labels whose lookup failed back off
 * independently per payload.
 */
export function createScanGuard(now: () => number = Date.now) {
  const missed = new Map<string, number>();
  const failed = new Map<string, number>();
  let session = 0;

  function prune(t: number) {
    for (const [raw, lastSeen] of missed) {
      if (t - lastSeen >= FORGET_AFTER_MS) missed.delete(raw);
    }
    for (const [raw, until] of failed) {
      if (t >= until) failed.delete(raw);
    }
  }

  return {
    /** Expires unseen labels, then refreshes visibility timestamps for codes in the current frame. */
    observe(raws: Iterable<string>) {
      const t = now();
      prune(t);
      for (const raw of raws) {
        if (missed.has(raw)) missed.set(raw, t);
      }
    },
    shouldProcess(raw: string) {
      const t = now();
      prune(t);
      return !missed.has(raw) && !failed.has(raw);
    },
    markMissed: (raw: string) => void missed.set(raw, now()),
    markFailed: (raw: string) => void failed.set(raw, now() + RETRY_AFTER_MS),
    /** A new or closed scanner: forget, and make earlier lookups stale. */
    reset() {
      missed.clear();
      failed.clear();
      session++;
    },
    ticket() {
      const mine = session;
      return () => mine === session;
    },
  };
}
