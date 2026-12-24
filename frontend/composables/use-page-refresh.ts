import type { Ref } from "vue";
import { createRefreshRegistry, type RefreshHandler } from "~~/lib/mobile/refresh";

const registry = createRefreshRegistry();

/** Runs what the mounted page registered; false if any part failed. */
export function runPageRefresh() {
  return registry.run();
}

/**
 * Reloads part of the current page on pull-to-refresh, for as long as the calling
 * component lives. See RefreshHandler for the contract.
 */
export function onPageRefresh(handler: RefreshHandler) {
  onScopeDispose(registry.register(handler));
}

/** The data of an API response, throwing where the response reports an error. */
export function unwrap<T>(response: { data: T; error?: unknown }): T {
  if (response.error) {
    throw new Error("request failed");
  }
  return response.data;
}

/**
 * onPageRefresh for data held in a ref. `key` names what is being loaded, so a
 * response arriving after the page moved on to something else is dropped.
 */
export function onDataRefresh<T>(target: Ref<T>, load: () => Promise<T>, key: () => unknown = () => null) {
  onPageRefresh(async () => {
    const before = key();
    const value = await load();
    if (key() === before) {
      target.value = value;
    }
  });
}
