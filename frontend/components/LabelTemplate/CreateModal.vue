<template>
  <BaseModal
    hide-footer
    :dialog-id="DialogID.CreateLabelTemplate"
    :title="$t('components.label_template.create_modal.title')"
  >
    <!-- Converted units rarely land on the inputs' step, so native validation is off. -->
    <form class="flex flex-col gap-4" novalidate @submit.prevent="handleSubmit">
      <div class="space-y-2">
        <Label for="name">{{ $t("components.label_template.form.name") }}</Label>
        <Input id="name" v-model="form.name" :placeholder="$t('components.label_template.form.name_placeholder')" />
      </div>

      <div class="space-y-2">
        <Label for="description">{{ $t("components.label_template.form.description") }}</Label>
        <Textarea
          id="description"
          v-model="form.description"
          :placeholder="$t('components.label_template.form.description_placeholder')"
          rows="2"
        />
      </div>

      <div class="space-y-2">
        <Label for="starter">{{ $t("components.label_template.create_modal.start_from") }}</Label>
        <Select :model-value="starter" @update:model-value="handleStarterChange">
          <SelectTrigger id="starter">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="blank">{{ $t("components.label_template.create_modal.starter_blank") }}</SelectItem>
            <SelectItem v-for="s in STARTERS" :key="s.key" :value="s.key">
              {{ $t(`components.label_template.create_modal.starter_${s.key}`) }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="space-y-2">
        <Label for="preset">{{ $t("components.label_template.form.label_preset") }}</Label>
        <Select :model-value="form.preset || 'none'" @update:model-value="handlePresetChange">
          <SelectTrigger id="preset">
            <SelectValue :placeholder="$t('components.label_template.form.preset_placeholder')">
              <template v-if="selectedPreset">
                {{ [selectedPreset.brand, selectedPreset.name].filter(Boolean).join(" ") }} ({{
                  presetSize(selectedPreset)
                }})
              </template>
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="none">{{ $t("components.label_template.form.preset_custom") }}</SelectItem>
            <template v-for="group in presetGroups" :key="`${group.brand}-${group.category}`">
              <div class="px-2 py-1.5 text-xs font-semibold text-muted-foreground">
                {{ group.label }}
              </div>
              <SelectItem v-for="preset in group.presets" :key="preset.key" :value="preset.key">
                {{ preset.name }}
                <span v-if="preset.twoColor" class="ml-1 font-medium text-red-600 dark:text-red-400">
                  {{ $t("components.label_template.form.two_color") }}
                </span>
                <span class="text-muted-foreground"> ({{ presetSize(preset) }}) </span>
              </SelectItem>
            </template>
          </SelectContent>
        </Select>
        <p class="text-xs text-muted-foreground">
          <template v-if="selectedPreset?.sheetLayout">
            {{
              $t("components.label_template.form.sheet_preset_hint", {
                cols: selectedPreset.sheetLayout.columns,
                rows: selectedPreset.sheetLayout.rows,
              })
            }}
          </template>
          <template v-else-if="selectedPreset?.twoColor">
            {{ $t("components.label_template.form.two_color_hint") }}
          </template>
          <template v-else-if="isTape">
            {{ $t("components.label_template.form.tape_hint") }}
          </template>
          <template v-else-if="selectedPreset?.continuous">
            {{ $t("components.label_template.form.continuous_hint") }}
          </template>
          <template v-else-if="selectedPreset">
            {{ $t("components.label_template.form.die_cut_hint") }}
          </template>
          <template v-else>
            {{ $t("components.label_template.form.preset_hint") }}
          </template>
        </p>
      </div>

      <div class="grid grid-cols-2 gap-4">
        <div class="space-y-2">
          <Label for="width">{{ $t("components.label_template.form.width") }}</Label>
          <LabelTemplateMeasurementInput id="width" v-model="form.width" :min="1" :disabled="isWidthLocked" />
        </div>
        <div class="space-y-2">
          <Label for="height">{{ $t("components.label_template.form.height") }}</Label>
          <LabelTemplateMeasurementInput id="height" v-model="form.height" :min="1" :disabled="isHeightLocked" />
        </div>
      </div>

      <div class="space-y-2">
        <Label for="dpi">{{ $t("components.label_template.form.dpi") }}</Label>
        <Select :model-value="String(form.dpi)" :disabled="isTape" @update:model-value="v => (form.dpi = Number(v))">
          <SelectTrigger id="dpi">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="150">{{ $t("components.label_template.form.dpi_option", { dpi: 150 }) }}</SelectItem>
            <SelectItem value="180">{{ $t("components.label_template.form.dpi_option", { dpi: 180 }) }}</SelectItem>
            <SelectItem value="203">{{ $t("components.label_template.form.dpi_option", { dpi: 203 }) }}</SelectItem>
            <SelectItem value="300">{{
              $t("components.label_template.form.dpi_recommended", { dpi: 300 })
            }}</SelectItem>
            <SelectItem value="600">{{ $t("components.label_template.form.dpi_option", { dpi: 600 }) }}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div class="flex items-center justify-between">
        <div class="space-y-0.5">
          <Label for="shared">{{ $t("components.label_template.form.share_with_group") }}</Label>
          <p class="text-xs text-muted-foreground">
            {{ $t("components.label_template.form.share_description") }}
          </p>
        </div>
        <Switch id="shared" v-model="form.isShared" />
      </div>

      <div class="flex justify-end gap-2 pt-2">
        <Button type="button" variant="outline" @click="closeDialog(DialogID.CreateLabelTemplate)">
          {{ $t("global.cancel") }}
        </Button>
        <Button v-write-guard type="submit" :disabled="isSubmitting">
          {{ $t("global.add") }}
        </Button>
      </div>
    </form>
  </BaseModal>
</template>

<script setup lang="ts">
  import { validLabelTemplate } from "~/lib/label-template-validation";
  import { labelPresetDimensions } from "~/lib/label-preset";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import { Textarea } from "@/components/ui/textarea";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Switch } from "@/components/ui/switch";
  import { useDialog, DialogID } from "@/components/ui/dialog-provider/utils";
  import BaseModal from "@/components/App/CreateModal.vue";
  import type { LabelTemplateCreate, LabelmakerLabelPreset } from "~/lib/api/types/data-contracts";
  import LabelTemplateMeasurementInput from "~/components/LabelTemplate/MeasurementInput.vue";
  import { withAutoLength } from "~/components/LabelTemplate/auto-length";
  import STARTERS from "~/components/LabelTemplate/starters.json";

  const emit = defineEmits<{
    created: [id: string];
  }>();

  const { t } = useI18n();
  const { closeDialog, registerOpenDialogCallback } = useDialog();
  const { create } = useLabelTemplateActions();
  const measurement = useMeasurement();
  const api = useUserApi();

  const form = reactive<LabelTemplateCreate>({
    name: "",
    description: "",
    width: 62,
    height: 29,
    preset: "",
    isShared: false,
    outputFormat: "png",
    dpi: 300,
    canvasData: {},
    offsetX: 0,
    offsetY: 0,
  });

  const isSubmitting = ref(false);
  const labelPresets = ref<LabelmakerLabelPreset[]>([]);

  // Fetch label presets on mount
  onMounted(async () => {
    try {
      const { data, error } = await api.labelTemplates.getPresets();
      if (!error && data) {
        labelPresets.value = data;
        suggestPreset();
      }
    } catch {
      // Silently fail - presets are optional
    }
  });

  // Categorize a preset
  type PresetCategory = "sheet" | "continuous" | "die-cut";
  function getPresetCategory(preset: LabelmakerLabelPreset): PresetCategory {
    if (preset.sheetLayout) return "sheet";
    if (preset.continuous) return "continuous";
    return "die-cut";
  }

  // Group presets by brand and category
  interface PresetGroup {
    brand: string;
    category: PresetCategory;
    label: string;
    presets: LabelmakerLabelPreset[];
  }

  const presetGroups = computed(() => {
    const groups: PresetGroup[] = [];
    const brandMap: Record<string, Record<PresetCategory, LabelmakerLabelPreset[]>> = {};

    for (const preset of labelPresets.value) {
      const brand = preset.brand || t("components.label_template.form.brand_custom");
      const category = getPresetCategory(preset);

      if (!brandMap[brand]) {
        brandMap[brand] = { sheet: [], continuous: [], "die-cut": [] };
      }
      brandMap[brand][category].push(preset);
    }

    // Sort presets within each category
    for (const brand of Object.keys(brandMap)) {
      const brandCategories = brandMap[brand];
      if (!brandCategories) continue;
      for (const category of Object.keys(brandCategories) as PresetCategory[]) {
        const presets = brandCategories[category];
        if (presets) {
          presets.sort((a, b) => a.name.localeCompare(b.name));
        }
      }
    }

    // Define brand order
    const brandOrder = ["Avery", "Brother", "Dymo", "Brady", "Zebra", t("components.label_template.form.brand_custom")];
    const categoryLabels: Record<PresetCategory, string> = {
      sheet: t("components.label_template.form.sheet_labels"),
      continuous: t("components.label_template.form.continuous_labels"),
      "die-cut": t("components.label_template.form.die_cut_labels"),
    };
    const categoryOrder: PresetCategory[] = ["sheet", "die-cut", "continuous"];

    // Build ordered groups
    const orderedBrands = [...brandOrder];
    for (const brand of Object.keys(brandMap)) {
      if (!orderedBrands.includes(brand)) {
        orderedBrands.push(brand);
      }
    }

    for (const brand of orderedBrands) {
      const brandCategories = brandMap[brand];
      if (!brandCategories) continue;

      for (const category of categoryOrder) {
        const presets = brandCategories[category];
        if (presets && presets.length > 0) {
          groups.push({
            brand,
            category,
            label: `${brand} - ${categoryLabels[category]}`,
            presets,
          });
        }
      }
    }

    return groups;
  });

  // Get the currently selected preset
  const selectedPreset = computed(() => {
    if (!form.preset) return null;
    return labelPresets.value.find(p => p.key === form.preset) || null;
  });
  const isTape = computed(() => !!selectedPreset.value?.tapeMm);

  function presetSize(preset: LabelmakerLabelPreset) {
    return preset.continuous
      ? t("components.label_template.form.size_continuous", {
          width: measurement.format(preset.tapeMm || preset.width),
        })
      : t("components.label_template.form.size_die_cut", {
          size: measurement.formatSize(preset.width, preset.height),
        });
  }

  // Determine if width should be locked (preset selected)
  const isWidthLocked = computed(() => {
    return !!selectedPreset.value && !selectedPreset.value.tapeMm;
  });

  // Determine if height should be locked (non-continuous preset selected)
  const isHeightLocked = computed(() => {
    return selectedPreset.value ? !!selectedPreset.value.tapeMm || !selectedPreset.value.continuous : false;
  });

  const starter = ref("blank");
  let starterName = "";
  const defaultSize = { width: 62, height: 29, dpi: 300 };
  let customSize = { ...defaultSize };
  let paperDpi = defaultSize.dpi;

  // A blank design starts as the most common sheet label. Only once for each form, and
  // not over anything chosen or typed while the presets were still loading.
  const SUGGESTED_PRESET = "avery_5160";
  let suggested = false;
  function suggestPreset() {
    const untouched =
      starter.value === "blank" &&
      !form.preset &&
      form.width === defaultSize.width &&
      form.height === defaultSize.height &&
      form.dpi === defaultSize.dpi;
    if (suggested || !untouched || !labelPresets.value.some(p => p.key === SUGGESTED_PRESET)) return;
    suggested = true;
    applyPreset(SUGGESTED_PRESET);
  }

  function handlePresetChange(value: unknown) {
    suggested = true;
    applyPreset(value);
  }

  function applyPreset(value: unknown) {
    const preset = labelPresets.value.find(p => p.key === value && p.key !== "custom");
    if (!form.preset) customSize = { width: form.width, height: form.height, dpi: form.dpi };
    if (!isTape.value) paperDpi = form.dpi;

    form.preset = preset?.key ?? "";
    if (preset) Object.assign(form, { dpi: paperDpi, ...labelPresetDimensions(preset) });
    else Object.assign(form, customSize);
    form.canvasData = withAutoLength(form.canvasData ?? {}, !!preset?.tapeMm);
  }

  function handleStarterChange(value: unknown) {
    const chosen = STARTERS.find(s => s.key === value);
    const nameWasAutomatic = !form.name || form.name === starterName;
    if (!chosen) {
      resetDesign();
      if (nameWasAutomatic) form.name = "";
      starterName = "";
      suggested = false;
      suggestPreset();
      return;
    }
    suggested = true;
    starter.value = chosen.key;
    form.preset = chosen.preset;
    form.width = chosen.width;
    form.height = chosen.height;
    form.dpi = chosen.dpi;
    // The editor changes canvas data in place, so hand it a copy.
    form.canvasData = structuredClone(chosen.canvasData);
    starterName = t(`components.label_template.create_modal.starter_${chosen.key}`);
    if (nameWasAutomatic) form.name = starterName;
  }

  function resetDesign() {
    starter.value = "blank";
    customSize = { ...defaultSize };
    paperDpi = defaultSize.dpi;
    Object.assign(form, defaultSize, { preset: "", canvasData: {} });
  }

  async function handleSubmit() {
    if (isSubmitting.value) return;
    if (!form.name.trim()) {
      toast.error(t("components.label_template.validation.name_required"));
      return;
    }

    if (!validLabelTemplate(form)) {
      toast.error(t("components.label_template.validation.invalid_settings"));
      return;
    }
    isSubmitting.value = true;

    try {
      const template = await create({ ...form, name: form.name.trim() });
      if (template) {
        toast.success(t("components.label_template.toast.created"));
        emit("created", template.id);
        closeDialog(DialogID.CreateLabelTemplate);
        resetForm();

        // Navigate to editor
        navigateTo(`/label-templates/${template.id}/edit`);
      }
    } catch {
      toast.error(t("components.label_template.toast.create_failed"));
    } finally {
      isSubmitting.value = false;
    }
  }

  function resetForm() {
    form.name = "";
    starterName = "";
    form.description = "";
    resetDesign();
    form.isShared = false;
    form.outputFormat = "png";
    suggested = false;
    suggestPreset();
  }

  const unregister = registerOpenDialogCallback(DialogID.CreateLabelTemplate, resetForm);
  onBeforeUnmount(unregister);
</script>
