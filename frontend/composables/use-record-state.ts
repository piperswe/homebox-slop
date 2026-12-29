import { createRefusalMemory, isRecordId, recordFailure, type RecordFailure } from "~~/lib/record-state";

interface Options {
  validId?: (id: string) => boolean;
  /** False once the collection or session this page was opened in is no longer the current one. */
  scopeCurrent?: Readonly<Ref<boolean>>;
  /** Names the collection and session, on a page that stays open when they change. */
  scope?: () => string;
}

type RecordResponse = Parameters<ReturnType<typeof createRefusalMemory>["check"]>[1];

/**
 * What a record's page shows while it has no record: that it is loading, that there
 * is no such record, or that it could not be loaded.
 */
export function useRecordState({ validId = isRecordId, scopeCurrent, scope }: Options = {}) {
  const refusals = createRefusalMemory();
  const key = (id: string) => JSON.stringify([scope?.() ?? "", id]);
  const failure = ref<RecordFailure | null>(null);
  function loading() {
    failure.value = null;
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
        const response = await request();
        return signal?.aborted ? null : refusals.check(asked, response);
      } catch {
        return null;
      }
    },
    /** The same for a response that the page got in another way. */
    checked: <T extends RecordResponse>(id: string, response: T) => refusals.check(key(id), response),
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
