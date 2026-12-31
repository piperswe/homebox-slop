import type { RouteLocationNormalized } from "vue-router";

/** One page, however its address is spelled: /value and /value/ are the same to the router, which then keeps it open. */
export function pageOf(route: Pick<RouteLocationNormalized, "matched" | "params">): string {
  return JSON.stringify([route.matched.at(-1)?.path, route.params]);
}
