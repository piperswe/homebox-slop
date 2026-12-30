<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiDownload from "~icons/mdi/download";
  import MdiLoading from "~icons/mdi/loading";
  import MdiPrinter from "~icons/mdi/printer";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
  import { Checkbox } from "@/components/ui/checkbox";
  import { labelLayout, packedPageCapacity, printLabelInBrowser } from "~/lib/label-printing";
  import { readAutoLength } from "~/components/LabelTemplate/auto-length";
  import { downloadBlob } from "~/lib/share";

  // Asset ID labels: print-ahead tags for a range of asset IDs, rendered from a
  // label template. Asset IDs no item has yet get a label with just the ID and
  // its /a/<asset id> link, so tags can be applied when items arrive.

  const MAX_RANGE = 1000;

  const { t } = useI18n();
  const measurement = useMeasurement();

  defineProps<{ visible?: boolean }>();
  defineEmits<{ attention: []; queue: [] }>();

  const app = useNuxtApp();
  const auth = useAuthContext();
  const preferences = useViewPreferences();
  const tenant = computed(() => preferences.value.collectionId ?? auth.user?.defaultGroupId ?? null);
  const { templates, pending: templatesPending, error: templateError, refresh: refreshTemplates } = useLabelTemplates();
  const { presets, pending: presetsPending, error: presetsError, refresh: refreshPresets } = useLabelPresets();

  const selectedTemplateId = ref<string>("");
  const selectedTemplate = computed(() => templates.value?.find(tpl => tpl.id === selectedTemplateId.value) ?? null);

  // What is printed is the template as it is now. The list can be older than that, and it does not say where a design
  // starts on the page, nor whether its labels are as long as their text.
  const { template: details, error: detailsError, refresh: refreshDetails } = useLabelTemplate(selectedTemplateId);
  const waitingForDetails = computed(() => !!selectedTemplate.value && !details.value);

  // Labels per sheet for templates printed on sheets: their own layout, else their preset's (e.g. Avery 5160)
  const sheetCapacity = computed(() => {
    const tpl = details.value;
    const layout =
      tpl?.sheetLayout ?? (tpl?.preset ? presets.value?.find(p => p.key === tpl.preset)?.sheetLayout : undefined);
    return layout ? layout.columns * layout.rows : null;
  });

  const needsPreset = computed(() => Boolean(details.value?.preset && !details.value.sheetLayout));
  const waitingForPreset = computed(() => needsPreset.value && (presetsPending.value || !!presetsError.value));

  /** Continuous tape: a page per label, as long as the label. There are no positions and nothing to cut out. */
  const autoLength = computed(() => !sheetCapacity.value && readAutoLength(details.value?.canvasData));

  const startAssetId = ref(1);
  const endAssetId = ref(30);
  /** Counted from 1, as people count labels on a sheet. */
  const startPosition = ref(1);
  const skip = computed(() => (autoLength.value ? 0 : startPosition.value - 1));
  const pageSize = ref<"Letter" | "A4">("Letter");
  const showCutGuides = ref(false);
  const isRendering = ref(false);

  const automaticEnd = ref(true);
  const editedEnd = computed({
    get: () => endAssetId.value,
    set: value => {
      automaticEnd.value = false;
      endAssetId.value = value;
    },
  });
  /** How many labels a page has room for. After the last position the server would start on the first one again. */
  const pageCapacity = computed(
    () => sheetCapacity.value ?? (details.value ? packedPageCapacity(details.value, pageSize.value) : null)
  );
  const maxSkip = computed(() => Math.min(MAX_RANGE, (pageCapacity.value ?? MAX_RANGE + 1) - 1));
  const validSkip = computed(() => Number.isInteger(skip.value) && skip.value >= 0 && skip.value <= maxSkip.value);
  const validStart = computed(() => Number.isSafeInteger(startAssetId.value) && startAssetId.value >= 1);

  watch([sheetCapacity, startAssetId, validStart, skip, validSkip], ([capacity, start, canStart, offset, canSkip]) => {
    if (!automaticEnd.value || !capacity || !canStart || !canSkip) return;
    endAssetId.value = start + Math.min(capacity - offset - 1, MAX_RANGE - 1, Number.MAX_SAFE_INTEGER - start);
  });

  const labelCount = computed(() => endAssetId.value - startAssetId.value + 1);
  const rangeError = computed(() => {
    if (!validStart.value) return t("reports.label_generator.errors.start_invalid");
    if (!validSkip.value) return t("reports.label_generator.errors.skip_invalid", { max: maxSkip.value + 1 });
    if (!Number.isSafeInteger(endAssetId.value) || endAssetId.value < startAssetId.value) {
      return t("reports.label_generator.errors.end_before_start");
    }
    if (labelCount.value > MAX_RANGE) return t("reports.label_generator.errors.too_many", { max: MAX_RANGE });
    return null;
  });

  const canGenerate = computed(
    () =>
      !!selectedTemplate.value &&
      !waitingForPreset.value &&
      !waitingForDetails.value &&
      !rangeError.value &&
      !isRendering.value
  );

  // Kept until the page is left or the collection changes: a print window has its labels before it shows them, and
  // nothing may be printed after that.
  let lifetime = new AbortController();

  function cancelRender() {
    lifetime.abort();
    lifetime = new AbortController();
    isRendering.value = false;
  }

  watch([tenant, () => auth.sessionVersion], cancelRender, { flush: "sync" });
  onScopeDispose(cancelRender);

  async function generate(action: "download" | "print") {
    if (!canGenerate.value) return;
    const id = selectedTemplateId.value;
    const collection = tenant.value;
    const body = {
      startAssetId: startAssetId.value,
      endAssetId: endAssetId.value,
      skipLabels: skip.value,
      format: "pdf" as const,
      pageSize: pageSize.value,
      showCutGuides: showCutGuides.value,
    };
    const { signal } = lifetime;
    isRendering.value = true;
    const layout = labelLayout(details.value);
    let changed = false;
    async function render() {
      // Someone can have changed the sheet meanwhile, and the server counts the position on the sheet as it is now.
      await refreshDetails();
      signal.throwIfAborted();
      if (detailsError.value) throw new Error("Could not check the template");
      changed = labelLayout(details.value) !== layout;
      if (changed) throw new Error("The template has changed");
      const api = await app.runWithContext(() => useUserApi(collection));
      signal.throwIfAborted();
      const blob = await api.labelTemplates.renderAssets(id, body, signal);
      signal.throwIfAborted();
      return blob;
    }
    try {
      if (action === "download") {
        const blob = await render();
        if (signal.aborted) return;
        downloadBlob(blob, `asset-labels-${body.startAssetId}-${body.endAssetId}.pdf`);
        toast.success(t("components.label_template.toast.downloaded"));
      } else if (!(await printLabelInBrowser(render, signal)) && !signal.aborted) {
        toast.error(t("components.label_template.toast.render_failed"));
      }
    } catch {
      if (!signal.aborted)
        toast.error(
          t(changed ? "pages.label_templates.batch.template_changed" : "components.label_template.toast.render_failed")
        );
    } finally {
      if (!signal.aborted) isRendering.value = false;
    }
  }
