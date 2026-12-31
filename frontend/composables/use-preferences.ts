import { computed, type Ref } from "vue";
import { useSessionStorage } from "@vueuse/core";
import { onReconnect, useConnectivity } from "./use-connectivity";
import { resetCollectionCaches } from "./use-collection-cache";
import { hasValidatedCollectionSelection } from "./use-collections";
import {
  addUnsynced,
  clearUnsynced,
  getPreferenceChange,
  hasUnsynced,
  loadUnsynced,
  mergeChanges,
  mergeSyncedValue,
  type PreferenceChanges,
} from "~~/lib/offline/preference-sync";
import type { EntitySummary } from "~/lib/api/types/data-contracts";
import type { DaisyTheme } from "~~/lib/data/themes";
import { DEFAULT_SYSTEM_DARK_THEME, DEFAULT_SYSTEM_LIGHT_THEME, type ThemePreference } from "~~/lib/theme";
import type { DateFormatPreference } from "~~/lib/datelib/dateFormat";
import { DEFAULT_CENTER_ACTION, DEFAULT_PRIMARY_TAB, type CenterAction, type PrimaryTab } from "~~/lib/mobile/tabs";
import type { CardSubtitleMode } from "~~/lib/card-subtitle";
import { DEFAULT_RAIL_THRESHOLD } from "~~/lib/list-settings";

export type ViewType = "table" | "card";

export type DuplicateSettings = {
  copyMaintenance: boolean;
  copyAttachments: boolean;
  copyCustomFields: boolean;
  copyPrefixOverride: string | null;
};

export type LocationViewPreferences = {
  showDetails: boolean;
  // List an item's empty fields instead of naming them in one line
  showEmptyItemFields: boolean;
  editorAdvancedView: boolean;
  itemDisplayView: ViewType;
  theme: ThemePreference;
  // Themes used when `theme` is "system", following the OS appearance
  systemLightTheme: DaisyTheme;
  systemDarkTheme: DaisyTheme;
  dateFormat: DateFormatPreference;
  // Configurable slots of the phone's bottom tab bar
  mobileCenterAction: CenterAction;
  mobilePrimaryTab: PrimaryTab;
  itemsPerTablePage: number;
  tableHeaders?: {
    value: keyof EntitySummary;
    enabled: boolean;
  }[];
  displayLegacyHeader: boolean;
  legacyImageFit: boolean;
  language?: string | null;
  overrideFormatLocale?: string | null;
  collectionId?: string | null;
  duplicateSettings: DuplicateSettings;
  shownMultiTabWarning: boolean;
  quickActions: {
    enabled: boolean;
  };
  savedSearches: {
    name: string;
    query: string;
    id: string;
  }[];
  // Label template preferences
  defaultTemplateId: string | null;
  // Unit for label dimensions; null follows the locale
  measurementSystem: "metric" | "imperial" | null;
  // The line shown under an item card's title
  itemCardSubtitle: CardSubtitleMode;
  hideBlankCardSubtitle: boolean;
  // Lists this long get the A-Z jump rail; 0 never
  alphabetRailThreshold: number;
};
export type PreferenceSyncConfig = Partial<Record<keyof LocationViewPreferences, boolean>>;
const DEFAULT_PREFERENCES: LocationViewPreferences = {
  showDetails: true,
  showEmptyItemFields: false,
  editorAdvancedView: false,
  itemDisplayView: "card",
  // New browsers follow the device. A stored theme, "homebox" included, stays.
  theme: "system",
  systemLightTheme: DEFAULT_SYSTEM_LIGHT_THEME,
  systemDarkTheme: DEFAULT_SYSTEM_DARK_THEME,
  dateFormat: "locale-default",
  mobileCenterAction: DEFAULT_CENTER_ACTION,
  mobilePrimaryTab: DEFAULT_PRIMARY_TAB,
  itemsPerTablePage: 12,
  displayLegacyHeader: false,
  legacyImageFit: false,
  language: null,
  overrideFormatLocale: null,
  duplicateSettings: {
    copyMaintenance: false,
    copyAttachments: true,
    copyCustomFields: true,
    copyPrefixOverride: null,
  },
  shownMultiTabWarning: false,
  quickActions: {
    enabled: true,
  },
  savedSearches: [],
  defaultTemplateId: null,
  measurementSystem: null,
  itemCardSubtitle: "none",
  hideBlankCardSubtitle: false,
  alphabetRailThreshold: DEFAULT_RAIL_THRESHOLD,
};
let syncConfig: PreferenceSyncConfig = {
  itemDisplayView: false,
  shownMultiTabWarning: false,
};

