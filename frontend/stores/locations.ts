import { defineStore } from "pinia";
import type { ItemsApi } from "~~/lib/api/classes/items";
import type { EntitySummary, TreeItem } from "~~/lib/api/types/data-contracts";
import { createScopedLatestGuard } from "~~/lib/latest";

// a pull-to-refresh and the reload after an edit can overlap
const parentsRequest = createScopedLatestGuard();
const childrenRequest = createScopedLatestGuard();
const treeRequest = createScopedLatestGuard();
const activeTree = new WeakMap<object, ReturnType<ItemsApi["getTree"]>>();
const activeChildren = new WeakMap<object, ReturnType<ItemsApi["getLocations"]>>();

export const useLocationStore = defineStore("locations", {
  state: () => ({
    parents: null as EntitySummary[] | null,
    Locations: null as EntitySummary[] | null,
    client: useUserApi(),
    tree: null as TreeItem[] | null,
    treeFailed: false,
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
        const isLatest = parentsRequest(this);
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
    locationsWithArchived(state): EntitySummary[] {
      return state.Locations ?? [];
    },
    allLocations(state): EntitySummary[] {
      return (state.Locations ?? []).filter(location => !location.archived);
    },
  },
  actions: {
    resetForSession() {
      this.generation++;
      this.parents = null;
      this.Locations = null;
      this.tree = null;
      this.treeFailed = false;
      activeTree.delete(this);
      activeChildren.delete(this);
      this.client = useUserApi();
    },
    async ensureLocationsFetched() {
      if (this.Locations !== null) {
        return;
      }

      const generation = this.generation;
      let pending = activeChildren.get(this) ?? this.refreshChildren();
      while (true) {
        await pending;
        if (this.generation !== generation || this.Locations !== null) return;
        const latest = activeChildren.get(this);
        if (!latest || latest === pending) return;
        pending = latest;
      }
    },

    async refreshParents(): ReturnType<ItemsApi["getLocations"]> {
      const isLatest = parentsRequest(this);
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
      const isLatest = childrenRequest(this);
      const generation = this.generation;
      const pending = this.client.items.getLocations({ filterChildren: false, includeArchived: true }).then(result => {
        if (!result.error && generation === this.generation && isLatest()) {
          this.Locations = result.data;
        }
        return result;
      });
      activeChildren.set(this, pending);
      try {
        return await pending;
      } finally {
        if (activeChildren.get(this) === pending) activeChildren.delete(this);
      }
    },

    // Navigation may share a read. Edits and manual refreshes must start a fresh one.
    loadTree() {
      return activeTree.get(this) ?? this.refreshTree();
    },
    async refreshTree(): ReturnType<ItemsApi["getTree"]> {
      const isLatest = treeRequest(this);
      const generation = this.generation;
      const pending = this.client.items.getTree();
      activeTree.set(this, pending);
      try {
        const result = await pending;
        if (result.error || !Array.isArray(result.data)) {
          if (activeTree.get(this) === pending) this.treeFailed = true;
          return { ...result, error: true };
        }
        if (generation === this.generation && isLatest()) {
          this.tree = result.data;
          this.treeFailed = false;
        }
        return result;
      } catch (error) {
        if (activeTree.get(this) === pending) this.treeFailed = true;
        throw error;
      } finally {
        if (activeTree.get(this) === pending) activeTree.delete(this);
      }
    },
  },
});
