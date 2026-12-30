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
// Whether memberships were asked for before in this session.
let asked = false;
// Set only while the first load selects the default collection.
let answeredByDefault: string | null = null;

type SwitchGuard = () => boolean | Promise<boolean>;
const switchGuards = new Set<SwitchGuard>();

/**
 * Lets a page with unsaved work have a say before the collection changes.
 * Returning false keeps the current collection.
 */
export function onBeforeCollectionSwitch(guard: SwitchGuard) {
  switchGuards.add(guard);
  onScopeDispose(() => switchGuards.delete(guard));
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
 * What was asked before a collection was selected was answered for the user's
 * default one. True while exactly that collection becomes the selected one, so
 * those answers can stay. A later load cannot tell: the default may have changed.
 */
export function answersBelongTo(collection: string | null | undefined) {
  return Boolean(collection) && answeredByDefault === collection;
}

export function resetCollections() {
  asked = false;
  generation++;
  validatedOwner.value = null;
  liveMemberships.value = false;
  selectionRevision.value++;
  collections.value = [];
  selectedId.value = null;
  refreshing.value = false;
}

export const useCollections = () => {
  const load = async () => {
    if (window.location.pathname.replace(/\/$/, "") === useAppBase().replace(/\/$/, "")) {
      console.debug("[useCollections] On root path '/', skipping load");
      return;
    }

    if (refreshing.value) {
      console.debug("[useCollections] Load already in progress, skipping");
      return;
    }
    refreshing.value = true;
    liveMemberships.value = false;
    const requestGeneration = generation;
    const first = !asked;
    asked = true;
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

      // A failed load says nothing about which collections exist. Acting on it
      // would drop the selected one.
      if (requestGeneration !== generation || userError || groupsError || !user?.id) {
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
        if (first && !cachedUser) answeredByDefault = user.defaultGroupId;
        try {
          prefs.value.collectionId = selectedId.value;
        } finally {
          answeredByDefault = null;
        }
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
      if (requestGeneration === generation) refreshing.value = false;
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
