<script setup lang="ts">
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { useEventListener } from "@vueuse/core";
  import { toast } from "@/components/ui/sonner";
  import MdiContentSave from "~icons/mdi/content-save";
  import MdiMinus from "~icons/mdi/minus";
  import MdiPlus from "~icons/mdi/plus";
  import MdiFitToScreen from "~icons/mdi/fit-to-screen";
  import MdiPrinterPos from "~icons/mdi/printer-pos";
  import MdiDelete from "~icons/mdi/delete";
  import MdiLoading from "~icons/mdi/loading";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Badge } from "@/components/ui/badge";
  import AppBackLink from "~/components/App/BackLink.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import { asRecordError, canonicalRecordId, isRecordId, recordFailure } from "~~/lib/record-state";
  import BaseContainer from "@/components/Base/Container.vue";
  import LabelTemplateEditorCanvas from "~/components/LabelTemplate/Editor/Canvas.vue";
  import LabelTemplateEditorToolRail, { type AlignTarget } from "~/components/LabelTemplate/Editor/ToolRail.vue";
  import LabelTemplateEditorTextToolbar from "~/components/LabelTemplate/Editor/TextToolbar.vue";
  import LabelTemplateEditorBarcodePanel from "~/components/LabelTemplate/Editor/BarcodePanel.vue";
  import LabelTemplateEditorTransformPanel, {
    type EditorUnit,
  } from "~/components/LabelTemplate/Editor/TransformPanel.vue";
  import LabelTemplateEditorLayerPanel from "~/components/LabelTemplate/Editor/LayerPanel.vue";
  import LabelTemplateEditorPreviewPanel from "~/components/LabelTemplate/Editor/PreviewPanel.vue";
  import LabelTemplateEditorSheetLayoutPanel from "~/components/LabelTemplate/Editor/SheetLayoutPanel.vue";
  import LabelTemplateEditorLabelSettings, {
    type EditorSettings,
    type DisplaySettings,
  } from "~/components/LabelTemplate/Editor/LabelSettings.vue";
  import {
    DEFAULT_LABEL_BORDER,
    LABEL_BORDER_KEY,
    readLabelBorder,
    withLabelBorder,
    withStored,
    type LabelBorder,
  } from "~/components/LabelTemplate/Editor/label-border";
  import { validLabelTemplate, validSheetGeometry } from "~/lib/label-template-validation";
  import { changePreset, presetOfSize } from "~/lib/label-preset";
  import { AUTO_LENGTH_KEY, readAutoLength, withAutoLength } from "~/components/LabelTemplate/auto-length";
  import type { EntitySummary, LabelmakerSheetLayout, LabelTemplateOut } from "~/lib/api/types/data-contracts";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();
  const route = useRoute();
  const templateId = computed(() => canonicalRecordId(route.params.id as string));

  const { template, pending, error: loadError, refresh, scopeKey } = useLabelTemplate(templateId);
  usePageTitle(() => template.value?.name);
  const savedTemplate = shallowRef<LabelTemplateOut | null>(null);
  const confirm = useConfirm();
  const { readOnly } = useConnectivity();
  let active = true;
  onBeforeUnmount(() => (active = false));
  const { update } = useLabelTemplateActions();
  const { presets } = useLabelPresets();
  const { title: presetTitle } = useLabelPresetLookup();
  const { labelPrinting } = useServerLabelPrinting();
  const { printLabels } = useDirectPrint();

  // ---------------------------------------------------------------------------
  // Editable copies of the template's settings and canvas
  // ---------------------------------------------------------------------------
  const settings = reactive<EditorSettings>({
    name: "",
    description: "",
    width: 62,
    height: 29,
    preset: "",
    dpi: 300,
    isShared: false,
  });

  const display = reactive<DisplaySettings>({
    showRuler: true,
    showGrid: false,
    snapToGrid: false,
    gridSize: 10,
  });

  // The border is part of canvasData, so it is saved with the design and
  // rendered by the server; here it is edited as its own small object.
  const border = reactive<LabelBorder>({ ...DEFAULT_LABEL_BORDER });

  // The unit follows the user's measurement preference; the toggle below changes it
  const measurement = useMeasurement();
  const preferences = useViewPreferences();
  const unit = computed<EditorUnit>({
    get: () => (measurement.isImperial.value ? "in" : "mm"),
    set: value => {
      preferences.value.measurementSystem = value === "in" ? "imperial" : "metric";
    },
  });
  const localCanvasData = ref<Record<string, unknown>>({});

  // Page layout for sheet printing (null follows the preset) and the printer calibration offset
  const sheetLayout = ref<LabelmakerSheetLayout | null>(null);
  const autoLength = ref(false);
  const offsetX = ref(0);
  const offsetY = ref(0);
  const selectedPreset = computed(() => presets.value?.find(p => p.key === settings.preset) ?? null);
  // A label with its own size may still be a common one. It is only said: a preset also
  // decides how a sheet is printed, so taking it over is up to the user.
  const sameSizePreset = computed(() =>
    !settings.preset && !sheetLayout.value && !autoLength.value
      ? (presetOfSize(settings, presets.value ?? []) ?? null)
      : null
  );
  const presetName = computed(() => {
    if (settings.preset) return presetTitle(settings.preset);
    if (!sameSizePreset.value) return t("components.label_template.form.preset_custom");
    return t("components.label_template.form.preset_custom_same_size", {
      preset: presetTitle(sameSizePreset.value.key),
    });
  });

  function loadFromTemplate(tpl: LabelTemplateOut) {
    savedTemplate.value = tpl;
    settings.name = tpl.name;
    settings.description = tpl.description ?? "";
    settings.width = tpl.width;
    settings.height = tpl.height;
    settings.preset = tpl.preset || "";
    settings.dpi = tpl.dpi;
    settings.isShared = tpl.isShared;
    localCanvasData.value = tpl.canvasData ?? {};
    Object.assign(border, readLabelBorder(tpl.canvasData));
    autoLength.value = readAutoLength(tpl.canvasData);
    sheetLayout.value = tpl.sheetLayout ? { ...tpl.sheetLayout } : null;
    offsetX.value = tpl.offsetX ?? 0;
    offsetY.value = tpl.offsetY ?? 0;
  }

  // Never over a design that has loaded meanwhile.
  const unavailable = useUnavailableOffline(
    () => {
      if (!savedTemplate.value) void refresh();
    },
    () => pending.value
  );
  watch([template, loadError], () => {
    const failure = asRecordError(loadError.value);
    if (failure) unavailable(failure);
    else if (template.value) unavailable({});
  });

  watch(
    scopeKey,
    () => {
      savedTemplate.value = null;
      // What the last collection was waiting for no longer matters.
      unavailable({});
    },
    { flush: "sync" }
  );
  watch(
    [template, scopeKey],
    ([tpl]) => {
      if (!savedTemplate.value && tpl?.id === templateId.value) loadFromTemplate(tpl);
    },
    { immediate: true }
  );

  // A custom layout is measured for one sheet; picking another preset drops it
  // so the new preset's layout applies.
  watch(
    () => settings.preset,
    preset => {
      const tpl = savedTemplate.value;
      const saved = {
        preset: tpl?.preset || "",
        width: tpl?.width ?? settings.width,
        height: tpl?.height ?? settings.height,
        dpi: tpl?.dpi ?? settings.dpi,
        autoLength: readAutoLength(tpl?.canvasData),
      };
      const change = changePreset(preset, saved, presets.value ?? []);
      Object.assign(settings, change.settings);
      autoLength.value = change.autoLength;
      sheetLayout.value = change.dropSheetLayout ? null : tpl?.sheetLayout ? { ...tpl.sheetLayout } : null;
    }
  );

  /** The design with the settings of the label that live beside it. What was not changed stays as it is stored. */
  function withLabelSettings(design: Record<string, unknown>) {
    const stored = savedTemplate.value?.canvasData;
    const sameBorder = stableStringify(readLabelBorder(stored)) === stableStringify(border);
    const data = sameBorder ? withStored(design, stored, LABEL_BORDER_KEY) : withLabelBorder(design, border);
    return readAutoLength(stored) === autoLength.value
      ? withStored(data, stored, AUTO_LENGTH_KEY)
      : withAutoLength(data, autoLength.value);
  }

  watch([border, autoLength], () => {
    localCanvasData.value = withLabelSettings(localCanvasData.value);
  });

  // The API returns JSON objects with sorted keys while the editor builds them
  // in insertion order, so compare canvas data independent of key order.
  function stableStringify(value: unknown): string {
    if (Array.isArray(value)) return `[${value.map(stableStringify).join(",")}]`;
    if (value && typeof value === "object") {
      const o = value as Record<string, unknown>;
      return `{${Object.keys(o)
        .sort()
        .map(k => `${JSON.stringify(k)}:${stableStringify(o[k])}`)
        .join(",")}}`;
    }
    return JSON.stringify(value) ?? "null";
  }

  const isDirty = computed(() => {
    const tpl = savedTemplate.value;
    if (!tpl) return false;
    const settingsChanged =
      settings.name !== tpl.name ||
      settings.description !== (tpl.description ?? "") ||
      settings.width !== tpl.width ||
      settings.height !== tpl.height ||
      settings.preset !== (tpl.preset || "") ||
      settings.dpi !== tpl.dpi ||
      settings.isShared !== tpl.isShared ||
      offsetX.value !== (tpl.offsetX ?? 0) ||
      offsetY.value !== (tpl.offsetY ?? 0) ||
      stableStringify(sheetLayout.value) !== stableStringify(tpl.sheetLayout ?? null);
    const canvasChanged = stableStringify(localCanvasData.value) !== stableStringify(tpl.canvasData ?? {});
    return settingsChanged || canvasChanged;
  });

  async function confirmDiscard() {
    if (!isDirty.value) return true;
    return !(
      await confirm.open({
        title: t("confirm.discard_changes"),
        message: t("components.label_template.editor.confirm_discard"),
        tone: "destructive",
      })
    ).isCanceled;
  }

  onBeforeRouteLeave(confirmDiscard);
  onBeforeRouteUpdate((to, from) => (to.params.id === from.params.id ? true : confirmDiscard()));

  useEventListener(window, "beforeunload", (e: BeforeUnloadEvent) => {
    if (isDirty.value) e.preventDefault();
  });

  const sizeLabel = computed(() => measurement.formatSize(settings.width, settings.height));

  // ---------------------------------------------------------------------------
  // Canvas interaction
  // ---------------------------------------------------------------------------
  const canvasRef = ref<InstanceType<typeof LabelTemplateEditorCanvas> | null>(null);
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const selectedObject = ref<any>(null);
  // Fabric mutates objects in place, which Vue cannot see; the panels re-read
  // the selection whenever this counter moves.
  const selectionRevision = ref(0);
  const isSaving = ref(false);
  const isTestPrinting = ref(false);
  const activeTab = ref<"element" | "layers" | "label">("element");
  const previewItem = ref<EntitySummary | null>(null);

  interface LayerItem {
    index: number;
    type: string;
    name: string;
    visible: boolean;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    object: any;
  }
  const layers = ref<LayerItem[]>([]);
  watch(scopeKey, () => {
    selectedObject.value = null;
    previewItem.value = null;
    layers.value = [];
    selectionRevision.value++;
  });

  const selectedType = computed(() => String(selectedObject.value?.type || "").toLowerCase());
  const isTextSelected = computed(() => ["textbox", "i-text", "itext", "text"].includes(selectedType.value));
  const selectedTypeLabel = computed(() => {
    if (!selectedObject.value) return "";
    if (selectedObject.value.data?.type === "barcode") {
      return t("components.label_template.editor.element.type_barcode");
    }
    const map: Record<string, string> = {
      textbox: "type_text",
      "i-text": "type_text",
      itext: "type_text",
      text: "type_text",
      rect: "type_rect",
      line: "type_line",
      image: "type_image",
      group: "type_group",
    };
    return t(`components.label_template.editor.element.${map[selectedType.value] ?? "type_group"}`);
  });

  const selectionCount = computed(() => canvasRef.value?.selectionCount ?? 0);
  const canUndo = computed(() => canvasRef.value?.canUndo ?? false);
  const canRedo = computed(() => canvasRef.value?.canRedo ?? false);
  const zoomLevel = computed(() => canvasRef.value?.zoomLevel ?? 1);

  function refreshLayers() {
    layers.value = canvasRef.value?.getLayers() || [];
  }

  function handleCanvasUpdate(data: Record<string, unknown>) {
    if (savedTemplate.value?.id !== templateId.value) return;
    // Fabric serialises only its own objects; keep the label-level settings with them.
    localCanvasData.value = withLabelSettings(data);
    nextTick(() => refreshLayers());
  }

  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  function handleSelectionChanged(obj: any) {
    selectedObject.value = obj;
    selectionRevision.value++;
    // Jump to the element tab on selection unless the user is working in the layer list
    if (obj && activeTab.value !== "layers") activeTab.value = "element";
  }

  const quickFields = ["name", "asset_id", "location", "location_path", "serial_number", "tags", "current_date"];

  function handleInsertField(fieldName: string) {
    canvasRef.value?.insertField(fieldName);
  }

  function handleAlign(target: AlignTarget) {
    canvasRef.value?.alignSelected(target);
  }

  async function handleAddImage(file: File) {
    try {
      await canvasRef.value?.addImage(file);
    } catch {
      toast.error(t("components.label_template.editor.tools.image_failed"));
    }
  }

  function handleDeleteSelected() {
    canvasRef.value?.deleteSelected();
    selectedObject.value = null;
  }

  function handleUpdateObject(updates: Record<string, unknown>) {
    canvasRef.value?.updateSelectedObject(updates);
  }

  function withLayerRefresh(fn: (index: number) => void) {
    return (index: number) => {
      fn(index);
      nextTick(() => refreshLayers());
    };
  }
  const bringForward = withLayerRefresh(i => canvasRef.value?.bringForward(i));
  const sendBackward = withLayerRefresh(i => canvasRef.value?.sendBackward(i));
  const bringToFront = withLayerRefresh(i => canvasRef.value?.bringToFront(i));
  const sendToBack = withLayerRefresh(i => canvasRef.value?.sendToBack(i));
  const toggleVisibility = withLayerRefresh(i => canvasRef.value?.toggleLayerVisibility(i));

  // ---------------------------------------------------------------------------
  // Save / test print
  // ---------------------------------------------------------------------------
  async function handleSave(): Promise<boolean> {
    if (!savedTemplate.value || !canvasReady.value || isSaving.value || readOnly.value) return false;
    canvasRef.value?.commitTextEditing();
    if (!settings.name.trim()) {
      toast.error(t("components.label_template.validation.name_required"));
      return false;
    }

    const outputFormat = (savedTemplate.value.outputFormat as "png" | "pdf") || "png";
    if (!validLabelTemplate({ ...settings, outputFormat })) {
      toast.error(t("components.label_template.validation.invalid_settings"));
      return false;
    }
    if (!validSheetGeometry(sheetLayout.value, offsetX.value, offsetY.value)) {
      toast.error(t("components.label_template.editor.sheet.invalid"));
      return false;
    }

    const id = templateId.value;
    const scope = scopeKey.value;
    const current = () => active && scope === scopeKey.value && id === templateId.value;
    settings.name = settings.name.trim();
    isSaving.value = true;
    try {
      const saved = await update(id, {
        id,
        name: settings.name,
        description: settings.description,
        width: settings.width,
        height: settings.height,
        preset: settings.preset || "",
        isShared: settings.isShared,
        outputFormat,
        dpi: settings.dpi,
        canvasData: localCanvasData.value,
        sheetLayout: sheetLayout.value,
        offsetX: offsetX.value,
        offsetY: offsetY.value,
      });
      if (!current()) return false;
      if (!saved || saved.id !== id) throw new Error("Missing saved label template");
      savedTemplate.value = saved;
      toast.success(t("components.label_template.toast.updated"));
      return true;
    } catch {
      if (current()) toast.error(t("components.label_template.toast.update_failed"));
      return false;
    } finally {
      if (current()) isSaving.value = false;
    }
  }

  const canvasReady = ref(false);
  watch(scopeKey, () => {
    canvasReady.value = false;
    isSaving.value = false;
    isTestPrinting.value = false;
    selectedObject.value = null;
  });

  function onCanvasReady() {
    canvasReady.value = true;
    refreshLayers();
  }

  const canTestPrint = computed(
    () => !!previewItem.value && labelPrinting.value && !readOnly.value && canvasReady.value
  );
  const testPrintHint = computed(() => {
    if (!labelPrinting.value) return t("components.label_template.editor.toast.test_print_needs_server");
    if (!previewItem.value) return t("components.label_template.editor.toast.test_print_needs_item");
    return t("components.label_template.editor.header.test_print_hint");
  });

  async function handleTestPrint() {
    const preview = previewItem.value?.id;
    if (!preview || !canTestPrint.value || isSaving.value || isTestPrinting.value) return;
    const id = templateId.value;
    const scope = scopeKey.value;
    const current = () => active && scope === scopeKey.value && id === templateId.value;
    canvasRef.value?.commitTextEditing();
    isTestPrinting.value = true;
    try {
      // The printer renders the saved template, so persist pending edits first.
      if (isDirty.value) {
        const ok = await handleSave();
        if (!ok || isDirty.value) return;
      }
      if (!current() || readOnly.value || previewItem.value?.id !== preview) return;
      const result = await printLabels(id, [preview], 1);
      if (!current()) return;
      if (result?.success) {
        toast.success(result.message || t("components.label_template.editor.toast.test_print_sent"));
      } else {
        toast.error(result?.message || t("components.label_template.editor.toast.test_print_failed"));
      }
    } catch {
      if (current()) toast.error(t("components.label_template.editor.toast.test_print_failed"));
    } finally {
      if (current()) isTestPrinting.value = false;
    }
  }

  const canvasDataJson = computed(() =>
    localCanvasData.value && Object.keys(localCanvasData.value).length > 0 ? JSON.stringify(localCanvasData.value) : ""
  );

  const tabs = computed(() => [
    {
      id: "element" as const,
      label: t("components.label_template.editor.tabs.element"),
      count: undefined,
    },
    {
      id: "layers" as const,
      label: t("components.label_template.editor.tabs.layers"),
      count: layers.value.length,
    },
    {
      id: "label" as const,
      label: t("components.label_template.editor.tabs.label"),
      count: undefined,
    },
  ]);
