/**
 * Reloads one piece of a page. It assigns new data only on success, keeps what is
 * on screen otherwise, and throws to report the failure.
 */
export type RefreshHandler = () => Promise<unknown>;

export function createRefreshRegistry() {
  const handlers = new Set<RefreshHandler>();

  return {
    register(handler: RefreshHandler) {
      handlers.add(handler);
      return () => {
        handlers.delete(handler);
      };
    },
    /** Runs every handler; false if any of them failed. */
    async run(): Promise<boolean> {
      const results = await Promise.allSettled([...handlers].map(async handler => handler()));
      return results.every(result => result.status === "fulfilled");
    },
  };
}
