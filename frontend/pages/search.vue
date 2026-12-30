<script setup lang="ts">
  import ItemAttachmentFilters from "~/components/Item/AttachmentFilters.vue";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Input } from "~/components/ui/input";
  import type { EntitySummary, TagSummary } from "~~/lib/api/types/data-contracts";
  import { useTagStore } from "~/stores/tags";
  import { useLocationStore } from "~~/stores/locations";
  import MdiLoading from "~icons/mdi/loading";
  import MdiMagnify from "~icons/mdi/magnify";
  import MdiBarcodeScan from "~icons/mdi/barcode-scan";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import MdiDelete from "~icons/mdi/delete";
  import MdiSortAscending from "~icons/mdi/sort-ascending";
  import MdiSortDescending from "~icons/mdi/sort-descending";
  import { Button } from "@/components/ui/button";
  import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
  import { Label } from "@/components/ui/label";
  import { Switch } from "@/components/ui/switch";
  import { Separator } from "@/components/ui/separator";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import SearchFilter from "~/components/Search/Filter.vue";
  import ItemViewSelectable from "~/components/Item/View/Selectable.vue";
  import type { LocationQueryRaw } from "vue-router";
  import AlphabetJump from "@/components/global/AlphabetJump.vue";
  import SearchActiveFilters from "~/components/Search/ActiveFilters.vue";
  import { pagePosition, scrollBelowHeader, serverJumpOffset } from "~/lib/alphabet";
  import { showAlphabetRail } from "~/lib/list-settings";
  import { flatTags } from "~/lib/tag-path";
  import {
    assetLookup,
    filterChips,
    insuredParam,
    parseFieldParams,
    photoChoice,
    photoParams,
    restoredTypes,
    searchedTypeIds,
    withPaths,
    type FilterChip,
    type Named,
  } from "~/lib/search-filters";
  import type { ItemsQuery } from "~~/lib/api/classes/items";
  import {
    newSavedSearchId,
    parseSavedSearchQuery,
    readSearchRoute,
    searchRouteDefaults,
    attachmentSearchDefaults,
    type SearchRouteState,
  } from "~/lib/search-route";

  const { t } = useI18n();
  const { openDialog } = useDialog();

  definePageMeta({
    middleware: ["auth"],
  });

  usePageTitle(() => t("menu.search"));

  const searchLocked = ref(false);
  /** The filters are being filled from the address, and would overwrite a choice made in them. */
  const restoring = ref(false);
  /** A menu that is open then stands outside the disabled part, so it is closed. */
  const filterMenus = ref(0);

  const api = useUserApi();
  const loading = useMinLoader(500);
  const items = ref<EntitySummary[]>([]);
  const imageSearchEnabled = ref(false);
  const queryImage = ref<File | null>(null);
  const imagePreview = ref("");
  type Point = { x: number; y: number };
  type ROI = { x: number; y: number; width: number; height: number };
  const queryROI = ref<ROI | null>(null);
  const dragStart = ref<Point | null>(null);
  const dragEnd = ref<Point | null>(null);
  function roiBetween(a: Point, b: Point): ROI {
    return {
      x: Math.min(a.x, b.x),
      y: Math.min(a.y, b.y),
      width: Math.abs(a.x - b.x),
      height: Math.abs(a.y - b.y),
    };
  }
  const displayedROI = computed(() =>
    dragStart.value && dragEnd.value ? roiBetween(dragStart.value, dragEnd.value) : queryROI.value
  );
  function relativePoint(event: PointerEvent): Point {
    const rect = (event.currentTarget as HTMLImageElement).getBoundingClientRect();
    return {
      x: Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width)),
      y: Math.min(1, Math.max(0, (event.clientY - rect.top) / rect.height)),
    };
  }
  function startCrop(event: PointerEvent) {
    (event.currentTarget as HTMLImageElement).setPointerCapture(event.pointerId);
    dragStart.value = relativePoint(event);
    dragEnd.value = dragStart.value;
  }
  function moveCrop(event: PointerEvent) {
    if (dragStart.value) dragEnd.value = relativePoint(event);
  }
  function finishCrop(event: PointerEvent) {
    if (!dragStart.value) return;
    const roi = roiBetween(dragStart.value, relativePoint(event));
    dragStart.value = dragEnd.value = null;
    if (roi.width < 0.05 || roi.height < 0.05) return;
    queryROI.value = roi;
    page.value = 1;
    void search();
  }
  function clearCrop() {
    queryROI.value = null;
    page.value = 1;
    void search();
  }
  function revokePreview() {
    if (imagePreview.value) URL.revokeObjectURL(imagePreview.value);
    imagePreview.value = "";
  }
  onUnmounted(revokePreview);
  onMounted(async () => {
    const { data } = await api.items.imageSearchCapability();
    imageSearchEnabled.value = data?.enabled === true;
  });
  function chooseImage(event: Event) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    if (file.size > 8 * 1024 * 1024) {
      toast.error(t("items.image_search.too_large", { size: 8 }));
      input.value = "";
      return;
    }
    revokePreview();
    imagePreview.value = URL.createObjectURL(file);
    queryROI.value = null;
    queryImage.value = file;
    page.value = 1;
    void search();
    input.value = "";
  }
  function clearImage() {
    queryImage.value = null;
    queryROI.value = null;
    revokePreview();
    page.value = 1;
    void search();
  }
  const total = ref(0);

  const router = useRouter();
  const initialRoute = readSearchRoute(router.currentRoute.value.query);

  // Keep form refs independent from router scheduling; navigation restores
  // every filter from a complete URL snapshot before a search is issued.
  const queryParamDefaultValues: Record<string, string | string[] | number | boolean> = searchRouteDefaults;
  const attachmentFilters = shallowRef(readAttachmentFilters(initialRoute));
  function readAttachmentFilters(state: SearchRouteState) {
    return Object.fromEntries(
      Object.keys(attachmentSearchDefaults).map(key => [key, state[key as keyof typeof attachmentSearchDefaults]])
    ) as typeof attachmentSearchDefaults;
  }
  const page = ref(initialRoute.page);
  const query = ref(initialRoute.q);
  const includeArchived = ref(initialRoute.archived);
  const fieldSelector = ref(initialRoute.fieldSelector);
  const negateTags = ref(initialRoute.negateTags);
  const matchAllTags = ref(initialRoute.matchAllTags);
  const insured = ref(initialRoute.insured);
  const photo = ref(photoChoice(initialRoute));
  const orderBy = ref(initialRoute.orderBy);
  const orderDirection = ref(initialRoute.orderDirection);

  const preferences = useViewPreferences();
  const pageSize = computed(() => preferences.value.itemsPerTablePage);

  // During restoration the form's own watchers cannot run a partial search.
  let finishRestoring = () => {};
  const restored = new Promise<void>(resolve => (finishRestoring = resolve));
  let restoreTask = Promise.resolve();
  let restoreFailed = false;
  let restoreSequence = 0;
  const internalNavigation = new Set<string>();

  function applyRouteState(state: SearchRouteState) {
    attachmentFilters.value = readAttachmentFilters(state);
    page.value = state.page;
    query.value = state.q;
    includeArchived.value = state.archived;
    fieldSelector.value = state.fieldSelector;
    negateTags.value = state.negateTags;
    matchAllTags.value = state.matchAllTags;
    insured.value = state.insured;
    photo.value = photoChoice(state);
    orderBy.value = state.orderBy;
    orderDirection.value = state.orderDirection;
    fieldTuples.value = parseFieldParams(state.fields);
    restoredForm = formKey();
  }

  // What the form held when it was filled from the address. Its watchers rest while
  // that goes on, so a word or an order chosen meanwhile is only seen by comparing.
  let restoredForm = "";
  function formKey() {
    return JSON.stringify([
      query.value,
      includeArchived.value,
      negateTags.value,
      matchAllTags.value,
      insured.value,
      photo.value,
      orderBy.value,
      orderDirection.value,
      completeFields(),
    ]);
  }

  async function restoreFilters(state: SearchRouteState, sequence: number) {
    // Early in a visit the open collection is still being confirmed, which empties the
    // stores. What was loaded for them before is gone then, and is asked for again.
    const stores = [locationsStore, tagStore, entityTypeStore];
    let generations = "";
    while (generations !== (generations = stores.map(store => store.generation).join())) {
      await Promise.allSettled([
        locationsStore.ensureLocationsFetched(),
        tagStore.ensureAllTagsFetched(),
        entityTypeStore.ensureFetched(),
      ]);
      if (sequence !== restoreSequence || left) return;
    }

    // A failed store matters only if the URL filters by it. Do not search
    // without requested filters when their store could not be loaded.
    const lost = (ids: string[], loaded: unknown) => loaded === null && ids.length > 0;
    if (
      lost(state.loc, locationsStore.Locations) ||
      lost(state.tag, tagStore.allTags) ||
      lost(state.entityTypeIds, entityTypeStore.types)
    ) {
      throw new Error("filters could not be restored");
    }
    // Archived ones too: the filter offers them, whether or not archived items are listed.
    selectedLocations.value = locationsStore.locationsWithArchived.filter(l => state.loc.includes(l.id));
    selectedTags.value = tags.value.filter(l => state.tag.includes(l.id));
    selectedEntityTypes.value = restoredTypes(state.entityTypeIds, entityTypes.value, t("items.deleted_type"));
    await Promise.all(fieldTuples.value.filter(([name, value]) => name && value).map(([name]) => fetchValues(name)));
  }

  async function restoreFromRoute(clearImage: boolean) {
    const sequence = ++restoreSequence;
    // Cancel outstanding result and jump requests from the previous route.
    searchSequence++;
    cancelJump();
    loading.value = true;
    searchLocked.value = true;
    restoring.value = true;
    filterMenus.value++;
    items.value = [];
    total.value = 0;
    fetchListedQuery = null;
    fetchExportRows = null;
    if (clearImage) dropImage();
    const state = readSearchRoute(router.currentRoute.value.query);
    applyRouteState(state);
    selectedLocations.value = [];
    selectedTags.value = [];
    selectedEntityTypes.value = [];
    try {
      await restoreFilters(state, sequence);
      if (sequence !== restoreSequence || left) return;
      restoreFailed = false;
    } catch {
      if (sequence !== restoreSequence || left) return;
      restoreFailed = true;
      loading.value = false;
      toast.error(t("items.toast.failed_search_items"));
    } finally {
      // Let the form's watchers finish while searches remain locked.
      await nextTick();
      if (sequence === restoreSequence && !left) {
        searchLocked.value = false;
        restoring.value = false;
        finishRestoring();
      }
    }
  }

  function startRouteRestore(clearImage = true) {
    const hydration = restoreFromRoute(clearImage);
    restoreTask = hydration;
    return hydration.then(async () => {
      if (restoreTask !== hydration || left || restoreFailed) return false;
      if (formKey() !== restoredForm) {
        page.value = 1;
        return search();
      }
      // Browser back/forward and link navigation already supplied the URL.
      // Do not push another history entry while reading its filters.
      return search({ syncUrl: false });
    });
  }

  // The router restores the position on the way back, but does so before there are
  // results to scroll through. Kept in the history entry, it is gone when that is.
  const returnedTo: number | undefined = window.history.state?.searchScroll;
  onBeforeRouteLeave((_to, from) => {
    const entry = window.history.state;
    // On the way back or forward the entry is already the next page's.
    if (entry?.current === from.fullPath) {
      window.history.replaceState({ ...entry, searchScroll: window.scrollY }, "");
    }
  });
  // Wherever the page is by then, only the visitor's own doing outranks that position:
  // the router has tried it already and got as far as the page was long.
  let touched = false;
  for (const event of ["wheel", "touchmove", "pointerdown", "keydown"])
    useEventListener(window, event, () => (touched = true), { passive: true });
  onMounted(async () => {
    await startRouteRestore(false);
    if (left) return;
    if (!returnedTo) {
      window.scroll({ top: 0, left: 0, behavior: "smooth" });
      return;
    }
    // The results are hidden until the loading indicator's minimum time is up.
    await until(loading).toBe(false);
    await nextTick();
    if (!left && !touched) window.scroll({ top: returnedTo });
  });

  const locationsStore = useLocationStore();

  const locationFlatTree = useFlatLocations();

  const tagStore = useTagStore();
  const tags = computed(() => tagStore.tags);
  const tagOptions = computed(() => flatTags(tags.value));

  const entityTypeStore = useEntityTypeStore();
  const entityTypes = computed(() => entityTypeStore.allTypes);

  const selectedLocations = ref<EntitySummary[]>([]);
  const selectedTags = ref<TagSummary[]>([]);
  const selectedEntityTypes = ref<Named[]>([]);

  const locIDs = computed(() => selectedLocations.value.map(l => l.id));
  const tagIDs = computed(() => selectedTags.value.map(l => l.id));
  const entityTypeIDs = computed(() => selectedEntityTypes.value.map(t => t.id));
  const typesMissing = computed(
    () =>
      entityTypeStore.types !== null &&
      selectedEntityTypes.value.some(selected => !entityTypes.value.some(type => type.id === selected.id))
  );

  const lookedUpAssetId = computed(() => assetLookup({ query: query.value || "", image: !!queryImage.value }));

  // Say that places are left out, but only to someone who typed what may be one.
  const offerLocations = computed(
    () =>
      query.value.trim() !== "" &&
      lookedUpAssetId.value === null &&
      !queryImage.value &&
      selectedEntityTypes.value.length === 0 &&
      entityTypeStore.locationTypes.length > 0
  );

  async function searchLocations() {
    await applyFilterChange(() => {
      selectedEntityTypes.value = [...entityTypeStore.locationTypes];
    });
  }

  const fieldTuples = ref<[string, string][]>([]);
  const fieldValuesCache = ref<Record<string, string[]>>({});

  const { data: allFields } = useAsyncData(async () => {
    const { data, error } = await api.items.fields.getAll();

    if (error) {
      return [];
    }

    return data;
  });

  watch(includeArchived, (newV, oldV) => {
    if (searchLocked.value) return;
    if (newV !== oldV) {
      page.value = 1;
      search();
    }
  });

  watch(fieldSelector, (newV, oldV) => {
    if (searchLocked.value) return;
    if (newV === false && oldV === true) {
      fieldTuples.value = [];
    }
  });

  watch(negateTags, (newV, oldV) => {
    if (searchLocked.value) return;
    if (newV !== oldV) {
      page.value = 1;
      search();
    }
  });

  watch(matchAllTags, (newV, oldV) => {
    if (searchLocked.value) return;
    if (newV !== oldV) {
      page.value = 1;
      search();
    }
  });

  watch(photo, (newV, oldV) => {
    if (searchLocked.value) return;
    if (newV !== oldV) {
      page.value = 1;
      search();
    }
  });

  watch(orderBy, (newV, oldV) => {
    if (searchLocked.value) return;
    if (newV !== oldV) {
      page.value = 1;
      search();
    }
  });

  watch(orderDirection, (newV, oldV) => {
    if (searchLocked.value) return;
    if (newV !== oldV) {
      page.value = 1;
      search();
    }
  });

  // The chips list the complete field filters, so the results have to follow them.
  watch(
    () => JSON.stringify(completeFields()),
    () => {
      if (searchLocked.value) return;
      page.value = 1;
      search();
    }
  );

  watch(insured, (newV, oldV) => {
    if (searchLocked.value) return;
    if (newV !== oldV) {
      page.value = 1;
      search();
    }
  });

  watch(
    () => router.currentRoute.value.query,
    () => {
      if (left || internalNavigation.has(router.currentRoute.value.fullPath)) return;
      void startRouteRestore();
    }
  );

  // Typing a different query or choosing different filters starts at page 1.
  watch([query, selectedTags, selectedLocations, selectedEntityTypes], () => {
    if (!searchLocked.value) page.value = 1;
  });

  async function fetchValues(field: string): Promise<string[]> {
    if (fieldValuesCache.value[field]) {
      return fieldValuesCache.value[field];
    }

    // A dropped connection rejects rather than returning an error.
    const { data, error } = await api.items.fields.getAllValues(field).catch(() => ({ data: null, error: true }));

    if (error || !data) {
      return [];
    }

    fieldValuesCache.value[field] = data;

    return data;
  }

  /** The value chosen for the row's previous field does not apply to the new one. */
  function chooseField(index: number) {
    const tuple = fieldTuples.value[index]!;
    tuple[1] = "";
    void fetchValues(tuple[0]);
  }

  function completeFields() {
    return fieldTuples.value.filter(t => t[0] && t[1]).map(t => `${t[0]}=${t[1]}`);
  }

  const attachmentFilterVersion = ref(0);

  function filterEntitiesByAttachment(fields: Record<string, string>) {
    attachmentFilters.value = {
      attachmentQuery: fields.query ?? "",
      attachmentCategory: fields.category ?? "",
      attachmentDescription: fields.description ?? "",
      attachmentDateFrom: fields.dateFrom ?? "",
      attachmentDateTo: fields.dateTo ?? "",
      attachmentVersion: fields.version ?? "",
      attachmentVendor: fields.vendor ?? "",
      attachmentPlatform: fields.platform ?? "",
      attachmentOS: fields.os ?? "",
      attachmentOSVersion: fields.osVersion ?? "",
      attachmentArchitecture: fields.architecture ?? "",
    };
    page.value = 1;
    void search();
  }

  function searchOptions(forPage = page.value): ItemsQuery {
    return {
      ...attachmentFilters.value,
      q: query.value || "",
      parentIds: locIDs.value,
      entityTypeIds: searchedTypeIds({
        chosen: selectedEntityTypes.value,
        all: entityTypes.value,
        query: query.value || "",
        image: !!queryImage.value,
      }),
      tags: tagIDs.value,
      negateTags: negateTags.value,
      matchAllTags: matchAllTags.value,
      ...photoParams(photo.value),
      includeArchived: includeArchived.value,
      page: forPage,
      pageSize: pageSize.value,
      orderBy: orderBy.value,
      orderDirection: orderDirection.value,
      fields: completeFields(),
      // Added only when set to leave the filter unrestricted.
      ...(insuredParam(insured.value) !== undefined && {
        insured: insuredParam(insured.value),
      }),
    };
  }

  let fetchListedQuery: (() => ReturnType<typeof api.items.selectMatching>) | null = null;
  let fetchExportRows: (() => Promise<EntitySummary[] | null>) | null = null;

  async function fetchAllMatching() {
    if (!fetchListedQuery) return null;

    // A dropped connection rejects rather than returning an error.
    const result = await fetchListedQuery().catch(() => null);
    if (!result || result.error || !result.data) {
      toast.error(t("items.toast.failed_search_items"));
      return null;
    }
    return result.data.map(item => ({
      id: item.id,
      archived: item.archived,
      entityType: { isLocation: item.isLocation },
    }));
  }

  // Only the latest search may write its results; an older, slower one is dropped.
  let searchSequence = 0;
  // The options of the latest search started.
  let requestedKey = "";

  /** `keepOnError` leaves the shown results alone, for pull-to-refresh; returns false on failure. */
  async function search({ keepOnError = false, syncUrl = true, replaceUrl = false } = {}): Promise<boolean> {
    if (left) return false;
    if (searchLocked.value) {
      return true;
    }
    if (restoreFailed) {
      // a pull reports its own failure
      if (!keepOnError) {
        toast.error(t("items.toast.failed_search_items"));
      }
      return false;
    }

    const sequence = ++searchSequence;
    loading.value = true;

    // Looking up an asset ID names every type. Without the types it would leave
    // locations out and look as if there were no such ID.
    if (lookedUpAssetId.value !== null && selectedEntityTypes.value.length === 0 && entityTypeStore.types === null) {
      await entityTypeStore.ensureFetched().catch(() => {});
      if (sequence !== searchSequence) return true;
      if (entityTypeStore.types === null) {
        loading.value = false;
        // Let the same search be tried again.
        requestedKey = "";
        if (!keepOnError) {
          total.value = 0;
          items.value = [];
          toast.error(t("items.toast.failed_search_items"));
        }
        return false;
      }
    }

    const options = searchOptions();
    const key = JSON.stringify(options);
    // a pull can run ahead of the typing delay, with a query not yet in the address
    const changed = key !== requestedKey;
    requestedKey = key;

    const push_query: Record<string, string | string[] | number | boolean | undefined> = {
      ...attachmentFilters.value,
      archived: includeArchived.value,
      fieldSelector: fieldSelector.value,
      negateTags: negateTags.value,
      matchAllTags: matchAllTags.value,
      ...photoParams(photo.value),
      insured: insured.value,
      orderBy: orderBy.value,
      orderDirection: orderDirection.value,
      page: page.value,
      q: query.value,
      loc: locIDs.value,
      tag: tagIDs.value,
      entityTypeIds: entityTypeIDs.value,
      fields: completeFields(),
    };

    for (const key in push_query) {
      const val = push_query[key];
      const defaultVal = queryParamDefaultValues[key];
      if (
        (Array.isArray(val) &&
          Array.isArray(defaultVal) &&
          val.length == defaultVal.length &&
          val.every(v => (defaultVal as string[]).includes(v))) ||
        val === queryParamDefaultValues[key]
      ) {
        push_query[key] = undefined;
      }

      // Empirically seen to be unnecessary but according to router.push types,
      // booleans are not supported. This might be more stable.
      if (typeof push_query[key] === "boolean") {
        push_query[key] = String(val);
      }
    }

    // a pull-to-refresh that only repeats the current search does not navigate
    if (syncUrl && (!keepOnError || changed)) {
      const location = { query: push_query as LocationQueryRaw };
      const target = router.resolve(location).fullPath;
      if (target !== router.currentRoute.value.fullPath) {
        internalNavigation.add(target);
        try {
          await (replaceUrl ? router.replace(location) : router.push(location));
          await nextTick();
        } finally {
          internalNavigation.delete(target);
        }
      }
    }
    if (sequence !== searchSequence) {
      return true;
    }

    const image = queryImage.value;
    const roi = queryROI.value
      ? [queryROI.value.x, queryROI.value.y, queryROI.value.width, queryROI.value.height].join(",")
      : undefined;
    const fetchResults = (options: ItemsQuery) =>
      image ? api.items.searchImage(image, { ...options, q: undefined }, roi) : api.items.getAll(options);
    // A dropped connection rejects rather than returning an error.
    const { data, error } = await fetchResults(options).catch(() => ({
      data: null,
      error: true,
    }));

    const { page: _page, pageSize: _pageSize, ...allOptions } = options;

    // a newer search owns the results and the spinner now
    if (sequence !== searchSequence) {
      return true;
    }
    if (keepOnError && (error || !data)) {
      // Let the same search be tried again.
      requestedKey = "";
      loading.value = false;
      return false;
    }

    function resetItems() {
      loading.value = false;
      total.value = 0;
      items.value = [];
      if (pendingJump?.key === key) pendingJump = null;
    }

    if (error || !data) {
      // Let the same search be tried again.
      requestedKey = "";
      resetItems();
      toast.error(t("items.toast.failed_search_items"));
      return false;
    }

    if (!data.items || data.items.length === 0) {
      // A deletion or filter can make the selected page out of range while
      // earlier pages still contain matches. Replace the invalid history entry
      // rather than leaving the table empty or bouncing back to the same URL.
      const lastPage = Math.max(1, Math.ceil(data.total / pageSize.value));
      if (page.value > lastPage) {
        page.value = lastPage;
        return search({ keepOnError, replaceUrl: true });
      }
      resetItems();
      return true;
    }

    total.value = data.total;
    items.value = data.items;
    // Bound to the query that produced the listed results, not to what is in the form now.
    fetchListedQuery = () => api.items.selectMatching(allOptions, image ?? undefined, roi);
    fetchExportRows = async () => {
      const response = await api.items.collectPages(page => fetchResults({ ...allOptions, page, pageSize: 500 }));
      return response.error ? null : response.data.items;
    };

    loading.value = false;
    if (pendingJump?.key === key) {
      const { index } = pendingJump;
      pendingJump = null;
      await scrollToResult(index);
    }
    return true;
  }

  // a pull can outlast the visit; its search must not write over the next page's address
  let left = false;
  onBeforeRouteLeave(() => {
    left = true;
    searchSequence++;
    restoreSequence++;
  });

  onPageRefresh(async () => {
    if (restoreFailed) {
      if (!(await startRouteRestore(false))) throw new Error("search filters could not be restored");
      return;
    }
    // an asset ID lookup lists the type ids, so types added elsewhere have to be in first
    await entityTypeStore.refresh();
    if (left) {
      return;
    }
    if (!(await search({ keepOnError: true }))) {
      throw new Error("search failed");
    }
  });

  // A-Z jump rail. The results are paged by the server, so a letter is found by
  // asking how many names sort before it.
  const results = ref<HTMLElement | null>(null);
  let jumpSequence = 0;
  let pendingJump: { key: string; index: number } | null = null;

  const showRail = computed(
    () =>
      !queryImage.value &&
      lookedUpAssetId.value === null &&
      // Relevance without a search term is name order.
      (orderBy.value === "name" || (orderBy.value === "relevance" && !query.value)) &&
      showAlphabetRail(total.value, preferences.value.alphabetRailThreshold)
  );

  function cancelJump() {
    jumpSequence++;
    pendingJump = null;
  }
  // A count that returns after leaving must not push a search onto the next page.
  onUnmounted(cancelJump);

  // Everything that changes which results there are, or their order.
  const filterKey = computed(() => JSON.stringify(searchOptions(0)));
  watch([filterKey, queryImage, queryROI], cancelJump);

  async function scrollToResult(index: number) {
    // The results are hidden until the loading indicator's minimum time is up.
    const sequence = searchSequence;
    await until(loading).toBe(false);
    await nextTick();
    if (sequence !== searchSequence) return;
    const row = results.value?.querySelectorAll<HTMLElement>("[data-list-row]")[index];
    if (row) scrollBelowHeader(row);
  }

  async function jumpToLetter(letter: string) {
    cancelJump();
    const sequence = jumpSequence;
    const filters = filterKey.value;

    /** How many results match now, or sort before `nameBefore`. */
    async function count(nameBefore?: string) {
      const { data, error } = await api.items.ids({
        ...searchOptions(1),
        pageSize: 1,
        ...(nameBefore !== undefined && { nameBefore }),
      });
      if (error) throw new Error("count failed");
      return data.total;
    }

    let offset: number;
    try {
      // Not the total on screen: that may belong to filters since changed.
      offset = await serverJumpOffset(letter, orderDirection.value === "desc" ? "desc" : "asc", await count(), count);
    } catch {
      if (sequence === jumpSequence) toast.error(t("items.toast.failed_search_items"));
      return;
    }

    if (sequence !== jumpSequence || filters !== filterKey.value) {
      return;
    }

    // Always reload, even for the page on screen: its rows may be out of date.
    const target = pagePosition(offset, pageSize.value);
    pendingJump = {
      key: JSON.stringify(searchOptions(target.page)),
      index: target.index,
    };
    page.value = target.page;
    await search();
  }

  watchDebounced(
    [page, pageSize, query, selectedTags, selectedLocations, selectedEntityTypes],
    () => {
      // A change that was already searched for directly would only reload, and
      // so hide, the same results again.
      if (JSON.stringify(searchOptions()) !== requestedKey) {
        search();
      }
    },
    { debounce: 250, maxWait: 1000 }
  );
  async function submit() {
    if (restoreFailed) {
      await startRouteRestore(false);
      return;
    }
    cancelJump();

    // Reset Pagination
    page.value = 1;

    // Perform Search
    await search();
  }

  /** Changes several filters at once and searches from the first page. */
  async function applyFilterChange(change: () => void) {
    await restored;
    await restoreTask;
    if (left) return;
    cancelJump();
    searchLocked.value = true;
    change();
    page.value = 1;
    // Let the filters' watchers run while searching is locked.
    await nextTick();
    searchLocked.value = false;
    await search();
  }

  function dropImage() {
    queryImage.value = null;
    queryROI.value = null;
    revokePreview();
  }

  function clearFilters() {
    attachmentFilters.value = { ...attachmentSearchDefaults };
    attachmentFilterVersion.value++;
    dropImage();
    query.value = "";
    selectedLocations.value = [];
    selectedTags.value = [];
    selectedEntityTypes.value = [];
    fieldTuples.value = [];
    fieldSelector.value = false;
    includeArchived.value = false;
    insured.value = "all";
    photo.value = "all";
    negateTags.value = false;
    matchAllTags.value = false;
  }

  /** Drops every filter, which also gives up on any that could not be restored. */
  async function clearAll(then?: () => void) {
    await applyFilterChange(() => {
      restoreFailed = false;
      clearFilters();
      then?.();
    });
  }

  async function reset() {
    await clearAll(() => {
      orderBy.value = "relevance";
      orderDirection.value = "asc";
    });
  }

  const chips = computed(() =>
    filterChips({
      query: query.value,
      image: !!queryImage.value,
      locations: withPaths(selectedLocations.value, locationFlatTree.value),
      tags: withPaths(selectedTags.value, tagOptions.value),
      entityTypes: selectedEntityTypes.value,
      includeArchived: includeArchived.value,
      insured: insured.value,
      photo: photo.value,
      negateTags: negateTags.value,
      matchAllTags: matchAllTags.value,
      fields: fieldTuples.value,
    })
  );

  // Only when the list holds locations as well.
  const mixedResults = computed(
    () =>
      lookedUpAssetId.value !== null ||
      selectedEntityTypes.value.some(type => entityTypeStore.locationTypes.some(location => location.id === type.id))
  );

  const switches = [
    { key: "archived", model: includeArchived, label: "items.include_archive" },
    { key: "negateTags", model: negateTags, label: "items.exclude_tags" },
    { key: "matchAllTags", model: matchAllTags, label: "items.match_all_tags" },
    { key: "fields", model: fieldSelector, label: "items.filter_custom_fields" },
  ];
  const choices = [
    {
      key: "photo",
      model: photo,
      label: "items.photo",
      options: [
        { value: "all", label: "items.insured_all" },
        { value: "with", label: "items.with_photo" },
        { value: "without", label: "items.without_photo" },
      ],
    },
    {
      key: "insured",
      model: insured,
      label: "items.insured_filter",
      options: [
        { value: "all", label: "items.insured_all" },
        { value: "yes", label: "items.filters.insured_only" },
        { value: "no", label: "items.filters.uninsured_only" },
      ],
    },
  ];
  const orders = [
    { value: "relevance", label: "items.relevance" },
    { value: "name", label: "items.name" },
    { value: "createdAt", label: "global.created" },
    { value: "updatedAt", label: "items.updated_at" },
    { value: "assetId", label: "items.asset_id" },
    { value: "purchasePrice", label: "items.purchase_price" },
    { value: "estimatedMarketValue", label: "items.estimated_market_value" },
    { value: "location", label: "items.location" },
    { value: "quantity", label: "items.quantity" },
    { value: "insured", label: "items.insured" },
    { value: "archived", label: "items.archived" },
  ];

  const toggleRefs = {
    includeArchived,
    negateTags,
    matchAllTags,
  };

  async function removeFilter(chip: FilterChip) {
    await applyFilterChange(() => {
      switch (chip.type) {
        case "query":
          query.value = "";
          break;
        case "image":
          dropImage();
          break;
        // Replaced, not spliced: the search watches the arrays themselves.
        case "location":
          selectedLocations.value = selectedLocations.value.filter(l => l.id !== chip.id);
          break;
        case "tag":
          selectedTags.value = selectedTags.value.filter(t => t.id !== chip.id);
          break;
        case "entityType":
          selectedEntityTypes.value = selectedEntityTypes.value.filter(t => t.id !== chip.id);
          break;
        case "insured":
          insured.value = "all";
          break;
        case "photo":
          photo.value = "all";
          break;
        case "toggle":
          toggleRefs[chip.toggle].value = false;
          break;
        case "field":
          fieldTuples.value.splice(chip.index, 1);
          break;
      }
    });
  }

  const pagination = proxyRefs({
    page,
    pageSize,
    totalSize: total,
    setPage: (newPage: number) => {
      cancelJump();
      page.value = newPage;
    },
    fetchAllMatching,
    fetchExportRows: async () => fetchExportRows?.() ?? null,
  });

  // saved search

  const savedSearchName = ref("");

  function saveCurrentSearch() {
    const name = savedSearchName.value.trim();
    if (!name) {
      toast.error(t("items.toast.saved_search_name_required")); // TODO: add this translation
      return;
    }

    preferences.value.savedSearches.push({
      name,
      query: JSON.stringify(router.currentRoute.value.query),
      id: newSavedSearchId(
        typeof globalThis.crypto?.randomUUID === "function" ? () => globalThis.crypto.randomUUID() : undefined
      ),
    });

    savedSearchName.value = "";
    toast.success(t("items.toast.saved_search_saved")); // TODO: add this translation
  }

  function deleteSavedSearch(id: string) {
    const index = preferences.value.savedSearches.findIndex(s => s.id === id);
    if (index !== -1) {
      preferences.value.savedSearches.splice(index, 1);
      toast.success(t("items.toast.saved_search_deleted")); // TODO: add this translation
    }
  }

  async function applySavedSearch(id: string) {
    const savedSearch = preferences.value.savedSearches.find(s => s.id === id);

    const queryObj = parseSavedSearchQuery(savedSearch?.query);
    if (!queryObj) {
      toast.error(t("items.toast.failed_search_items"));
      return;
    }
    // The route watcher performs restoration, including browser back/forward.
    if (router.resolve({ query: queryObj }).fullPath === router.currentRoute.value.fullPath) {
      await startRouteRestore();
    } else {
      await router.push({ query: queryObj });
    }
  }
