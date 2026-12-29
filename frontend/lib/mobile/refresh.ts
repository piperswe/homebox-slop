import { createSerialQueue } from "../serial-queue";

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

/**
 * A RefreshHandler for data held in a ref. `key` names what is being loaded. A
 * response is dropped if the key changed meanwhile, or if `dispose` was called:
 * the request outlives its page, whose ref may by then be shared with another.
 * It is also dropped if the data was replaced while it loaded, say by the reload
 * after an edit, which a slower answer from before the edit must not undo.
 * `settled` resolves once the page's own load of this data is idle: one already
 * on its way would otherwise land afterwards and put older data back.
 * `ownLoads` counts the loads the page has started itself. One that starts after
 * this request is newer, so the answer to this one, also a failure, is dropped.
 * `load` is told whether its answer still counts, for whatever else it changes.
 */
export function createDataRefresh<T>(
  target: { value: T },
  load: (current: () => boolean) => Promise<T>,
  key: () => unknown = () => null,
  settled: () => Promise<unknown> = async () => {},
  ownLoads: () => number = () => 0
) {
  let disposed = false;
  const queue = createSerialQueue();

  return {
    handler() {
      return queue.run(async () => {
        if (disposed) return;
        const before = key();
        await settled();
        if (disposed || key() !== before) return;
        const shown = target.value;
        const loads = ownLoads();
        const current = () => !disposed && key() === before && ownLoads() === loads;
        try {
          const value = await load(current);
          if (current() && target.value === shown) target.value = value;
        } catch (error) {
          if (ownLoads() === loads) throw error;
        }
      });
    },
    dispose() {
      disposed = true;
    },
  };
}
