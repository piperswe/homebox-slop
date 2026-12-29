import { readonly, ref } from "vue";

interface CameraOwner {
  pause: () => void | Promise<void>;
  resume: () => void;
}

/** Serializes camera handoff between a page with its own camera and the scanner dialog over it. */
export function createCameraHandoff() {
  const scanning = ref(false);
  const navigating = ref(false);
  let capture: CameraOwner | undefined;
  let drained = Promise.resolve();
  let draining = 0;
  let revision = 0;

  function collect(pending: void | Promise<void>) {
    if (!pending) return drained;
    draining++;
    drained = Promise.allSettled([drained, pending]).then(() => {
      draining--;
    });
    return drained;
  }

  /** Gives the page its camera once no earlier request for one is still being answered. */
  async function resume() {
    const owner = capture;
    const mine = revision;
    while (draining) await drained;
    if (owner && owner === capture && mine === revision && !scanning.value) owner.resume();
  }

  return {
    scanning: readonly(scanning),
    navigating: readonly(navigating),
    async runNavigation(navigate: () => Promise<unknown>) {
      navigating.value = true;
      try {
        await navigate();
      } finally {
        navigating.value = false;
      }
    },
    register(owner: CameraOwner) {
      // The next page can be there before the one it replaces is gone.
      if (capture) void collect(capture.pause());
      capture = owner;
      if (!scanning.value) void resume();
      return () => {
        if (capture === owner) capture = undefined;
        return collect(owner.pause());
      };
    },
    enter() {
      revision++;
      scanning.value = true;
      return collect(capture?.pause());
    },
    leave(pending: void | Promise<void>, navigation?: Promise<void>) {
      const closing = ++revision;
      const cleanup = collect(pending);
      void Promise.allSettled([cleanup, navigation]).then(() => {
        if (closing !== revision) return;
        scanning.value = false;
        void resume();
      });
      return cleanup;
    },
  };
}

export const scannerCamera = createCameraHandoff();
