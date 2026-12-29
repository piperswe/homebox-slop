import { onBeforeUnmount, type Ref } from "vue";
import { useResizeObserver } from "@vueuse/core";

/**
 * Calls back in the next frame when any of the elements changes size.
 *
 * Measuring or resizing inside the observer's own callback can lay the page out
 * again halfway through, which browsers report as a ResizeObserver loop error.
 */
export function useResizeFrame(targets: Ref<HTMLElement | null | undefined>[], callback: () => void) {
  let frame = 0;
  useResizeObserver(targets, () => {
    frame ||= requestAnimationFrame(() => {
      frame = 0;
      callback();
    });
  });
  onBeforeUnmount(() => cancelAnimationFrame(frame));
}
