import { isRecordId, recordFailure, type RecordFailure } from "~~/lib/record-state";

interface Options {
  validId?: (id: string) => boolean;
  /** False once the collection or session this page was opened in is no longer the current one. */
  scopeCurrent?: Readonly<Ref<boolean>>;
}

/**
 * What a record's page shows while it has no record: that it is loading, that there
 * is no such record, or that it could not be loaded.
 */
export function useRecordState({ validId = isRecordId, scopeCurrent }: Options = {}) {
  const failure = ref<RecordFailure | null>(null);
  function loading() {
    failure.value = null;
  }
  return {
    state: computed(() => (scopeCurrent?.value === false ? "failed" : (failure.value ?? "loading"))),
    loading,
    /** The response to the page's own load, or null without one, also for an id that cannot exist. */
    async read<T>(id: string, request: () => Promise<T>): Promise<T | null> {
      loading();
      if (!validId(id)) return null;
      try {
        return await request();
      } catch {
        return null;
      }
    },
    /** Call with the response that did not contain the record; null if there was none. */
    lost(id: string, response: { status?: number; networkError?: boolean } | null) {
      failure.value = recordFailure(response, validId(id));
    },
    /** For "Try again". A page whose collection changed under it has to be opened anew. */
    retry(refresh: () => unknown) {
      if (scopeCurrent?.value === false) reloadNuxtApp({ force: true });
      else void refresh();
    },
  };
}