</script>

<template>
  <BaseContainer>
    <AppPageHeader :title="$t('menu.search')">
      <template #actions>
        <Button variant="outline" @click="openDialog(DialogID.ProductFind)">
          <MdiBarcodeScan />
          {{ $t("components.item.product_find.title") }}
        </Button>
      </template>
    </AppPageHeader>
    <div>
      <div class="flex items-start gap-2 md:gap-4">
        <div class="min-w-0 flex-1">
          <Input
            v-model:model-value="query"
            type="search"
            :aria-label="$t('global.search')"
            :placeholder="$t('global.search')"
            class="h-12"
            :disabled="!!queryImage"
          />
          <div v-if="imageSearchEnabled" class="flex items-center gap-2">
            <label class="cursor-pointer rounded border p-2">
              {{ $t("items.image_search.choose") }}
              <input class="sr-only" type="file" accept="image/png,image/jpeg,image/gif" @change="chooseImage" />
            </label>
            <Button v-if="queryImage" variant="outline" @click="clearImage">{{
              $t("items.image_search.clear")
            }}</Button>
          </div>
          <div v-if="queryImage" class="space-y-1">
            <div class="relative inline-block">
              <img
                :src="imagePreview"
                :alt="$t('items.image_search.alt')"
                draggable="false"
                class="block max-h-48 max-w-full cursor-crosshair touch-none"
                @pointerdown="startCrop"
                @pointermove="moveCrop"
                @pointerup="finishCrop"
                @pointercancel="dragStart = dragEnd = null"
              />
              <div
                v-if="displayedROI"
                class="pointer-events-none absolute border-2 border-white bg-black/20"
                :style="{
                  left: displayedROI.x * 100 + '%',
                  top: displayedROI.y * 100 + '%',
                  width: displayedROI.width * 100 + '%',
                  height: displayedROI.height * 100 + '%',
                }"
              />
            </div>
            <div class="flex items-center gap-2 text-xs">
              <span>{{ $t("items.image_search.hint") }}</span>
              <Button v-if="queryROI" size="sm" variant="outline" @click="clearCrop">{{
                $t("items.image_search.whole")
              }}</Button>
            </div>
          </div>
          <div v-if="lookedUpAssetId !== null" class="pl-2 pt-2 text-sm">
            <p>{{ $t("items.query_id", { id: lookedUpAssetId }) }}</p>
          </div>
        </div>
        <Button class="size-12 md:w-auto" :aria-label="$t('global.search')" @click.prevent="submit">
          <MdiLoading v-if="loading" class="animate-spin" />
          <MdiMagnify v-else />
          <span class="hidden md:inline">{{ $t("global.search") }}</span>
        </Button>
      </div>

      <fieldset :key="filterMenus" class="flex w-full min-w-0 flex-wrap gap-2 py-2" :disabled="restoring">
        <SearchFilter v-model="selectedLocations" :label="$t('global.locations')" :options="locationFlatTree" />
        <SearchFilter v-model="selectedTags" :label="$t('global.tags')" :options="tagOptions" />
        <SearchFilter v-model="selectedEntityTypes" :label="$t('global.entity_types')" :options="entityTypes" />
        <Popover>
          <PopoverTrigger as-child>
            <Button size="sm" variant="outline" class="group/filter">
              {{ $t("items.more_filters") }}
              <MdiChevronDown
                class="transition-transform group-data-[state=open]/filter:rotate-180"
                aria-hidden="true"
              />
            </Button>
          </PopoverTrigger>
          <PopoverContent
            class="z-40 flex max-h-[--reka-popover-content-available-height] w-80 max-w-[--reka-popover-content-available-width] flex-col gap-3 overflow-y-auto"
          >
            <Label
              v-for="{ key, model, label } in switches"
              :key="key"
              class="flex min-h-6 cursor-pointer items-center gap-3 coarse:min-h-11"
            >
              <Switch v-model="model.value" />
              {{ $t(label) }}
            </Label>
            <div v-for="{ key, model, label, options } in choices" :key="key" class="flex flex-col gap-2">
              <span class="text-sm font-medium leading-none">{{ $t(label) }}</span>
              <Select v-model="model.value">
                <SelectTrigger :aria-label="$t(label)">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="option in options" :key="option.value" :value="option.value">
                    {{ $t(option.label) }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>

            <Separator />
            <Button variant="outline" @click="reset"> {{ $t("items.reset_search") }} </Button>
          </PopoverContent>
        </Popover>
        <div class="grow" />
        <Popover>
          <PopoverTrigger as-child>
            <Button size="sm" variant="outline"> {{ $t("items.saved_searches") }}</Button>
          </PopoverTrigger>
          <PopoverContent class="z-40 w-[325px]" align="end">
            <p class="text-base">{{ $t("items.saved_searches") }}</p>
            <div class="mt-2 flex flex-col gap-1">
              <div v-for="saved in preferences.savedSearches" :key="saved.id" class="flex items-center gap-1">
                <Button
                  variant="ghost"
                  size="sm"
                  class="h-9 grow justify-start truncate"
                  @click="applySavedSearch(saved.id)"
                >
                  {{ saved.name }}
                </Button>
                <Button
                  variant="destructive-outline"
                  size="icon"
                  :aria-label="$t('global.delete_named', { name: saved.name })"
                  @click="deleteSavedSearch(saved.id)"
                >
                  <MdiDelete />
                </Button>
              </div>
              <p v-if="preferences.savedSearches.length === 0" class="text-sm text-muted-foreground">
                {{ $t("items.no_saved_searches") }}
              </p>
            </div>
            <Separator class="my-2" />
            <div class="flex items-center gap-2">
              <Input
                v-model="savedSearchName"
                :placeholder="$t('items.saved_search_name')"
                :aria-label="$t('items.saved_search_name')"
                @keydown.enter="saveCurrentSearch"
              />
              <Button class="h-10" @click="saveCurrentSearch">
                {{ $t("global.save") }}
              </Button>
            </div>
          </PopoverContent>
        </Popover>
        <Popover>
          <PopoverTrigger as-child>
            <Button size="sm" variant="outline"> {{ $t("items.tips") }}</Button>
          </PopoverTrigger>
          <PopoverContent class="z-40 w-[325px]" align="end">
            <p class="text-base">{{ $t("items.tips_sub") }}</p>
            <ul class="mt-1 list-disc pl-6 text-sm">
              <li>
                {{ $t("items.tip_1") }}
              </li>
              <li>
                {{ $t("items.tip_2") }}
              </li>
              <li>
                {{ $t("items.tip_3") }}
              </li>
              <li>
                {{ $t("items.tip_4") }}
              </li>
            </ul>
          </PopoverContent>
        </Popover>
      </fieldset>
      <div v-if="fieldSelector" class="flex flex-col gap-2 pb-2">
        <p>{{ $t("items.custom_fields") }}</p>
        <div v-for="(f, idx) in fieldTuples" :key="idx" class="flex flex-wrap gap-2">
          <div class="flex w-full flex-col gap-1 md:w-auto md:grow">
            <Label> {{ $t("items.field") }} </Label>
            <Select v-model="fieldTuples[idx]![0]" @update:model-value="chooseField(idx)">
              <SelectTrigger :aria-label="$t('items.field')">
                <SelectValue :placeholder="$t('items.select_field')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="field in allFields" :key="field" :value="field">
                  {{ field }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="flex w-full flex-col gap-1 md:w-auto md:grow">
            <Label> {{ $t("items.field_value") }} </Label>
            <Select v-model="fieldTuples[idx]![1]">
              <SelectTrigger :aria-label="$t('items.field_value')">
                <SelectValue :placeholder="$t('items.select_value')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="value in fieldValuesCache[f[0]]" :key="value" :value="value">
                  {{ value }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <Button
            variant="outline"
            type="button"
            size="icon"
            class="my-auto"
            :aria-label="$t('items.remove_field_filter', { name: f[0] || idx + 1 })"
            @click="fieldTuples.splice(idx, 1)"
          >
            <MdiDelete />
          </Button>
        </div>
        <Button variant="outline" type="button" size="sm" class="mt-2" @click="() => fieldTuples.push(['', ''])">
          {{ $t("items.add") }}
        </Button>
      </div>
    </div>

    <fieldset class="mb-3 min-w-0" :disabled="restoring">
      <ItemAttachmentFilters
        :key="attachmentFilterVersion"
        :entity-search="attachmentFilters"
        @applied="filterEntitiesByAttachment"
      />
    </fieldset>
    <fieldset class="mb-2 flex min-w-0 flex-wrap gap-2" :disabled="restoring">
      <template v-for="(value, key) in attachmentFilters" :key="key">
        <Button
          v-if="value"
          type="button"
          size="sm"
          variant="outline"
          @click="
            attachmentFilters = { ...attachmentFilters, [key]: '' };
            page = 1;
            search();
          "
        >
          {{ $t(`attachment_catalog.entity_filters.${key}`) }}: {{ value }} ×
        </Button>
      </template>
    </fieldset>
    <SearchActiveFilters :chips="chips" @remove="removeFilter" @clear="clearAll()" />
    <p v-if="typesMissing" role="status" class="mb-2 text-sm">
      {{ $t("items.types_missing") }}
    </p>
    <p v-if="offerLocations" class="mb-2 text-sm text-muted-foreground">
      {{ $t("items.locations_excluded") }}
      <button type="button" class="text-foreground underline" @click="searchLocations">
        {{ $t("items.search_locations") }}
      </button>
    </p>

    <section ref="results">
      <ItemViewSelectable
        :title="$t('global.results')"
        :items="items"
        :location-flat-tree="locationFlatTree"
        :pagination="pagination"
        :loading="loading"
        :mixed="mixedResults"
        disable-sort
        @refresh="async () => search()"
      >
        <!-- Similar images come by their likeness, whatever the order. -->
        <template v-if="!queryImage" #order>
          <Select v-model="orderBy">
            <SelectTrigger class="h-9 w-auto min-w-0 gap-2 coarse:h-11" :aria-label="$t('items.order_by')">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="order in orders" :key="order.value" :value="order.value">
                {{ $t(order.label) }}
              </SelectItem>
            </SelectContent>
          </Select>
          <Button
            size="icon"
            variant="outline"
            class="shrink-0"
            :aria-label="$t('items.order_direction_is', { direction: $t(`items.${orderDirection}`) })"
            data-order-direction
            @click="orderDirection = orderDirection === 'desc' ? 'asc' : 'desc'"
          >
            <component :is="orderDirection === 'desc' ? MdiSortDescending : MdiSortAscending" />
          </Button>
        </template>
      </ItemViewSelectable>
    </section>

    <AlphabetJump v-if="showRail" :list="results" @jump="jumpToLetter" />
  </BaseContainer>
</template>
