import { onBeforeCollectionSwitch } from "./use-collections";
import { NavigationFailureType, isNavigationFailure } from "vue-router";
import { pageOf } from "~~/lib/same-page";
import { type QueryFields, type QueryValues, readQuery, writeQuery } from "~~/lib/query-state";

// Safari refuses more than 100 changes of the address in 30 seconds.
const TYPING_PAUSE = 300;

/**
 * Settings of a page, such as its filters and its page number, that its address keeps, so that Back and a copied
 * link bring them back. Changes replace the address: they are not steps that Back goes through one by one.
 *
 * A field named `page` returns to the first page when another setting changes.
 */
export function useQueryState<F extends QueryFields>(fields: F): QueryValues<F> {
  const router = useRouter();
  const { query } = router.currentRoute.value;
  const page = pageOf(router.currentRoute.value);
  const isOpen = () => pageOf(router.currentRoute.value) === page;
  const { tenant } = useGarageContext();
  const state = reactive(readQuery(fields, query)) as QueryValues<F>;

  let reading = false;
  let leaving = false;
  /** Leaving changed the address without the router, which matters only if the page stays open after all. */
  let corrected = false;
  /** The address that a change of the settings asked for, which has nothing new to read. */
  let written = "";
  let timer: ReturnType<typeof setTimeout> | undefined;

  const target = () => {
    const { path, query, hash } = router.currentRoute.value;
    return router.resolve({ path, query: writeQuery(fields, state, query), hash }).fullPath;
  };

  function read() {
    clearTimeout(timer);
    timer = undefined;
    reading = true;
    Object.assign(state, readQuery(fields, router.currentRoute.value.query));
    reading = false;
  }

  async function write() {
    clearTimeout(timer);
    timer = undefined;
    if (leaving || !isOpen()) return;
    const address = target();
    if (address === router.currentRoute.value.fullPath) return;
    written = address;
    try {
      await router.replace(address);
    } finally {
      // It counts for this one change of the address: Back to it later has to be read.
      if (written === address) written = "";
    }
  }

  watch(
    () => ({ ...state }),
    (now, before) => {
      if (reading) return;
      const changed = Object.keys(fields).filter(name => now[name] !== before[name]);
      if (!changed.length) return;
      if ("page" in fields && !changed.includes("page")) Object.assign(state, { page: fields.page!.initial });
      clearTimeout(timer);
      // Several settings can change at once, and only the last address counts.
      timer = setTimeout(() => void write(), changed.some(name => fields[name]!.typed) ? TYPING_PAUSE : 0);
    },
    { flush: "sync" }
  );

  // Back, Forward and links to the same page say what to show, whatever was about to be written.
  watch(
    () => router.currentRoute.value.fullPath,
    fullPath => {
      if (!leaving && isOpen() && fullPath !== written) read();
    },
    { flush: "sync" }
  );

  const clearScoped = () => {
    for (const [name, field] of Object.entries(fields))
      if (field.scoped || name === "page") Object.assign(state, { [name]: field.initial });
  };
  // The page is loaded anew with its address after a switch, so the address must be ready before.
  onBeforeCollectionSwitch(async () => {
    clearScoped();
    await write();
    return true;
  });
  // The collection can also change in place, when the chosen one is gone.
  watch(
    tenant,
    (now, before) => {
      if (now && before && now !== before) clearScoped();
    },
    { flush: "sync" }
  );

  onBeforeRouteLeave((_to, from) => {
    leaving = true;
    if (timer === undefined) return;
    clearTimeout(timer);
    timer = undefined;
    // A navigation now would take the place of the page that is being opened. So the entry that is left is corrected
    // directly. After Back the browser has already moved to another one, which is not ours to change.
    const { history } = router.options;
    if (history.location === from.fullPath) {
      history.replace(target());
      corrected = true;
    }
  });
  function stay() {
    leaving = false;
    if (!corrected) return;
    corrected = false;
    const address = target();
    if (address === router.currentRoute.value.fullPath) router.options.history.replace(address);
    else void write();
  }
  const stops = [
    router.afterEach((to, _from, failure) => {
      if (!failure) {
        corrected = false;
        if (!leaving || pageOf(to) !== page) return;
        // Two steps back can lead to this page again before another one took its place.
        leaving = false;
        read();
      }
      // One that was cancelled made way for another, which says itself how it ends.
      else if (!isNavigationFailure(failure, NavigationFailureType.cancelled)) stay();
    }),
    router.onError(() => {
      if (leaving && isOpen()) stay();
    }),
  ];
  onBeforeUnmount(() => {
    stops.forEach(stop => stop());
    clearTimeout(timer);
  });

  return state;
}
