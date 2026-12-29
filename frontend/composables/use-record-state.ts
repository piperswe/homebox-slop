import { isRecordId, recordFailure, type RecordFailure } from "~~/lib/record-state";

/**
 * What a record's page shows while it has no record: that it is loading, that there
 * is no such record, or that it could not be loaded.
 */
export function useRecordState(validId: (id: string) => boolean = isRecordId) {
  const failure = ref<RecordFailure | null>(null);
  return {
    state: computed(() => failure.value ?? "loading"),
    loading() {
      failure.value = null;
    },
    /** Call with the response that did not contain the record; null if there was none. */
    lost(id: string, response: { status?: number; networkError?: boolean } | null) {
      failure.value = recordFailure(response, validId(id));
    },
  };
}
