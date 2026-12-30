import { useResizeObserver } from "@vueuse/core";

/**
 * Keeps an element at the top of the view while what is above it still loads.
 * Stops as soon as the reader does something, or after a few seconds.
 */
export function useKeepInView() {
  const target = shallowRef<HTMLElement>();
  let timer: ReturnType<typeof setTimeout> | undefined;
  function stop() {
    clearTimeout(timer);
    target.value = undefined;
  }
  useResizeObserver(
    () => target.value?.closest<HTMLElement>("[role=tabpanel]"),
    () => target.value?.scrollIntoView({ block: "start" })
  );
  for (const event of ["wheel", "touchstart", "pointerdown", "keydown"] as const)
    useEventListener(event, stop, { passive: true, capture: true });
  onScopeDispose(stop);
  return (element: HTMLElement) => {
    stop();
    target.value = element;
    timer = setTimeout(stop, 3000);
  };
}
