import { defineStore } from "pinia";
import type { EntityTypeSummary } from "~~/lib/api/types/data-contracts";
import { collectionPending } from "~/composables/use-collections";
import { createScopedLatestGuard } from "~~/lib/latest";

// a pull-to-refresh and the reload after an edit can overlap
const typesRequest = createScopedLatestGuard();

export const useEntityTypeStore = defineStore("entityTypes", {
  state: () => ({
    types: null as EntityTypeSummary[] | null,
    client: useUserApi(),
    refreshPromise: null as Promise<void> | null,
    generation: 0,
    sessionGeneration: 0,
  }),
  getters: {
    allTypes(state): EntityTypeSummary[] {
      return state.types ?? [];
    },
    locationTypes(state): EntityTypeSummary[] {
      return (state.types ?? []).filter(t => t.isLocation);
    },
    itemTypes(state): EntityTypeSummary[] {
      return (state.types ?? []).filter(t => !t.isLocation);
    },
  },
  actions: {
    resetForSession() {
      this.sessionGeneration++;
      this.generation++;
      this.types = null;
      this.refreshPromise = null;
      this.client = useUserApi();
    },
    async ensureFetched() {
      const known = this.types === null && collectionPending();
      if (known && !(await known)) return;
      if (this.types !== null) return;
      const generation = this.generation;
      const sessionGeneration = this.sessionGeneration;

      if (this.refreshPromise === null) {
        this.refreshPromise = this.refresh().finally(() => {
          if (generation === this.generation) this.refreshPromise = null;
        });
      }

      try {
        await this.refreshPromise;
      } catch (error) {
        if (this.types === null) throw error;
      }
      if (sessionGeneration === this.sessionGeneration && generation !== this.generation) await this.ensureFetched();
    },

    // A ZIP restore replaces type IDs. Invalidate earlier requests even if the
    // new request fails, so an obsolete ID never becomes selectable again.
    async reloadAfterImport() {
      this.generation++;
      this.types = null;
      this.refreshPromise = null;
      await this.ensureFetched();
    },

    // Always asks again: a request already on its way may predate the edit that
    // the caller wants to see.
    async refresh() {
      // A refresh asked for before the collection is known waits like a first load does.
      const known = collectionPending();
      if (known && !(await known)) return;
      const isLatest = typesRequest(this);
      const generation = this.generation;
      const result = await this.client.entityTypes.getAll();
      if (generation !== this.generation) return;
      if (result.error) throw result.error;
      if (generation === this.generation && isLatest()) {
        this.types = result.data ?? [];
      }
    },

    findById(id: string) {
      return (this.types ?? []).find(t => t.id === id) ?? null;
    },
  },
});

export default useEntityTypeStore;
