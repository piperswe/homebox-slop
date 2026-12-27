/**
 * Explicit refreshes (including server events) supersede old requests.
 * Polls must not supersede a still-running refresh: if requests are slower
 * than the polling interval, that would discard every result indefinitely.
 */
export function createRefreshGate() {
  let version = 0;
  let pending: number | null = null;

  return {
    async run(refresh: (isCurrent: () => boolean) => Promise<void>, polling = false) {
      if (polling && pending !== null) return;
      const mine = ++version;
      pending = mine;
      try {
        await refresh(() => mine === version);
      } finally {
        if (pending === mine) pending = null;
      }
    },
    invalidate() {
      version++;
      pending = null;
    },
  };
}