</script>

<template>
  <BaseContainer class="max-w-none">
    <template v-if="savedTemplate && savedTemplate.id === templateId">
      <!-- Header -->
      <h1 class="sr-only">{{ settings.name }}</h1>
      <AppBackLink class="mb-1" to="/label-templates" :label="$t('menu.label_templates')" />
      <div class="mb-3 flex flex-wrap items-center gap-3 rounded-lg border bg-card px-3 py-2">
        <Input
          v-model="settings.name"
          :aria-label="$t('components.label_template.editor.header.name_label')"
          class="h-9 w-56 border-transparent text-base font-semibold shadow-none hover:border-input focus-visible:border-input"
        />
        <Badge v-if="isDirty" variant="outline" class="border-amber-300 bg-amber-50 text-amber-800">
          {{ $t("components.label_template.editor.header.unsaved") }}
        </Badge>

        <div class="ml-auto flex flex-wrap items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            class="h-auto min-h-9 max-w-full flex-wrap justify-start gap-x-2 gap-y-0 whitespace-normal py-1 text-left"
            @click="activeTab = 'label'"
          >
            <span class="font-semibold">
              {{ presetName }}
            </span>
            <span class="text-muted-foreground">{{ sizeLabel }} · {{ settings.dpi }} dpi</span>
          </Button>
          <div
            role="group"
            :aria-label="$t('components.label_template.editor.header.units')"
            class="inline-flex h-9 overflow-hidden rounded-md border text-sm"
          >
            <button
              type="button"
              class="px-3"
              :class="unit === 'mm' ? 'bg-accent font-semibold' : 'text-muted-foreground'"
              :aria-pressed="unit === 'mm'"
              @click="unit = 'mm'"
            >
              mm
            </button>
            <button
              type="button"
              class="border-l px-3"
              :class="unit === 'in' ? 'bg-accent font-semibold' : 'text-muted-foreground'"
              :aria-pressed="unit === 'in'"
              @click="unit = 'in'"
            >
              in
            </button>
          </div>
          <Button
            variant="outline"
            size="sm"
            class="h-9"
            :disabled="!canTestPrint || isTestPrinting || isSaving"
            :title="testPrintHint"
            @click="handleTestPrint"
          >
            <MdiLoading v-if="isTestPrinting" class="mr-2 size-4 animate-spin" />
            <MdiPrinterPos v-else class="mr-2 size-4" />
            {{ $t("components.label_template.editor.header.test_print") }}
          </Button>
          <Button v-write-guard :disabled="isSaving || !canvasReady" class="h-9" @click="handleSave">
            <MdiContentSave class="mr-2 size-4" />
            {{ $t("global.save") }}
          </Button>
        </div>
      </div>

      <div class="flex flex-col gap-3 lg:flex-row lg:items-start">
        <!-- Tool rail -->
        <LabelTemplateEditorToolRail
          :has-selection="selectionCount > 0"
          :selection-count="selectionCount"
          :can-undo="canUndo"
          :can-redo="canRedo"
          @add-text="canvasRef?.addText()"
          @add-barcode="(format, source) => canvasRef?.addBarcode(format, source)"
          @add-shape="type => canvasRef?.addShape(type)"
          @add-image="handleAddImage"
          @align="handleAlign"
          @align-selection="target => canvasRef?.alignWithinSelection(target)"
          @undo="canvasRef?.undo()"
          @redo="canvasRef?.redo()"
          @delete-selected="handleDeleteSelected"
        />

        <!-- Workspace -->
        <div class="flex min-w-0 flex-1 flex-col gap-3">
          <div class="rounded-lg border bg-muted/40 p-4 pt-2">
            <!--
              The row keeps its height when nothing is selected; otherwise the canvas
              jumps down when the toolbar appears mid-drag and the text lands off the label.
            -->
            <div class="mb-2 flex min-h-[50px] items-center">
              <LabelTemplateEditorTextToolbar
                v-if="isTextSelected"
                class="min-w-0 flex-1"
                :selected-object="selectedObject"
                :revision="selectionRevision"
                :unit="unit"
                @update-object="handleUpdateObject"
                @insert-field="handleInsertField"
              />
              <span v-else class="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                {{ $t("components.label_template.editor.design") }}
              </span>
            </div>
            <div class="flex flex-col gap-6 2xl:flex-row 2xl:items-start">
              <!-- Design -->
              <section
                class="flex min-w-0 shrink-0 flex-col gap-2"
                :aria-label="$t('components.label_template.editor.design')"
              >
                <!-- Keep the canvas for this design, but never reuse its objects/history for another template. -->
                <LabelTemplateEditorCanvas
                  :key="scopeKey"
                  ref="canvasRef"
                  :width="settings.width"
                  :height="settings.height"
                  :dpi="settings.dpi"
                  :canvas-data="localCanvasData"
                  :snap-to-grid="display.snapToGrid"
                  :show-grid="display.showGrid"
                  :grid-size="display.gridSize"
                  :label-border="border"
                  :show-ruler="display.showRuler"
                  :ruler-unit="unit === 'mm' ? 'metric' : 'imperial'"
                  @update:canvas-data="handleCanvasUpdate"
                  @selection-changed="handleSelectionChanged"
                  @loaded="onCanvasReady"
                  @load-error="toast.error(t('components.template.toast.load_failed'))"
                />

                <!-- Zoom + canvas toggles -->
                <div class="flex flex-wrap items-center gap-2 text-sm">
                  <Button
                    variant="outline"
                    size="icon"
                    class="size-7"
                    :disabled="zoomLevel <= 0.25"
                    :aria-label="$t('components.label_template.editor.zoom.out')"
                    @click="canvasRef?.zoomOut()"
                  >
                    <MdiMinus class="size-4" />
                  </Button>
                  <span class="w-12 text-center font-medium">{{ Math.round(zoomLevel * 100) }}%</span>
                  <Button
                    variant="outline"
                    size="icon"
                    class="size-7"
                    :disabled="zoomLevel >= 4"
                    :aria-label="$t('components.label_template.editor.zoom.in')"
                    @click="canvasRef?.zoomIn()"
                  >
                    <MdiPlus class="size-4" />
                  </Button>
                  <Button variant="outline" size="sm" class="h-7 px-2 text-xs" @click="canvasRef?.zoomToFit()">
                    <MdiFitToScreen class="mr-1 size-3" />
                    {{ $t("components.label_template.editor.zoom.fit") }}
                  </Button>
                  <Button variant="outline" size="sm" class="h-7 px-2 text-xs" @click="canvasRef?.zoomTo100()">
                    100%
                  </Button>
                  <span class="mx-1 h-4 w-px bg-border" />
                  <label class="flex items-center gap-1.5 text-xs text-muted-foreground">
                    <Checkbox v-model="display.showGrid" />
                    {{ $t("components.label_template.editor.display.grid") }}
                  </label>
                  <label class="flex items-center gap-1.5 text-xs text-muted-foreground">
                    <Checkbox v-model="display.snapToGrid" />
                    {{ $t("components.label_template.editor.display.snap") }}
                  </label>
                  <label class="flex items-center gap-1.5 text-xs text-muted-foreground">
                    <Checkbox v-model="display.showRuler" />
                    {{ $t("components.label_template.editor.display.rulers") }}
                  </label>
                </div>
              </section>

              <!-- Live print preview -->
              <LabelTemplateEditorPreviewPanel
                :key="scopeKey"
                :template-id="templateId"
                :canvas-data="localCanvasData"
                :canvas-data-json="canvasDataJson"
                :width="settings.width"
                :height="settings.height"
                :dpi="settings.dpi"
                @update:item="previewItem = $event"
              />
            </div>
          </div>
        </div>

        <!-- Inspector -->
        <aside
          class="flex w-full shrink-0 flex-col rounded-lg border bg-card lg:w-80"
          :aria-label="$t('components.label_template.editor.inspector')"
        >
          <div role="tablist" class="flex border-b text-sm">
            <button
              v-for="tab in tabs"
              :key="tab.id"
              type="button"
              role="tab"
              :aria-selected="activeTab === tab.id"
              class="flex h-10 flex-1 items-center justify-center gap-1.5 border-b-2 px-2"
              :class="
                activeTab === tab.id ? 'border-primary font-semibold' : 'border-transparent text-muted-foreground'
              "
              @click="activeTab = tab.id"
            >
              {{ tab.label }}
              <span v-if="tab.count !== undefined" class="text-xs text-muted-foreground">{{ tab.count }}</span>
            </button>
          </div>

          <div class="p-4">
            <!-- Element -->
            <div v-if="activeTab === 'element'">
              <div
                v-if="!selectedObject"
                class="rounded-md border border-dashed p-4 text-center text-sm text-muted-foreground"
              >
                {{ $t("components.label_template.editor.element.no_selection") }}
              </div>
              <div v-else class="space-y-4">
                <div class="flex items-center justify-between">
                  <span class="text-sm font-semibold">{{ selectedTypeLabel }}</span>
                  <Button
                    variant="outline"
                    size="icon"
                    class="size-7"
                    :aria-label="$t('components.label_template.editor.tools.delete')"
                    @click="handleDeleteSelected"
                  >
                    <MdiDelete class="size-4" />
                  </Button>
                </div>
                <LabelTemplateEditorTransformPanel
                  :selected-object="selectedObject"
                  :revision="selectionRevision"
                  :unit="unit"
                  @update-object="handleUpdateObject"
                />
                <LabelTemplateEditorBarcodePanel
                  v-if="selectedObject?.data?.type === 'barcode'"
                  :selected-object="selectedObject"
                  :revision="selectionRevision"
                  :dpi="settings.dpi"
                  @update-object="handleUpdateObject"
                />
                <div v-if="isTextSelected" class="space-y-2">
                  <span class="text-sm font-semibold">
                    {{ $t("components.label_template.editor.element.insert_field") }}
                  </span>
                  <div class="flex flex-wrap gap-1.5">
                    <Button
                      v-for="field in quickFields"
                      :key="field"
                      variant="outline"
                      size="sm"
                      class="h-7 rounded-full px-2.5 text-xs"
                      @click="handleInsertField(field)"
                    >
                      +
                      {{ $t(`components.label_template.editor.data_fields.${field}`) }}
                    </Button>
                  </div>
                </div>
              </div>
            </div>

            <!-- Layers -->
            <LabelTemplateEditorLayerPanel
              v-else-if="activeTab === 'layers'"
              :layers="layers"
              :selected-object="selectedObject"
              @select-layer="canvasRef?.selectLayerByIndex($event)"
              @bring-forward="bringForward"
              @send-backward="sendBackward"
              @bring-to-front="bringToFront"
              @send-to-back="sendToBack"
              @toggle-visibility="toggleVisibility"
            />

            <!-- Label -->
            <div v-else class="space-y-5">
              <LabelTemplateEditorLabelSettings
                v-model="settings"
                v-model:display="display"
                v-model:border="border"
                v-model:auto-length="autoLength"
                :presets="presets ?? []"
                :same-size-preset="sameSizePreset"
              />
              <div class="border-t pt-4">
                <LabelTemplateEditorSheetLayoutPanel
                  v-model:sheet-layout="sheetLayout"
                  v-model:offset-x="offsetX"
                  v-model:offset-y="offsetY"
                  :preset="selectedPreset"
                  :label-width="settings.width"
                  :label-height="settings.height"
                />
              </div>
            </div>
          </div>
        </aside>
      </div>
    </template>

    <DetailStatus
      v-else
      record="label_template"
      :state="pending ? 'loading' : recordFailure(asRecordError(loadError), isRecordId(templateId))"
      @retry="refresh()"
    />
  </BaseContainer>
</template>
