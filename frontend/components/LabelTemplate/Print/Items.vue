<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { watchDebounced } from "@vueuse/core";
  import { toast } from "@/components/ui/sonner";
  import type { EntitySummary, TagSummary } from "~~/lib/api/types/data-contracts";
  import type { FlatTreeItem } from "~~/composables/use-location-helpers";
  import { useTagStore } from "~~/stores/tags";
  import { useLocationStore } from "~~/stores/locations";
  import MdiLoading from "~icons/mdi/loading";
  import MdiPrinter from "~icons/mdi/printer";
  import MdiDownload from "~icons/mdi/download";
  import MdiPlaylistPlus from "~icons/mdi/playlist-plus";
  import { usbSupported } from "~/lib/ptouch/usb";
  import MdiDesktopClassic from "~icons/mdi/desktop-classic";
  import MdiDrag from "~icons/mdi/drag";
  import { Input } from "~/components/ui/input";
  import { Button } from "@/components/ui/button";
  import { Label } from "@/components/ui/label";
  import { Checkbox } from "@/components/ui/checkbox";
  import { Badge } from "@/components/ui/badge";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import SearchFilter from "~/components/Search/Filter.vue";
  import {
    createLabelPreview,
    labelCopyCount,
    labelSheetInfo,
    labelSkipCount,
    latestLabelRequest,
    printLabelInBrowser,
    showCount,
  } from "~/lib/label-printing";

  const MAX_LABELS_PER_REQUEST = 500;
  const { t } = useI18n();
  const measurement = useMeasurement();

  defineProps<{ visible?: boolean }>();
  defineEmits<{ attention: []; queue: [] }>();

  // Nothing is downloaded or printed once the page is left or another collection is open.
  const closing = new AbortController();
  onScopeDispose(() => closing.abort());

  const api = useUserApi();
  const preferences = useViewPreferences();

  // ---------------------------------------------------------------------------
  // What to print: items or locations
  // ---------------------------------------------------------------------------
  type Kind = "items" | "locations";
  const kind = ref<Kind>("items");

  const loading = ref(false);
  const results = ref<EntitySummary[]>([]);
  const query = ref("");
  const resultPage = ref(1);
  const resultTotal = ref(0);
  const resultPageSize = 100;
  const resultPages = computed(() => Math.max(1, Math.ceil(resultTotal.value / resultPageSize)));
  const latestSearch = latestLabelRequest();
  let searchAbort: AbortController | undefined;

  const locationsStore = useLocationStore();
  const tagStore = useTagStore();
  const locationFlatTree = useFlatLocations();
  const tags = computed(() => tagStore.tags);
  const selectedLocations = ref<FlatTreeItem[]>([]);
  const selectedTags = ref<TagSummary[]>([]);

  onMounted(async () => {
    await Promise.all([locationsStore.ensureLocationsFetched(), tagStore.ensureAllTagsFetched()]);
    await search();
  });

  function invalidateSearch() {
    latestSearch.invalidate();
    searchAbort?.abort();
    results.value = [];
    loading.value = true;
  }

  async function search() {
    const token = latestSearch.start();
    searchAbort?.abort();
    const controller = new AbortController();
    searchAbort = controller;
    loading.value = true;
    const requestedPage = resultPage.value;
    const q = query.value.trim();
    try {
      if (kind.value === "locations") {
        const { data, error } = await api.items.getLocations({ filterChildren: false });
        if (!latestSearch.isCurrent(token)) return;
        if (error) throw new Error("locations");
        const filtered = (data ?? []).filter(l => !q || l.name.toLowerCase().includes(q.toLowerCase()));
        resultTotal.value = filtered.length;
        results.value = filtered.slice((requestedPage - 1) * resultPageSize, requestedPage * resultPageSize);
      } else {
        const { data, error } = await api.items.getAll(
          {
            q,
            parentIds: selectedLocations.value.map(l => l.id),
            tags: selectedTags.value.map(l => l.id),
            page: requestedPage,
            pageSize: resultPageSize,
          },
          undefined,
          controller.signal
        );
        if (!latestSearch.isCurrent(token)) return;
        if (error) throw new Error("items");
        results.value = data.items || [];
        resultTotal.value = data.total ?? results.value.length;
      }
      if (resultPage.value > resultPages.value) {
        resultPage.value = resultPages.value;
        void search();
      }
    } catch {
      if (latestSearch.isCurrent(token)) toast.error(t("items.toast.failed_search_items"));
    } finally {
      if (latestSearch.isCurrent(token)) loading.value = false;
    }
  }

  const searchInputs = [query, selectedTags, selectedLocations] as const;
  watch(
    searchInputs,
    () => {
      resultPage.value = 1;
      resultTotal.value = 0;
      invalidateSearch();
    },
    { flush: "sync", deep: true }
  );
  watchDebounced(searchInputs, search, { debounce: 250, maxWait: 1000, deep: true });
  watch(
    kind,
    () => {
      selectedIds.value = [];
      quantities.value = {};
      resultPage.value = 1;
      resultTotal.value = 0;
      invalidateSearch();
      void search();
    },
    { flush: "sync" }
  );

  function changePage(delta: number) {
    const next = resultPage.value + delta;
    if (next < 1 || next > resultPages.value || loading.value) return;
    resultPage.value = next;
    invalidateSearch();
    void search();
  }

  // ---------------------------------------------------------------------------
  // Selection (ordered) and copies
  // ---------------------------------------------------------------------------
  const selectedIds = ref<string[]>([]);
  const quantities = ref<Record<string, number>>({});
  const getQuantity = (id: string) => labelCopyCount(quantities.value[id] ?? 1);
  const setQuantity = (id: string, qty: number) => {
    quantities.value[id] = labelCopyCount(qty);
  };

  const positionErrorId = useId();

  const isSelected = (id: string) => selectedIds.value.includes(id);
  function toggle(id: string, on?: boolean) {
    const has = isSelected(id);
    const want = on ?? !has;
    if (want && !has) selectedIds.value = [...selectedIds.value, id];
    if (!want && has) selectedIds.value = selectedIds.value.filter(x => x !== id);
  }
  const allSelected = computed(() => results.value.length > 0 && results.value.every(r => isSelected(r.id)));
  function toggleAll() {
    if (allSelected.value) {
      const pageIds = new Set(results.value.map(row => row.id));
      selectedIds.value = selectedIds.value.filter(id => !pageIds.has(id));
    } else {
      const current = new Set(selectedIds.value);
      selectedIds.value = [...selectedIds.value, ...results.value.filter(r => !current.has(r.id)).map(r => r.id)];
    }
  }

  // A selection outlives the search that found it, so keep the names too.
  const names = new Map<string, string>();
  watch(results, list => list.forEach(row => names.set(row.id, row.name)));

  const orderOf = (id: string) => selectedIds.value.indexOf(id) + 1;
  const totalLabels = computed(() => selectedIds.value.reduce((sum, id) => sum + getQuantity(id), 0));
  const expandedIds = computed(() => selectedIds.value.flatMap(id => Array(getQuantity(id)).fill(id) as string[]));

  // Drag to reorder among selected rows
  const dragId = ref<string | null>(null);
  function onDragStart(id: string) {
    if (isSelected(id)) dragId.value = id;
  }
  function onDrop(targetId: string) {
    const from = dragId.value;
    dragId.value = null;
    if (!from || from === targetId || !isSelected(targetId)) return;
    const order = selectedIds.value.filter(x => x !== from);
    order.splice(order.indexOf(targetId), 0, from);
    selectedIds.value = order;
  }

  // ---------------------------------------------------------------------------
  // Template, sheet options, destination
  // ---------------------------------------------------------------------------
  const { templates, pending: templatesPending, refresh: refreshTemplates } = useLabelTemplates();
  const {
    presets,
    find: findPreset,
    title: presetTitle,
    error: presetsError,
    refresh: refreshPresets,
  } = useLabelPresetLookup();
  const explicitTemplateId = ref("");
  const selectedTemplate = computed(() => {
    const list = templates.value;
    return (
      list?.find(tpl => tpl.id === explicitTemplateId.value) ??
      list?.find(tpl => tpl.id === preferences.value.defaultTemplateId) ??
      list?.[0] ??
      null
    );
  });
  const selectedTemplateId = computed({
    get: () => selectedTemplate.value?.id ?? "",
    set: id => (explicitTemplateId.value = id),
  });
  watch(templates, list => {
    if (list && !list.some(template => template.id === explicitTemplateId.value)) explicitTemplateId.value = "";
  });
  const preset = computed(() => findPreset(selectedTemplate.value?.preset));
  // Until the presets are here, the template of a sheet looks like one for a single label.
  const waitingForPreset = computed(
    () => !!selectedTemplate.value?.preset && !selectedTemplate.value.sheetLayout && !presets.value
  );
  const sheetInfo = computed(() => labelSheetInfo(selectedTemplate.value, preset.value));
  const isSheet = computed(() => sheetInfo.value.isSheet);
  const perSheet = computed(() => sheetInfo.value.perSheet);

  /** Counted from 1, as people count labels on a sheet. As it was typed, so it can also be empty or too high. */
  const startPosition = ref<number | string>(1);
  const validPosition = computed(() => {
    const position = startPosition.value;
    return (
      !isSheet.value || (Number.isInteger(position) && Number(position) >= 1 && Number(position) <= perSheet.value)
    );
  });
  const skipLabels = computed(() =>
    isSheet.value && validPosition.value ? labelSkipCount(Number(startPosition.value) - 1, perSheet.value) : 0
  );
  watch(perSheet, count => {
    // While the templates are loaded again nothing is known of the sheet.
    if (!templates.value) return;
    if (!validPosition.value || !count) startPosition.value = 1;
  });
  const showCutGuides = ref(false);
  const pageSize = ref<"Letter" | "A4">("Letter");
  const sheetCount = computed(() =>
    perSheet.value ? Math.ceil((totalLabels.value + skipLabels.value) / perSheet.value) : 0
  );

  const { printLabels, printLocationLabels } = useDirectPrint();
  const { labelPrinting } = useServerLabelPrinting();

  const DOWNLOAD = "_download";
  const BROWSER = "_browser";
  const SERVER = "_server";
  const destination = ref<string>(DOWNLOAD);

  interface Destination {
    id: string;
    label: string;
    icon: Component;
    hint?: string;
    disabled?: boolean;
  }
  const destinations = computed<Destination[]>(() => {
    const list: Destination[] = [
      {
        id: DOWNLOAD,
        label:
          isSheet.value || totalLabels.value > 1
            ? t("pages.label_templates.batch.download_pdf")
            : t("pages.label_templates.batch.download_png"),
        icon: MdiDownload,
        hint: isSheet.value ? t("pages.label_templates.batch.sheets_need_pdf") : undefined,
      },
      { id: BROWSER, label: t("pages.label_templates.batch.print_browser"), icon: MdiDesktopClassic },
    ];
    if (labelPrinting.value) {
      // Server-side printing renders one label per page; sheets go out as PDF.
      list.push({
        id: SERVER,
        label: t("components.label_template.print_dialog.label_printer"),
        icon: MdiPrinter,
        disabled: isSheet.value,
        hint: isSheet.value
          ? t("pages.label_templates.batch.printer_not_for_sheets")
          : t("components.label_template.print_dialog.label_printer_hint"),
      });
    }
    return list;
  });
  watch(destinations, list => {
    if (list.find(d => d.id === destination.value)?.disabled) destination.value = DOWNLOAD;
  });
  // Prefer the server's label printer once we know it exists, unless the user already chose
  let destinationTouched = false;
  function pickDestination(id: string) {
    destinationTouched = true;
    destination.value = id;
  }
  watch(
    [labelPrinting, isSheet, waitingForPreset],
    ([enabled, sheet, waiting]) => {
      if (enabled && !sheet && !waiting && !destinationTouched) {
        destination.value = SERVER;
      }
    },
    { immediate: true }
  );

  // Sheet preview (first sheet) or a single label
  const preview = createLabelPreview();
  const { url: previewUrl, loading: isLoadingPreview } = preview;

  /** Makes the labels with the settings of now, whenever it is called. */
  function renderJob(format: "png" | "pdf", ids: string[]): () => Promise<Blob> {
    const template = selectedTemplateId.value;
    const body = {
      format,
      pageSize: pageSize.value,
      showCutGuides: showCutGuides.value,
      skipLabels: skipLabels.value,
      canvasData: "",
    };
    return kind.value === "locations"
      ? () => api.labelTemplates.renderLocations(template, { ...body, locationIds: ids })
      : () => api.labelTemplates.render(template, { ...body, itemIds: ids });
  }

  async function updatePreview() {
    if (!selectedTemplateId.value || waitingForPreset.value || !validPosition.value) {
      preview.clear();
      return;
    }
    const slots = Math.min(MAX_LABELS_PER_REQUEST, Math.max(1, perSheet.value - skipLabels.value));
    const ids = isSheet.value ? expandedIds.value.slice(0, slots) : selectedIds.value.slice(0, 1);
    if (ids.length === 0) {
      preview.clear();
      return;
    }
    await preview.update(renderJob("png", ids));
  }
  // The sheet of the same template can be another one now, without any other of these changing.
  const templateVersion = computed(() => selectedTemplate.value?.updatedAt);
  const previewInputs = [
    selectedTemplateId,
    templateVersion,
    expandedIds,
    isSheet,
    skipLabels,
    validPosition,
    waitingForPreset,
    showCutGuides,
    pageSize,
    kind,
  ] as const;
  watch(previewInputs, preview.clear, { deep: true, flush: "sync" });
  watchDebounced(previewInputs, updatePreview, { debounce: 400, deep: true });

  // ---------------------------------------------------------------------------
  // Go
  // ---------------------------------------------------------------------------
  const isWorking = ref(false);
  const isBusy = computed(() => isWorking.value);
  const ready = computed(() => !!selectedTemplateId.value && selectedIds.value.length > 0 && !isBusy.value);
  const overRequestLimit = computed(() => totalLabels.value > MAX_LABELS_PER_REQUEST);
  const canGo = computed(
    () => ready.value && !overRequestLimit.value && !waitingForPreset.value && validPosition.value
  );

  const queueLabels = useQueueLabels();
  const canQueue = computed(() => !isSheet.value && !!preset.value?.tapeMm && usbSupported());

  function addToQueue() {
    if (!ready.value || !canQueue.value) return;
    queueLabels(
      selectedIds.value.map(id => ({
        templateId: selectedTemplateId.value,
        kind: kind.value === "locations" ? "location" : "item",
        entityId: id,
        name: names.get(id) ?? id,
        copies: getQuantity(id),
      }))
    );
  }

  const summary = computed(() => {
    const base = t("pages.label_templates.batch.summary", {
      labels: totalLabels.value,
      count: selectedIds.value.length,
      template: selectedTemplate.value?.name ?? "",
    });
    return isSheet.value && sheetCount.value
      ? `${base} · ${t("pages.label_templates.batch.sheet_count", { count: sheetCount.value })}`
      : base;
  });

  const actionLabel = computed(() => {
    if (destination.value === DOWNLOAD) {
      // How many sheets nothing makes is not a number to promise.
      if (isSheet.value)
        return totalLabels.value
          ? t("pages.label_templates.batch.action_download_pdf_sheets", { count: sheetCount.value })
          : t("pages.label_templates.batch.download_pdf");
      return totalLabels.value > 1
        ? t("pages.label_templates.batch.action_download_pdf_labels", { count: totalLabels.value })
        : t("pages.label_templates.batch.action_download_png");
    }
    if (destination.value === BROWSER)
      return t("pages.label_templates.batch.action_print_browser", { count: totalLabels.value });
    return t("pages.label_templates.batch.send_to_printer", { count: totalLabels.value });
  });

  function triggerDownload(blob: Blob, filename: string) {
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
  }

  async function go() {
    const template = selectedTemplate.value;
    if (!canGo.value || !template) return;
    isWorking.value = true;
    // All of it as it is at the click, whatever is changed until the server has answered.
    const target = destination.value;
    const pdf = isSheet.value || totalLabels.value > 1;
    const format = pdf ? "pdf" : "png";
    const labels = selectedIds.value.map(id => ({ id, quantity: getQuantity(id) }));
    const job = renderJob(format, pdf ? expandedIds.value : selectedIds.value);
    const printerJob = kind.value === "locations" ? printLocationLabels : printLabels;
    // The first template is only a suggestion, and another one can take that place.
    explicitTemplateId.value = template.id;
    let changed = false;
    async function check() {
      changed = !(await isSameTemplate(api.labelTemplates, template!));
      closing.signal.throwIfAborted();
      if (changed) {
        void refreshTemplates();
        throw new Error("The template has changed");
      }
    }
    try {
      if (target === DOWNLOAD) {
        await check();
        const blob = await job();
        if (closing.signal.aborted) return;
        triggerDownload(blob, `labels-batch-${Date.now()}.${format}`);
        toast.success(t("components.label_template.toast.downloaded"));
      } else if (target === BROWSER) {
        const opened = await printLabelInBrowser(async () => {
          await check();
          return job();
        }, closing.signal);
        if (closing.signal.aborted) return;
        if (!opened) {
          toast.error(t("components.label_template.toast.print_failed"));
          return;
        }
        toast.success(t("components.label_template.toast.printed"));
      } else if (target === SERVER) {
        await check();
        const result = await printerJob(template.id, labels);
        if (!result?.success) {
          toast.error(result?.message || t("pages.label_templates.batch.direct_print_failed"));
          return;
        }
        toast.success(
          result.message || t("pages.label_templates.batch.direct_print_success", { count: result.labelCount })
        );
      }
    } catch {
      if (closing.signal.aborted) return;
      toast.error(
        t(
          changed
            ? "pages.label_templates.batch.template_changed"
            : target === SERVER
              ? "components.label_template.toast.print_failed"
              : "components.label_template.toast.render_failed"
        )
      );
    } finally {
      isWorking.value = false;
    }
  }

  onBeforeUnmount(() => {
    latestSearch.invalidate();
    searchAbort?.abort();
    preview.clear();
  });
