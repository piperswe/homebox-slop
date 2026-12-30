import { pageOf } from "~~/lib/same-page";
import { newUUID } from "~~/lib/uuid";

/** Where each entry of the history was left, by the name that its state got. */
const left = new Map<string, number>();
const NAME = "scrollReturn";

/** The entry that is open. A new one has no name yet, so it never takes over the position of another. */
function entryName(): string {
  const { state } = window.history;
  if (typeof state?.[NAME] === "string") return state[NAME];
  const name = newUUID();
  window.history.replaceState({ ...state, [NAME]: name }, "");
  return name;
}

/** The router and the parts of a page that measure themselves can still move it for so long. */
const SETTLE = 1000;

/**
 * Brings Back to where the page was left, for a page whose content arrives after it has opened. Every page opens at
 * its top, and one that is still short cannot go further down.
 *
 * Whoever moves the page before the content is there, stays where they are.
 */
export function useScrollReturn(ready: () => unknown) {
  const router = useRouter();
  const { hooks } = useNuxtApp();
  const page = pageOf(router.currentRoute.value);
  const moves = ["wheel", "touchmove", "pointerdown", "keydown"];
  let entry = "";
  /** Not there yet, so where the page is now says nothing about where it was left. */
  let pending = false;
  let end = () => {};

  function arrive() {
    end();
    entry = entryName();
    const top = left.get(entry);
    if (top === undefined) return;
    pending = true;
    let until = 0;
    let frame = 0;
    const follow = () => {
      if (Math.abs(window.scrollY - top) > 1) window.scrollTo({ top, behavior: "instant" });
      if (performance.now() < until) frame = requestAnimationFrame(follow);
      else end();
    };
    const start = () => {
      if (!ready()) return;
      until = performance.now() + SETTLE;
      cancelAnimationFrame(frame);
      follow();
    };
    const stopHook = hooks.hook("page:finish", start);
    const stopWatch = watch(() => !!ready(), start, { flush: "post" });
    end = () => {
      end = () => {};
      pending = false;
      cancelAnimationFrame(frame);
      stopHook();
      stopWatch();
      for (const name of moves) window.removeEventListener(name, stopMoving);
    };
    const stopMoving = () => end();
    for (const name of moves) window.addEventListener(name, stopMoving, { passive: true });
    void nextTick(start);
  }
  arrive();

  // After Back the browser has moved to another entry already, so its state is not asked again.
  const leave = () => {
    if (!pending) left.set(entry, window.scrollY);
  };
  onBeforeRouteLeave(leave);
  onBeforeRouteUpdate(leave);
  const stop = router.afterEach((to, _from, failure) => {
    if (failure) return;
    if (pageOf(to) !== page) end();
    // Another entry of this same page: from a link to it, or by two steps back before the page between them opened.
    else if (entryName() !== entry) arrive();
  });
  onScopeDispose(() => {
    stop();
    end();
  });
}