let syncInitialized = false;

const preferenceKeys = Object.keys(DEFAULT_PREFERENCES) as (keyof LocationViewPreferences)[];

const shared = useLocalStorage("homebox/preferences/location", structuredClone(DEFAULT_PREFERENCES), {
  mergeDefaults: true,
});
const preferenceOwner = useLocalStorage("homebox/preferences/owner", "");
// New tabs start from the last selection. Storage events can update other
// preferences without changing the active tenant of an already open tab.
const tabCollection = useSessionStorage("homebox/active-collection", shared.value.collectionId ?? "");
const results = computed({
  get: () =>
    new Proxy(shared.value, {
      get(target, key) {
        return key === "collectionId" ? tabCollection.value || null : Reflect.get(target, key);
      },
      set(target, key, value) {
        if (key === "collectionId") tabCollection.value = value ?? "";
        return Reflect.set(target, key, value);
      },
    }),
  set(value) {
    shared.value = { ...value, collectionId: shared.value.collectionId };
  },
});
if ((results.value.itemCardSubtitle as string) === "boxCode") results.value.itemCardSubtitle = "assetId";

function forEachSyncedPreference(callback: (key: keyof LocationViewPreferences) => void) {
  for (const key of preferenceKeys) {
    if (syncConfig[key] !== false) {
      callback(key);
    }
  }
}

function buildSyncedSettings(preferences: LocationViewPreferences): Record<string, unknown> {
  const payload: Record<string, unknown> = {};
  forEachSyncedPreference(key => {
    payload[key] = preferences[key];
  });
  return payload;
}

function mergeSyncedSettings(
  settings: Record<string, unknown>,
  preferences: LocationViewPreferences,
  localChanges: PreferenceChanges = {},
  // Where the changed values are read from, when `preferences` no longer holds them.
  changed: LocationViewPreferences = preferences
): LocationViewPreferences {
  const nextPreferences = { ...preferences };

  forEachSyncedPreference(key => {
    if (key in settings) {
      nextPreferences[key] = mergeSyncedValue(settings[key], changed[key], localChanges[key]) as never;
    } else if (localChanges[key] !== undefined) {
      nextPreferences[key] = mergeSyncedValue(preferences[key], changed[key], localChanges[key]) as never;
    }
  });

  if ((nextPreferences.itemCardSubtitle as string) === "boxCode") nextPreferences.itemCardSubtitle = "assetId";
  return nextPreferences;
}

function cloneSyncedSettings(settings: Record<string, unknown>): Record<string, unknown> {
  return JSON.parse(JSON.stringify(settings)) as Record<string, unknown>;
}

function getChangedPreferences(
  previousSettings: Record<string, unknown>,
  preferences: LocationViewPreferences
): PreferenceChanges {
  const changedPreferences: PreferenceChanges = {};

  forEachSyncedPreference(key => {
    const change = getPreferenceChange(previousSettings[key], preferences[key]);
    if (change !== null) {
      changedPreferences[key] = change;
    }
  });

  return changedPreferences;
}

export function configureViewPreferenceSync(config: PreferenceSyncConfig) {
  syncConfig = {
    ...syncConfig,
    ...config,
  };
}

