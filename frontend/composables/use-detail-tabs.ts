import type { Ref } from "vue";

export type DetailTab = { id: string; label: string; /** Shown after the name unless it is 0. */ count?: number };

/**
 * For the panel that can be the only one. The bar shows no single tab, so the panel is no tab panel either:
 * it would be named after a tab that is not there.
 */
export function soloPanel(tabs: readonly DetailTab[]) {
  return tabs.length === 1 ? { role: undefined, "aria-labelledby": undefined, tabindex: undefined } : {};
}

export function useDetailTabs(
  tabs: Readonly<Ref<DetailTab[]>>,
  defaultTab: string,
  anchors: Record<string, string> = {}
) {
  const route = useRoute();
  const router = useRouter();
  const anchorTab = computed(() => anchors[route.hash]);
  const requestedTab = computed(() => {
    if (typeof route.query.tab === "string" && tabs.value.some(tab => tab.id === route.query.tab)) {
      return route.query.tab;
    }
    return anchorTab.value;
  });
  const selectedTab = computed(() =>
    tabs.value.some(tab => tab.id === requestedTab.value) ? requestedTab.value! : defaultTab
  );

  function tabPath(fullPath: string, tab?: string, removeAnchor = false) {
    const hashStart = fullPath.indexOf("#");
    const hash = hashStart === -1 ? "" : fullPath.slice(hashStart);
    const beforeHash = hashStart === -1 ? fullPath : fullPath.slice(0, hashStart);
    const queryStart = beforeHash.indexOf("?");
    const path = queryStart === -1 ? beforeHash : beforeHash.slice(0, queryStart);
    // Keep the encoding of unrelated query parameters intact, including QR links.
    const query = queryStart === -1 ? [] : beforeHash.slice(queryStart + 1).split("&");
    const remaining = query.filter(part => !new URLSearchParams(part).has("tab"));
    if (tab && tab !== defaultTab) remaining.push(`tab=${encodeURIComponent(tab)}`);
    return path + (remaining.length ? `?${remaining.join("&")}` : "") + (removeAnchor ? "" : hash);
  }

  const requestUrl = useRequestURL();
  const shareUrl = computed(() => {
    const href = router.resolve(tabPath(route.fullPath, undefined, !!anchorTab.value)).href;
    const origin = import.meta.client ? window.location.origin : requestUrl.origin;
    return new URL(href, origin).href;
  });

  let switching = false;
  async function selectTab(tab: string | number) {
    if (switching || typeof tab !== "string" || !tabs.value.some(entry => entry.id === tab)) return;
    const current = router.currentRoute.value.fullPath;
    const target = tabPath(current, tab, !!anchorTab.value);
    if (target === current || (tab === selectedTab.value && tab === requestedTab.value && anchorTab.value)) return;
    switching = true;
    try {
      if (anchorTab.value) {
        // Preserve the previous tab in history without replaying a legacy subview or focus request.
        const failure = await router.replace(tabPath(current, selectedTab.value, true));
        if (failure) return;
      }
      await router.push(target);
    } finally {
      switching = false;
    }
  }

  return { selectedTab, selectTab, anchorTab, shareUrl };
}
