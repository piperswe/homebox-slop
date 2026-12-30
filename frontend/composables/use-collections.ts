import { ref, computed, onScopeDispose } from "vue";
import { useUserApi } from "~/composables/use-api";
import { useViewPreferences } from "~/composables/use-preferences";
import { useRoute, navigateTo } from "#imports";

export type CollectionSummary = {
  id: string;
  name: string;
};

const collections = ref<CollectionSummary[]>([]);
const selectedId = ref<string | null>(null);
const refreshing = ref(false);
let generation = 0;
const validatedOwner = ref<string | null>(null);
const liveMemberships = ref(false);
const selectionRevision = ref(0);
let loading: Promise<void> | null = null;
// Whether this session has tried to find out which collection is open.
let tried = false;

type SwitchGuard = () => boolean | Promise<boolean>;
const switchGuards = new Set<SwitchGuard>();

/**
 * Lets work that is not a page have a say before the collection changes.
 * Returning false keeps the current collection. Call the result when the work is done.
 */
export function guardCollectionSwitch(guard: SwitchGuard) {
  switchGuards.add(guard);
  return () => void switchGuards.delete(guard);
}

/** The same for a page with unsaved work, for as long as it is open. */
export function onBeforeCollectionSwitch(guard: SwitchGuard) {
  onScopeDispose(guardCollectionSwitch(guard));
}

/** Asks every open page whether the collection may change. */
export async function mayIssueCollectionSwitch() {
  for (const guard of [...switchGuards]) if (!(await guard())) return false;
  return true;
}

/** Has the current user's membership list actually validated this tab's selection? */
export function hasValidatedCollectionSelection(owner: string, selection: string | null) {
  return (
    validatedOwner.value === owner &&
    selectedId.value === selection &&
    (selection === null ? collections.value.length === 0 : collections.value.some(c => c.id === selection))
  );
}

export function hasLiveCollectionSelection(owner: string, selection: string | null) {
  return liveMemberships.value && hasValidatedCollectionSelection(owner, selection);
}

/**
 * What to wait for before asking for the lists of a collection, or null. Without a name the server
 * would answer for the default collection of that moment, and nobody could tell which one that was.
 * Resolves to false when the session ended meanwhile. If it cannot be found out, the lists are asked
 * for anyway, for example to get the copies kept for offline use.
 */
export function collectionPending(): Promise<boolean> | null {
  if (tried || useViewPreferences().value.collectionId) return null;
  const requestGeneration = generation;
  return (loading ?? useCollections().load()).then(() => requestGeneration === generation);
}

export function resetCollections() {
  loading = null;
  tried = false;
  generation++;
  validatedOwner.value = null;
  liveMemberships.value = false;
  selectionRevision.value++;
  collections.value = [];
  selectedId.value = null;
  refreshing.value = false;
}

export const useCollections = () => {
  const load = () => {
    if (loading) {
      console.debug("[useCollections] Load already in progress, joining");
      return loading;
    }
    const current = find().finally(() => {
      if (loading === current) loading = null;
    });
    return (loading = current);
  };

  const find = async () => {
    if (window.location.pathname.replace(/\/$/, "") === useAppBase().replace(/\/$/, "")) {
      console.debug("[useCollections] On root path '/', skipping load");
      return;
    }

    refreshing.value = true;
    liveMemberships.value = false;
    const requestGeneration = generation;
    console.debug("[useCollections] Starting load");

    try {
      // Account endpoints must still work if our previous tenant was removed.
      const api = useUserApi(null);
      const prefs = useViewPreferences();
      const requestPreference = prefs.value.collectionId ?? null;

      console.debug("[useCollections] Fetching current user");
      const { data: userResp, error: userError, fromCache: cachedUser } = await api.user.self();
      const user = userResp?.item;
      console.debug("[useCollections] User loaded", { userId: user?.id, defaultGroupId: user?.defaultGroupId });

      console.debug("[useCollections] Fetching all groups");
      const { data: allGroups, error: groupsError, fromCache: cachedGroups } = await api.group.getAll();

      // A failed load says nothing about which collections exist, and neither does an
      // answer that broke off halfway. Acting on it would drop the selected one.
      const unreadable = allGroups != null && !Array.isArray(allGroups);
      if (requestGeneration !== generation || userError || groupsError || unreadable || !user?.id) {
        return;
      }
      const available = Array.isArray(allGroups)
        ? (allGroups as Array<{ id: string; name: string }>).map(g => ({ id: g.id, name: g.name }))
        : [];

      collections.value = available;
      console.debug("[useCollections] Collections loaded", {
        count: collections.value.length,
        collections: collections.value,
      });

      try {
        const route = useRoute();
        if (collections.value.length === 0) {
          console.warn("[useCollections] No collections available for user");
          if (import.meta.client && route.path !== "/no-collections" && route.path !== "/") {
            console.log("[useCollections] Navigating to /no-collections (no available collections)");
            void navigateTo("/no-collections");
          }
        }
      } catch (e) {
        console.error("[useCollections] Navigation error:", e);
      }

      const prefId = prefs.value.collectionId ?? null;
      if (prefId !== requestPreference) selectionRevision.value++;
      console.debug("[useCollections] Selection preference:", { prefId });

      if (prefId && collections.value.find(c => c.id === prefId)) {
        selectedId.value = prefId;
        console.debug("[useCollections] Using preferred collection", { selectedId: prefId });
      } else if (user?.defaultGroupId && collections.value.find(c => c.id === user.defaultGroupId)) {
        selectedId.value = user.defaultGroupId;
        prefs.value.collectionId = selectedId.value;
        console.debug("[useCollections] Using user default collection", { selectedId: user.defaultGroupId });
      } else if (collections.value.length > 0) {
        const first = collections.value[0];
        if (first) {
          selectedId.value = first.id;
          prefs.value.collectionId = selectedId.value;
          console.debug("[useCollections] Using first available collection", { selectedId: first.id });
        }
      } else {
        selectedId.value = null;
        prefs.value.collectionId = null;
        console.warn("[useCollections] No collection selected - empty list");
      }
      validatedOwner.value = user.id;
      liveMemberships.value = !cachedUser && !cachedGroups && Array.isArray(allGroups);
    } catch (e) {
      console.error("[useCollections] Error loading collections:", e);
    } finally {
      if (requestGeneration === generation) {
        refreshing.value = false;
        tried = true;
      }
      console.debug("[useCollections] Load complete", { selectedId: selectedId.value });
    }
  };

  const set = (id: string | null) => {
    selectionRevision.value++;
    selectedId.value = id;
    try {
      const prefs = useViewPreferences();
      prefs.value.collectionId = id;
    } catch (e) {
      // ignore
    }
  };

  const clear = () => {
    set(null);
  };

  const selectedCollection = computed(() => collections.value.find(c => c.id === selectedId.value) ?? null);

  return {
    collections,
    selectedId,
    selectedCollection,
    refreshing,
    selectionRevision,
    load,
    set,
    clear,
  };
};