async function fetchViewPreferencesFromServer(): Promise<{ owner: string; settings: Record<string, unknown> } | null> {
  const auth = useAuthContext();
  if (!auth.isAuthorized()) {
    return null;
  }

  const api = useUserApi(null);
  const identity = await api.user.self();
  if (identity.error || !identity.data?.item?.id) return null;
  const { data, error } = await api.user.getSettings();
  if (error || !data?.item) return null;
  return { owner: identity.data.item.id, settings: data.item };
}
export function useViewPreferencesSync() {
  if (syncInitialized || !import.meta.client) {
    return;
  }

  syncInitialized = true;

  const auth = useAuthContext();
  const preferences = results as unknown as Ref<LocationViewPreferences>;
  const { readOnly } = useConnectivity();
  // What the preferences held when last looked at, to tell which ones change.
  let lastSeen = cloneSyncedSettings(buildSyncedSettings(preferences.value));
  // Whether the server's copy was read since it was last out of reach.
  let haveServerCopy = false;
  let pauseServerSaves = true;
  let applyingServerSnapshot = false;
  let freshSession = false;
  let saveInFlight = false;
  let refreshInFlight = false;
  let refreshRequested = false;
  // What was changed in a new browser while the account's settings load for the first
  // time. Null once that no longer applies: anything else could belong to someone who
  // used this browser, or another tab, with another account.
  let earlyChanges: PreferenceChanges | null = preferenceOwner.value === "" ? {} : null;
  const changedAtStart = getChangedPreferences(buildSyncedSettings(DEFAULT_PREFERENCES), preferences.value);
  // Changes left over from before a reload still need saving.
  let localRevision = hasUnsynced() ? 1 : 0;
  let syncedRevision = 0;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;

  const scheduleRetry = () => {
    // Offline, the reconnect listener takes over from retrying.
    if (retryTimer !== null || readOnly.value) {
      return;
    }

    retryTimer = setTimeout(() => {
      retryTimer = null;
      void saveToServer();
    }, 1000);
  };

  const markDirty = () => {
    const changes = getChangedPreferences(lastSeen, preferences.value);
    // The active collection, for one, is not saved with the account.
    if (Object.keys(changes).length === 0) return;
    localRevision += 1;
    lastSeen = cloneSyncedSettings(buildSyncedSettings(preferences.value));
    // Signed out, the server's copy wins at the next sign-in.
    if (auth.isAuthorized()) {
      addUnsynced(changes);
      if (earlyChanges) {
        // Saved searches are replaced as a whole, which would delete those of the account.
        const own = Object.entries(changes).filter(([key]) => key !== "savedSearches" && !(key in changedAtStart));
        earlyChanges = mergeChanges(earlyChanges, Object.fromEntries(own));
      }
    }
    queueSaveToServer();
  };

  const saveToServer = async () => {
    if (saveInFlight || retryTimer !== null || pauseServerSaves || readOnly.value || !auth.isAuthorized()) {
      return;
    }

    // Sending everything without having read the server's copy would undo
    // changes made elsewhere in the meantime.
    if (!haveServerCopy) {
      retryTimer = setTimeout(() => {
        retryTimer = null;
        void refreshFromServer();
      }, 10_000);
      return;
    }

    saveInFlight = true;
    const session = auth.sessionVersion;

    const api = useUserApi(null);
    try {
      while (
        session === auth.sessionVersion &&
        syncedRevision < localRevision &&
        !pauseServerSaves &&
        auth.isAuthorized()
      ) {
        const targetRevision = localRevision;
        let error = false;
        try {
          ({ error } = await api.user.setSettings(buildSyncedSettings(preferences.value)));
        } catch {
          if (session === auth.sessionVersion) scheduleRetry();
          return;
        }

        if (session !== auth.sessionVersion) return;
        if (error) {
          scheduleRetry();
          return;
        }

        syncedRevision = targetRevision;
        if (localRevision === targetRevision) {
          clearUnsynced();
        }
      }
    } finally {
      if (session === auth.sessionVersion) {
        saveInFlight = false;
        if (syncedRevision < localRevision && retryTimer === null && !pauseServerSaves) {
          void saveToServer();
        }
      }
    }
  };

  const queueSaveToServer = useDebounceFn(() => {
    void saveToServer();
  }, 400);

  const refreshFromServer = async () => {
    refreshRequested = true;
    if (refreshInFlight) {
      return;
    }

    refreshInFlight = true;
    const session = auth.sessionVersion;
    try {
      while (session === auth.sessionVersion && refreshRequested) {
        refreshRequested = false;
        const refreshRevision = localRevision;
        const refreshSettings = cloneSyncedSettings(buildSyncedSettings(preferences.value));

        pauseServerSaves = true;
        try {
          const snapshot = await fetchViewPreferencesFromServer();
          if (session !== auth.sessionVersion) return;
          if (snapshot) {
            haveServerCopy = true;
            applyingServerSnapshot = true;
            // A full-page SSO login can also replace the account behind local
            // preferences. Unknown legacy ownership is deliberately not inherited.
            const ownerChanged = preferenceOwner.value !== snapshot.owner;
            const beforeReset = { ...preferences.value };
            const pageChanges = (preferenceOwner.value === "" && earlyChanges) || {};
            if (ownerChanged && !freshSession) {
              clearUnsynced();
              // The server still has to learn what was changed on this page.
              addUnsynced(pageChanges);
              localRevision = Object.keys(pageChanges).length > 0 ? 1 : 0;
              syncedRevision = 0;
              // Membership discovery and settings load run independently. If
              // the new owner's collection selection was already validated, keep
              // it and its populated caches. Otherwise discard the inherited
              // tab selection; collection discovery will establish the new one.
              const selection = tabCollection.value || null;
              const keepCollection = hasValidatedCollectionSelection(snapshot.owner, selection);
              shared.value = {
                ...structuredClone(DEFAULT_PREFERENCES),
                collectionId: keepCollection ? selection : null,
              };
              if (!keepCollection) tabCollection.value = "";
            }
            preferenceOwner.value = snapshot.owner;
            const localChanges =
              ownerChanged && !freshSession
                ? pageChanges
                : mergeChanges(
                    loadUnsynced(),
                    localRevision === refreshRevision ? {} : getChangedPreferences(refreshSettings, preferences.value)
                  );
            freshSession = false;
            preferences.value = mergeSyncedSettings(snapshot.settings, preferences.value, localChanges, beforeReset);
            lastSeen = cloneSyncedSettings(buildSyncedSettings(preferences.value));
          }
        } finally {
          if (session === auth.sessionVersion) {
            // Also after a failure: the next answer can be for another account.
            earlyChanges = null;
            applyingServerSnapshot = false;
            pauseServerSaves = false;
          }
        }

        if (session === auth.sessionVersion && syncedRevision < localRevision) {
          await saveToServer();
        }
      }
    } finally {
      if (session === auth.sessionVersion) refreshInFlight = false;
    }
  };

  watch(
    preferences,
    () => {
      if (applyingServerSnapshot) {
        return;
      }

      markDirty();
    },
    { deep: true, flush: "sync" }
  );

  // Another tab wrote to the shared preferences, perhaps for another account. VueUse
  // announces this tab's own writes the same way, but only the browser's are trusted.
  useEventListener(window, "storage", (event: StorageEvent) => {
    if (!event.isTrusted) return;
    if (event.key === null || event.key.startsWith("homebox/preferences/")) earlyChanges = null;
  });

  watch(
    () => auth.sessionVersion,
    () => {
      if (retryTimer !== null) clearTimeout(retryTimer);
      retryTimer = null;
      pauseServerSaves = true;
      haveServerCopy = false;
      saveInFlight = false;
      refreshInFlight = false;
      refreshRequested = false;
      localRevision = 0;
      syncedRevision = 0;
      clearUnsynced();
      earlyChanges = null;
      freshSession = true;
      applyingServerSnapshot = true;
      try {
        // Never use the previous account's defaults for missing server keys.
        tabCollection.value = "";
        preferenceOwner.value = "";
        shared.value = { ...structuredClone(DEFAULT_PREFERENCES), collectionId: null };
        lastSeen = cloneSyncedSettings(buildSyncedSettings(preferences.value));
      } finally {
        applyingServerSnapshot = false;
      }
      if (auth.isAuthorized()) void refreshFromServer();
    },
    { flush: "sync" }
  );

  watch(
    () => preferences.value.collectionId,
    tenant => resetCollectionCaches(Boolean(tenant) && auth.isAuthorized()),
    { flush: "sync" }
  );

  watch(
    () => auth.token,
    token => {
      if (!token) {
        pauseServerSaves = true;
        syncedRevision = localRevision;
        clearUnsynced();
        return;
      }

      void refreshFromServer();
    },
    { immediate: true, flush: "sync" }
  );

  watch(readOnly, value => {
    if (value) haveServerCopy = false;
  });
  onReconnect(() => {
    if (auth.isAuthorized()) void refreshFromServer();
  });

  onServerEvent(ServerEvent.UserMutation, () => {
    void refreshFromServer();
  });
}

export function useViewPreferences(): Ref<LocationViewPreferences> {
  // casting is required because the type returned is removable, however since we
  // use `mergeDefaults` the result _should_ always be present.
  return results as unknown as Ref<LocationViewPreferences>;
}
