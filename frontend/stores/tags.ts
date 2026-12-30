import { defineStore } from "pinia";
import type { TagsApi } from "~~/lib/api/classes/tags";
import type { TagOut, TagSummary } from "~~/lib/api/types/data-contracts";
import { collectionPending } from "~/composables/use-collections";
import { createLatestGuard } from "~~/lib/latest";
import { compareNames } from "~~/lib/list-controls";

// a pull-to-refresh and the reload after an edit can overlap
const tagsRequest = createLatestGuard();

const noAnswer = () => ({
  status: 0,
  error: true,
  data: [],
  response: Response.error(),
  networkError: false,
  fromCache: false,
});

export const useTagStore = defineStore("tags", {
  state: () => ({
    allTags: null as TagOut[] | null,
    client: useUserApi(),
    refreshAllTagsPromise: null as Promise<void> | null,
    generation: 0,
    failed: false,
  }),
  getters: {
    /**
     * tags represents the tags that are currently in the store. The store is
     * synched with the server by intercepting the API calls and updating on the
     * response.
     */
    tags(state): TagOut[] {
      return state.allTags ?? [];
    },
  },
  actions: {
    resetForSession() {
      this.generation++;
      this.allTags = null;
      this.refreshAllTagsPromise = null;
      this.failed = false;
      this.client = useUserApi();
    },
    async ensureAllTagsFetched() {
      const known = this.allTags === null && collectionPending();
      if (known && !(await known)) return;
      if (this.allTags !== null) {
        return;
      }

      const generation = this.generation;
      if (this.refreshAllTagsPromise === null) {
        this.refreshAllTagsPromise = this.refresh()
          .then(() => {})
          .finally(() => {
            if (generation === this.generation) this.refreshAllTagsPromise = null;
          });
      }
      await this.refreshAllTagsPromise;
    },
    async refresh(live = false, signal?: AbortSignal): ReturnType<TagsApi["getAll"]> {
      // A refresh asked for before the collection is known waits like a first load does.
      const known = collectionPending();
      // Whatever the session that ended wanted, there is no answer for it.
      if (known && !(await known)) return noAnswer();
      const isLatest = tagsRequest();
      const generation = this.generation;
      const result = await this.client.tags.getAll(live, signal);
      if (result.error || !Array.isArray(result.data)) {
        if (!signal?.aborted && generation === this.generation && this.allTags === null) this.failed = true;
        return result;
      }

      if (!signal?.aborted && !(live && result.fromCache) && generation === this.generation && isLatest()) {
        this.allTags = result.data;
        this.failed = false;
      }
      return result;
    },
    getAncestors(tags: string[]) {
      if (this.allTags === null) {
        return [];
      }

      // recursively find all ancestors of all input tags
      const toCheck = [this.allTags.filter(t => tags.includes(t.id))];
      const ancestors: TagOut[] = [];

      while (toCheck.length > 0) {
        const next = toCheck.pop();
        if (next === undefined) {
          break;
        }
        for (const tag of next) {
          if (ancestors.includes(tag)) {
            continue;
          }
          ancestors.push(tag);
          toCheck.push(this.allTags.filter(t => t.id === tag.parentId));
        }
      }

      // filter out tags from ancestors
      return ancestors.filter(t => !tags.includes(t.id));
    },
    withAncestors(tags: TagOut[] | TagSummary[]) {
      if (!tags) {
        return [];
      }
      const ancestors = this.getAncestors(tags.map(t => t.id)).map(t => ({ ...t, ancestors: true }));

      return [...tags.map(t => ({ ...t, ancestors: false })), ...ancestors].sort((a, b) =>
        compareNames(a.name, b.name)
      );
    },
  },
});
