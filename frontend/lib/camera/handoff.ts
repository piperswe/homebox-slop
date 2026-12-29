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
  let revision = 0;

  function collect(pending: void | Promise<void>) {
    drained = Promise.allSettled([drained, pending]).then(() => {});
    return drained;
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
      capture = owner;
      if (!scanning.value) owner.resume();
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
        capture?.resume();
      });
      return cleanup;
    },
  };
}

export const scannerCamera = createCameraHandoff();
