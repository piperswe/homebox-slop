import {
  createRefusalMemory,
  isRecordId,
  recordFailure,
  type RecordFailure,
  type RecordResponse,
} from "~~/lib/record-state";
import { networkOnly } from "./use-connectivity";

interface Options {
  validId?: (id: string) => boolean;
  /** False once the collection or session this page was opened in is no longer the current one. */
  scopeCurrent?: Readonly<Ref<boolean>>;
  /** Names the collection and session, on a page that stays open when they change. */
  scope?: () => string;
  /** Whether this is the record with that id. */
  isRecord?: (data: unknown, id: string) => boolean;
}

const hasId = (data: unknown, id: string) => (data as { id?: unknown } | null | undefined)?.id === id;

/**
 * What a record's page shows while it has no record: that it is loading, that there
 * is no such record, or that it could not be loaded.
 */
export function useRecordState({ validId = isRecordId, scopeCurrent, scope, isRecord = hasId }: Options = {}) {
  const refusals = createRefusalMemory();
  const key = (id: string) => JSON.stringify([scope?.() ?? "", id]);
  const failure = ref<RecordFailure | null>(null);
  function loading() {
    failure.value = null;
  }
  /**
   * Once the server has refused a record, only its own answer will do, not a kept copy.
   * `request` has to start the request at once.
   */
  function ask<T>(id: string, request: () => Promise<T>): Promise<T> {
    return refusals.last(key(id)) ? networkOnly(request) : request();
  }
  return {
    state: computed(() => (scopeCurrent?.value === false ? "failed" : (failure.value ?? "loading"))),
    loading,
    /**
     * The response to the page's own load, or null without one, also for an id that
     * cannot exist and once `signal` says that a newer load has taken its place.
     */
    async read<T extends RecordResponse>(
      id: string,
      request: () => Promise<T>,
      signal?: AbortSignal
    ): Promise<T | null> {
      loading();
      if (!validId(id)) return null;
      const asked = key(id);
      try {
        const response = await ask(id, request);
        return signal?.aborted ? null : refusals.check(asked, response, data => isRecord(data, id));
      } catch {
        return null;
      }
    },
    /** The two halves of `read`, for a page that makes its requests in another way. */
    ask,
    checked: <T extends RecordResponse>(id: string, response: T) =>
      refusals.check(key(id), response, data => isRecord(data, id)),
    /** Call with the response that did not contain the record; null if there was none. */
    lost(id: string, response: { status?: number; networkError?: boolean } | null) {
      const last = !response || response.networkError ? refusals.last(key(id)) : null;
      failure.value = recordFailure(last ?? response, validId(id));
    },
    /** For "Try again". A page whose collection changed under it has to be opened anew. */
    retry(refresh: () => unknown) {
      if (scopeCurrent?.value === false) reloadNuxtApp({ force: true });
      else void refresh();
    },
  };
}
