import { defineStore } from "pinia";
import type { ItemsApi } from "~~/lib/api/classes/items";
import type { EntitySummary, TreeItem } from "~~/lib/api/types/data-contracts";
import { createLatestGuard } from "~~/lib/latest";

// a pull-to-refresh and the reload after an edit can overlap
const parentsRequest = createLatestGuard();
const childrenRequest = createLatestGuard();
const treeRequest = createLatestGuard();

export const useLocationStore = defineStore("locations", {
  state: () => ({
    parents: null as EntitySummary[] | null,
    Locations: null as EntitySummary[] | null,
    client: useUserApi(),
    tree: null as TreeItem[] | null,
    refreshLocationsPromise: null as Promise<void> | null,
    generation: 0,
  }),
  getters: {
    /**
     * locations represents the locations that are currently in the store. The store is
     * synched with the server by intercepting the API calls and updating on the
     * response
     */
    parentLocations(state): EntitySummary[] {
      if (state.parents === null) {
        const isLatest = parentsRequest();
        const generation = this.generation;
        this.client.items.getLocations({ filterChildren: true }).then(result => {
          if (result.error) {
            console.error(result.error);
            return;
          }

          if (generation === this.generation && isLatest()) {
            this.parents = result.data;
          }
        });
      }
      return state.parents ?? [];
    },
    allLocations(state): EntitySummary[] {
      return state.Locations ?? [];
    },
  },
  actions: {
    resetForSession() {
      this.generation++;
      this.parents = null;
      this.Locations = null;
      this.tree = null;
      this.refreshLocationsPromise = null;
      this.client = useUserApi();
    },
    async ensureLocationsFetched() {
      if (this.Locations !== null) {
        return;
      }

      const generation = this.generation;
      if (this.refreshLocationsPromise === null) {
        this.refreshLocationsPromise = this.refreshChildren()
          .then(() => {})
          .finally(() => {
            if (generation === this.generation) this.refreshLocationsPromise = null;
          });
      }
      await this.refreshLocationsPromise;
    },
    async refreshParents(): ReturnType<ItemsApi["getLocations"]> {
      const isLatest = parentsRequest();
      const generation = this.generation;
      const result = await this.client.items.getLocations({ filterChildren: true });
      if (result.error) {
        return result;
      }

      if (generation === this.generation && isLatest()) {
        this.parents = result.data;
      }
      return result;
    },
    async refreshChildren(): ReturnType<ItemsApi["getLocations"]> {
      const isLatest = childrenRequest();
      const generation = this.generation;
      const result = await this.client.items.getLocations({ filterChildren: false });
      if (result.error) {
        return result;
      }

      if (generation === this.generation && isLatest()) {
        this.Locations = result.data;
      }
      return result;
    },
    async refreshTree(): ReturnType<ItemsApi["getTree"]> {
      const isLatest = treeRequest();
      const generation = this.generation;
      const result = await this.client.items.getTree();
      if (result.error) {
        return result;
      }

      if (generation === this.generation && isLatest()) {
        this.tree = result.data;
      }
      return result;
    },
  },
});