</script>

<template>
  <div>
    <div class="grid grid-cols-1 gap-4 lg:grid-cols-[minmax(0,1fr)_400px]">
      <!-- Left: pick what to print -->
      <section class="flex min-h-[420px] flex-col rounded-lg border bg-card">
        <div class="flex flex-col gap-3 border-b p-4">
          <div class="flex flex-wrap items-center gap-2">
            <Input
              v-model="query"
              type="search"
              :placeholder="$t('global.search')"
              :aria-label="$t('global.search')"
              class="min-w-[min(12rem,100%)] flex-1"
            />
            <template v-if="kind === 'items'">
              <SearchFilter v-model="selectedLocations" :label="$t('global.locations')" :options="locationFlatTree" />
              <SearchFilter v-model="selectedTags" :label="$t('global.tags')" :options="tags" />
            </template>
            <div role="group" class="inline-flex h-9 overflow-hidden rounded-md border text-sm">
              <button
                type="button"
                class="px-3"
                :class="kind === 'items' ? 'bg-accent font-semibold' : 'text-muted-foreground'"
                :aria-pressed="kind === 'items'"
                @click="kind = 'items'"
              >
                {{ $t("pages.label_templates.batch.kind_items") }}
              </button>
              <button
                type="button"
                class="border-l px-3"
                :class="kind === 'locations' ? 'bg-accent font-semibold' : 'text-muted-foreground'"
                :aria-pressed="kind === 'locations'"
                @click="kind = 'locations'"
              >
                {{ $t("pages.label_templates.batch.kind_locations") }}
              </button>
            </div>
          </div>
          <div class="flex items-center justify-between text-sm text-muted-foreground">
            <label class="flex items-center gap-2">
              <Checkbox
                :model-value="allSelected"
                :disabled="loading"
                :aria-label="$t('pages.label_templates.batch.select_all')"
                @update:model-value="toggleAll"
              />
              {{
                $t("pages.label_templates.batch.results_selected", {
                  results: resultTotal,
                  selected: selectedIds.length,
                })
              }}
            </label>
            <span class="hidden sm:inline">{{ $t("pages.label_templates.batch.drag_hint") }}</span>
          </div>
          <div v-if="resultPages > 1" class="flex flex-wrap items-center justify-between gap-2 text-sm">
            <Button variant="outline" size="sm" :disabled="loading || resultPage <= 1" @click="changePage(-1)">
              {{ $t("items.prev_page") }}
            </Button>
            <span>{{ resultPage }} / {{ resultPages }}</span>
            <Button variant="outline" size="sm" :disabled="loading || resultPage >= resultPages" @click="changePage(1)">
              {{ $t("items.next_page") }}
            </Button>
          </div>
        </div>

        <div v-if="loading" class="flex flex-1 items-center justify-center py-12">
          <MdiLoading class="size-6 animate-spin text-muted-foreground" />
        </div>
        <div
          v-else-if="results.length === 0"
          class="flex flex-1 items-center justify-center p-8 text-center text-sm text-muted-foreground"
        >
          {{ $t("pages.label_templates.batch.no_items") }}
        </div>
        <ul v-else class="max-h-[60vh] divide-y overflow-y-auto">
          <li
            v-for="row in results"
            :key="row.id"
            class="flex flex-wrap items-center gap-3 px-4 py-2"
            :class="{ 'bg-primary/5': isSelected(row.id) }"
            :draggable="isSelected(row.id)"
            @dragstart="onDragStart(row.id)"
            @dragover.prevent
            @drop="onDrop(row.id)"
          >
            <Checkbox
              :model-value="isSelected(row.id)"
              :aria-label="row.name"
              @update:model-value="toggle(row.id, $event === true)"
            />
            <!-- With large text the copies go to a line of their own. -->
            <div class="min-w-20 flex-1">
              <div class="truncate font-medium">{{ row.name }}</div>
              <div class="truncate text-xs text-muted-foreground">
                <template v-if="kind === 'items'">
                  {{ row.parent?.name || $t("pages.label_templates.batch.no_location") }}
                  <span v-if="row.assetId && row.assetId !== '0'" class="ml-2">#{{ row.assetId }}</span>
                </template>
                <template v-else>
                  {{ $t("pages.label_templates.batch.item_count", { count: row.itemCount ?? 0 }) }}
                </template>
              </div>
            </div>
            <template v-if="isSelected(row.id)">
              <Badge variant="secondary" class="shrink-0 px-1.5">
                <span class="sr-only">{{ $t("pages.label_templates.batch.order") }} </span>{{ orderOf(row.id) }}
              </Badge>
              <MdiDrag class="hidden size-4 shrink-0 cursor-grab text-muted-foreground sm:block" aria-hidden="true" />
            </template>
            <Input
              :model-value="getQuantity(row.id)"
              type="number"
              min="1"
              max="100"
              class="ml-auto h-8 w-16 px-1 text-center"
              :disabled="!isSelected(row.id)"
              :aria-label="$t('components.label_template.print_dialog.copies')"
              @update:model-value="setQuantity(row.id, Number($event))"
              @change="showCount($event, getQuantity(row.id))"
            />
          </li>
        </ul>
      </section>

      <!-- Right: template, output, destination -->
      <aside class="flex flex-col gap-4">
        <section class="space-y-3 rounded-lg border bg-card p-4">
          <div class="flex items-center justify-between">
            <Label class="text-sm font-semibold">{{ $t("components.label_template.print_dialog.template") }}</Label>
            <NuxtLink to="/label-templates" class="text-xs text-muted-foreground hover:underline">
              {{ $t("components.label_template.print_dialog.manage_templates") }}
            </NuxtLink>
          </div>
          <div v-if="templatesPending && !templates" class="text-sm text-muted-foreground">
            {{ $t("global.loading") }}
          </div>
          <div v-else-if="!templates" class="space-y-2 text-sm" role="alert">
            <p>{{ $t("reports.label_generator.errors.templates_load_failed") }}</p>
            <Button variant="outline" size="sm" @click="refreshTemplates()">{{ $t("global.retry") }}</Button>
          </div>
          <div v-else-if="templates.length === 0" class="text-sm text-muted-foreground">
            {{ $t("pages.label_templates.batch.no_templates") }}
            <NuxtLink to="/label-templates" class="text-primary underline">
              {{ $t("pages.label_templates.batch.create_template") }}
            </NuxtLink>
          </div>
          <Select v-else v-model="selectedTemplateId">
            <SelectTrigger :aria-label="$t('components.label_template.print_dialog.select_placeholder')">
              <SelectValue :placeholder="$t('components.label_template.print_dialog.select_placeholder')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="tpl in templates" :key="tpl.id" :value="tpl.id">
                {{ tpl.name }}
                <span class="ml-1 text-muted-foreground">· {{ measurement.formatSize(tpl.width, tpl.height) }}</span>
              </SelectItem>
            </SelectContent>
          </Select>
          <div v-if="waitingForPreset && presetsError" class="space-y-2 text-sm" role="alert">
            <p>{{ $t("reports.label_generator.errors.presets_load_failed") }}</p>
            <Button variant="outline" size="sm" @click="refreshPresets()">{{ $t("global.retry") }}</Button>
          </div>
          <p v-else-if="waitingForPreset" class="text-xs text-muted-foreground">{{ $t("global.loading") }}</p>
          <p v-else-if="selectedTemplate?.preset" class="text-xs text-muted-foreground">
            {{ presetTitle(selectedTemplate.preset) }}
          </p>

          <div class="flex flex-col items-center gap-2 rounded-lg bg-muted/60 p-3">
            <div v-if="isLoadingPreview" class="flex h-32 items-center justify-center text-sm text-muted-foreground">
              {{ $t("components.label_template.print_dialog.loading_preview") }}
            </div>
            <img
              v-else-if="previewUrl"
              :src="previewUrl"
              alt=""
              class="max-h-64 max-w-full rounded-sm bg-white shadow"
            />
            <div v-else class="flex h-32 items-center justify-center text-center text-sm text-muted-foreground">
              {{ $t("pages.label_templates.batch.preview_hint") }}
            </div>
            <span v-if="isSheet && selectedIds.length" class="text-xs text-muted-foreground">
              {{ $t("pages.label_templates.batch.sheet_preview", { per: perSheet, sheets: sheetCount }) }}
            </span>
          </div>

          <div v-if="isSheet" class="flex flex-wrap items-center gap-3 text-sm">
            <label class="flex items-center gap-2">
              {{ $t("pages.label_templates.batch.start_position") }}
              <Input
                v-model.number="startPosition"
                type="number"
                min="1"
                :max="Math.max(perSheet, 1)"
                step="1"
                class="h-8 w-16 px-1 text-center"
                :aria-invalid="!validPosition"
                :aria-describedby="validPosition ? undefined : positionErrorId"
              />
            </label>
            <label class="flex items-center gap-2">
              <Checkbox v-model="showCutGuides" />
              {{ $t("pages.label_templates.batch.show_cut_guides") }}
            </label>
            <label class="ml-auto flex items-center gap-2">
              {{ $t("pages.label_templates.batch.page_size") }}
              <Select v-model="pageSize">
                <SelectTrigger class="h-8 w-24">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="Letter">Letter</SelectItem>
                  <SelectItem value="A4">A4</SelectItem>
                </SelectContent>
              </Select>
            </label>
            <p v-if="!validPosition" :id="positionErrorId" class="basis-full text-sm text-destructive" role="status">
              {{ $t("reports.label_generator.errors.skip_invalid", { max: perSheet }) }}
            </p>
            <p class="basis-full text-xs text-muted-foreground">
              {{ $t("pages.label_templates.batch.start_position_hint", { count: perSheet }) }}
              {{ $t("pages.label_templates.batch.cut_guides_hint") }}
            </p>
          </div>
        </section>

        <section class="space-y-2 rounded-lg border bg-card p-4">
          <Label class="text-sm font-semibold">{{ $t("components.label_template.print_dialog.send_to") }}</Label>
          <div role="radiogroup" class="flex flex-col gap-1.5">
            <button
              v-for="dest in destinations"
              :key="dest.id"
              type="button"
              role="radio"
              :aria-checked="destination === dest.id"
              :disabled="dest.disabled"
              class="flex items-center gap-3 rounded-md border px-3 py-2 text-left text-sm disabled:cursor-not-allowed disabled:opacity-50"
              :class="destination === dest.id ? 'border-primary bg-primary/5 font-medium ring-1 ring-primary' : ''"
              @click="pickDestination(dest.id)"
            >
              <component :is="dest.icon" class="size-4 shrink-0 text-muted-foreground" />
              <span class="min-w-0 flex-auto break-words">{{ dest.label }}</span>
              <span
                v-if="dest.hint"
                class="min-w-0 max-w-[45%] truncate text-right text-xs font-normal text-muted-foreground"
                >{{ dest.hint }}</span
              >
            </button>
          </div>
          <p v-if="!labelPrinting" class="text-xs text-muted-foreground">
            {{ $t("components.label_template.print_dialog.server_print_disabled_hint") }}
          </p>
        </section>
      </aside>
    </div>

    <!-- Footer -->
    <div
      class="sticky bottom-0 mt-4 flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-card px-4 py-3 shadow-sm"
    >
      <div class="text-sm text-muted-foreground">
        <span v-if="selectedIds.length">{{ summary }}</span>
        <span v-else>{{ $t("pages.label_templates.batch.nothing_selected") }}</span>
        <p v-if="overRequestLimit" class="text-destructive" role="status">
          {{ $t("pages.label_templates.batch.request_limit", { max: MAX_LABELS_PER_REQUEST }) }}
        </p>
      </div>
      <div class="flex flex-wrap gap-2">
        <Button variant="outline" :disabled="selectedIds.length === 0" @click="selectedIds = []">
          {{ $t("pages.label_templates.batch.clear_selection") }}
        </Button>
        <Button v-if="canQueue" variant="outline" :disabled="!ready" @click="addToQueue">
          <MdiPlaylistPlus class="mr-2 size-4" />
          {{ $t("components.label_template.queue.add") }}
        </Button>
        <Button class="h-auto min-h-9 whitespace-normal" :disabled="!canGo" @click="go">
          <MdiLoading v-if="isBusy" class="mr-2 size-4 animate-spin" />
          <MdiPrinter v-else class="mr-2 size-4" />
          {{ actionLabel }}
        </Button>
      </div>
    </div>
  </div>
</template>
