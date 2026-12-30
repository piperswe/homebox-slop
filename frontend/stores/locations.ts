import { defineStore } from "pinia";
import type { ItemsApi } from "~~/lib/api/classes/items";
import type { EntitySummary, TreeItem } from "~~/lib/api/types/data-contracts";
import { collectionPending } from "~/composables/use-collections";
import { createScopedLatestGuard } from "~~/lib/latest";
import { noAnswer } from "~~/lib/requests";

// a pull-to-refresh and the reload after an edit can overlap
const parentsRequest = createScopedLatestGuard();
const childrenRequest = createScopedLatestGuard();
const treeRequest = createScopedLatestGuard();
const activeTree = new WeakMap<object, ReturnType<ItemsApi["getTree"]>>();
const activeParents = new WeakMap<object, ReturnType<ItemsApi["getLocations"]>>();
const activeChildren = new WeakMap<object, ReturnType<ItemsApi["getLocations"]>>();

export const useLocationStore = defineStore("locations", {
  state: () => ({
    parents: null as EntitySummary[] | null,
    Locations: null as EntitySummary[] | null,
    client: useUserApi(),
    tree: null as TreeItem[] | null,
    treeFailed: false,
    generation: 0,
    requested: { parents: false, children: false, tree: false },
  }),
  getters: {
    parentLocations(state): EntitySummary[] {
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
      this.requested = { parents: false, children: false, tree: false };
      activeParents.delete(this);
      activeTree.delete(this);
      activeChildren.delete(this);
      this.client = useUserApi();
    },
    async ensureLocationsFetched() {
      const known = this.Locations === null && collectionPending();
      if (known && !(await known)) return;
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

    async loadParents() {
      const known = collectionPending();
      if (known && !(await known)) return;
      return activeParents.get(this) ?? this.refreshParents();
    },
    async refreshRequested() {
      const { parents, children, tree } = this.requested;
      const responses = await Promise.all([
        parents ? this.refreshParents() : null,
        children ? this.refreshChildren() : null,
        tree ? this.refreshTree() : null,
      ]);
      if (responses.some(response => response?.error)) throw new Error("Location refresh failed");
    },
    // Like a first load, a refresh waits until the collection is known.
    async refreshParents(): ReturnType<ItemsApi["getLocations"]> {
      const known = collectionPending();
      if (known && !(await known)) return noAnswer([]);
      this.requested.parents = true;
      const isLatest = parentsRequest(this);
      const generation = this.generation;
      const pending = this.client.items.getLocations({ filterChildren: true });
      activeParents.set(this, pending);
      try {
        const result = await pending;
        if (!result.error && generation === this.generation && isLatest()) this.parents = result.data;
        return result;
      } finally {
        if (activeParents.get(this) === pending) activeParents.delete(this);
      }
    },
    async refreshChildren(): ReturnType<ItemsApi["getLocations"]> {
      const known = collectionPending();
      if (known && !(await known)) return noAnswer([]);
      this.requested.children = true;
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
    async loadTree() {
      const known = collectionPending();
      if (known && !(await known)) return;
      return activeTree.get(this) ?? this.refreshTree();
    },
    async refreshTree(): ReturnType<ItemsApi["getTree"]> {
      const known = collectionPending();
      if (known && !(await known)) return noAnswer([]);
      this.requested.tree = true;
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