</script>

<template>
  <div class="max-w-4xl">
    <p class="mb-4 text-sm text-muted-foreground">{{ $t("reports.label_generator.description") }}</p>
    <Card class="mb-6">
      <CardHeader>
        <CardTitle as="h2">{{ $t("components.label_template.print_dialog.template") }}</CardTitle>
        <CardDescription>{{ $t("reports.label_generator.template_hint") }}</CardDescription>
      </CardHeader>
      <CardContent>
        <div v-if="templatesPending" class="text-muted-foreground">{{ $t("global.loading") }}</div>
        <div v-else-if="templateError" class="space-y-2" role="alert">
          <p>{{ $t("reports.label_generator.errors.templates_load_failed") }}</p>
          <Button variant="outline" @click="refreshTemplates()">{{ $t("global.retry") }}</Button>
        </div>
        <div v-else-if="!templates || templates.length === 0" class="text-muted-foreground">
          {{ $t("pages.label_templates.batch.no_templates") }}
          <NuxtLink to="/label-templates" class="text-primary underline">
            {{ $t("pages.label_templates.batch.create_template") }}
          </NuxtLink>
        </div>
        <div v-else class="space-y-2">
          <Label for="template">{{ $t("components.label_template.print_dialog.select_template") }}</Label>
          <Select v-model="selectedTemplateId">
            <SelectTrigger id="template">
              <SelectValue :placeholder="$t('components.label_template.print_dialog.select_placeholder')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="tpl in templates" :key="tpl.id" :value="tpl.id">
                {{ tpl.name }} ({{ measurement.formatSize(tpl.width, tpl.height) }})
              </SelectItem>
            </SelectContent>
          </Select>
          <div v-if="waitingForDetails && detailsError" class="space-y-2" role="alert">
            <p>{{ $t("reports.label_generator.errors.template_load_failed") }}</p>
            <Button variant="outline" @click="refreshDetails()">{{ $t("global.retry") }}</Button>
          </div>
          <p v-else-if="waitingForDetails || (needsPreset && presetsPending)" class="text-sm">
            {{ $t("global.loading") }}
          </p>
          <div v-else-if="needsPreset && presetsError" class="space-y-2" role="alert">
            <p>{{ $t("reports.label_generator.errors.presets_load_failed") }}</p>
            <Button variant="outline" @click="refreshPresets()">{{ $t("global.retry") }}</Button>
          </div>
          <p v-else-if="sheetCapacity" class="text-sm text-muted-foreground">
            {{ $t("reports.label_generator.sheet_capacity", { count: sheetCapacity }) }}
          </p>
          <p v-else-if="pageCapacity && !autoLength" class="text-sm text-muted-foreground">
            {{ $t("reports.label_generator.page_capacity", { count: pageCapacity, page: pageSize }) }}
          </p>
        </div>
      </CardContent>
    </Card>

    <Card class="mb-6">
      <CardHeader>
        <CardTitle as="h2">{{ $t("reports.label_generator.range_title") }}</CardTitle>
        <CardDescription v-if="!autoLength">{{ $t("reports.label_generator.range_hint") }}</CardDescription>
      </CardHeader>
      <CardContent class="space-y-4">
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div class="space-y-2">
            <Label for="startAssetId">{{ $t("reports.label_generator.asset_start") }}</Label>
            <Input id="startAssetId" v-model.number="startAssetId" type="number" min="1" step="1" />
          </div>
          <div class="space-y-2">
            <Label for="endAssetId">{{ $t("reports.label_generator.asset_end") }}</Label>
            <Input id="endAssetId" v-model.number="editedEnd" type="number" min="1" step="1" />
          </div>
          <div v-if="!autoLength" class="space-y-2">
            <Label for="startPosition">{{ $t("pages.label_templates.batch.start_position") }}</Label>
            <Input
              id="startPosition"
              v-model.number="startPosition"
              type="number"
              min="1"
              :max="maxSkip + 1"
              step="1"
            />
          </div>
        </div>
        <p v-if="rangeError" class="text-sm text-destructive">{{ rangeError }}</p>
        <p v-else class="text-sm text-muted-foreground">
          {{ $t("reports.label_generator.label_count", { count: labelCount }) }}
        </p>

        <div v-if="!autoLength" class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div class="space-y-2">
            <Label for="pageSize">{{ $t("pages.label_templates.batch.page_size") }}</Label>
            <Select v-model="pageSize">
              <SelectTrigger id="pageSize">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="Letter">Letter ({{ measurement.formatSize(215.9, 279.4) }})</SelectItem>
                <SelectItem value="A4">A4 ({{ measurement.formatSize(210, 297) }})</SelectItem>
              </SelectContent>
            </Select>
            <p v-if="sheetCapacity" class="text-xs text-muted-foreground">
              {{ $t("reports.label_generator.page_size_sheet_hint") }}
            </p>
          </div>
          <div class="flex items-start gap-2 sm:mt-8">
            <Checkbox id="cutGuides" v-model="showCutGuides" class="mt-1" aria-describedby="cutGuidesHint" />
            <div class="space-y-1">
              <Label for="cutGuides" class="cursor-pointer text-sm font-normal">
                {{ $t("pages.label_templates.batch.show_cut_guides") }}
              </Label>
              <p id="cutGuidesHint" class="text-xs text-muted-foreground">
                {{ $t("pages.label_templates.batch.cut_guides_hint") }}
              </p>
            </div>
          </div>
        </div>

        <div class="flex flex-wrap gap-2">
          <Button :disabled="!canGenerate" @click="generate('download')">
            <MdiLoading v-if="isRendering" class="mr-2 size-4 animate-spin" />
            <MdiDownload v-else class="mr-2 size-4" />
            {{ $t("reports.label_generator.download_pdf") }}
          </Button>
          <Button variant="outline" :disabled="!canGenerate" @click="generate('print')">
            <MdiPrinter class="mr-2 size-4" />
            {{ $t("reports.label_generator.print_pdf") }}
          </Button>
        </div>
        <p class="text-xs text-muted-foreground">{{ $t("reports.label_generator.print_tip") }}</p>
      </CardContent>
    </Card>
  </div>
</template>
