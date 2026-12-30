<script setup lang="ts">
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import MdiFormatBold from "~icons/mdi/format-bold";
  import MdiWrap from "~icons/mdi/wrap";
  import MdiFormatAlignLeft from "~icons/mdi/format-align-left";
  import MdiFormatAlignCenter from "~icons/mdi/format-align-center";
  import MdiFormatAlignRight from "~icons/mdi/format-align-right";
  import MdiFormatSize from "~icons/mdi/format-size";
  import { Input } from "@/components/ui/input";
  import { Button } from "@/components/ui/button";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";

  const { t } = useI18n();

  const props = withDefaults(
    defineProps<{
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      selectedObject: any;
      /** Bumped by the parent after in-place changes to the selected Fabric object */
      revision?: number;
      /** Unit the width field is shown in; the canvas itself works in CSS pixels at 96 dpi */
      unit?: "mm" | "in";
    }>(),
    { unit: "mm", revision: 0 }
  );

  // Fabric changes objects in place, so re-read the selection whenever the parent says so.
  const object = shallowRef(props.selectedObject);
  watch(
    () => [props.selectedObject, props.revision],
    () => {
      object.value = props.selectedObject;
      triggerRef(object);
    },
    { flush: "sync" }
  );

  const PX_PER_MM = 96 / 25.4;
  const PX_PER_IN = 96;
  const widthPxPerUnit = computed(() => (props.unit === "in" ? PX_PER_IN : PX_PER_MM));
  const widthStep = computed(() => (props.unit === "in" ? 0.05 : 0.5));

  const emit = defineEmits<{
    updateObject: [updates: Record<string, unknown>];
    insertField: [fieldName: string];
  }>();

  // Items and locations are both entities, so every field works on either.
  // For a location, Location is the location itself.
  const cableFields = [
    "cable_connector_a",
    "cable_connector_b",
    "cable_connector_pair",
    "cable_direction",
    "cable_length",
    "cable_family",
    "cable_data_rate",
    "cable_power",
    "cable_claimed_data_rate",
    "cable_verified_data_rate",
    "cable_claimed_power",
    "cable_verified_power",
    "cable_test_status",
    "cable_last_tested",
    "cable_capability_summary",
    "cable_configuration",
    "cable_target_device",
    "cable_channels",
    "wire_gauge",
    "wire_remaining_length",
  ];
  const entityDataFields = [
    { field: "name", key: "name" },
    { field: "description", key: "description" },
    { field: "asset_id", key: "asset_id" },
    { field: "serial_number", key: "serial_number" },
    { field: "model_number", key: "model_number" },
    { field: "manufacturer", key: "manufacturer" },
    { field: "location", key: "location" },
    { field: "location_path", key: "location_path" },
    { field: "tags", key: "tags" },
    { field: "quantity", key: "quantity" },
    { field: "item_count", key: "item_count" },
    { field: "notes", key: "notes" },
  ];

  // Links to the entity's page; items and locations open different pages
  const linkDataFields = [
    { field: "item_url", key: "item_url" },
    { field: "location_url", key: "location_url" },
    { field: "asset_url", key: "asset_url" },
  ];

  // Fields that don't depend on the entity
  const commonDataFields = [
    { field: "current_date", key: "current_date" },
    { field: "current_time", key: "current_time" },
  ];

  // Reactive properties
  const objectProps = computed(() => {
    if (!object.value) return null;

    const obj = object.value;
    const data = obj.data || {};

    return {
      fontSize: obj.fontSize || 16,
      fontWeight: obj.fontWeight === "bold" || Number(obj.fontWeight) >= 700 ? "bold" : "normal",
      fill: obj.fill?.toString() || "#000000",
      textAlign: obj.textAlign || "left",
      // Textbox-specific
      textboxWidth: Math.round(obj.width || 150),
      autofit: data.autofit || false,
      wrap: data.wrap === true,
      fixedWidth: data.fixedWidth ?? null,
      fixedHeight: data.fixedHeight || null,
      maxFontSize: data.maxFontSize || obj.fontSize || 16,
    };
  });

  function handleFontSizeChange(value: string) {
    const numValue = parseInt(value, 10);
    if (!isNaN(numValue) && numValue > 0) {
      emit("updateObject", {
        fontSize: numValue,
        data: { ...(props.selectedObject?.data || {}), maxFontSize: numValue },
      });
    }
  }

  function handleFontWeightChange(pressed: boolean) {
    emit("updateObject", { fontWeight: pressed ? "bold" : "normal" });
  }

  function handleColorChange(event: Event) {
    const target = event.target as HTMLInputElement;
    emit("updateObject", { fill: target.value });
  }

  function handleTextAlignChange(align: string) {
    emit("updateObject", { textAlign: align });
  }

  const textboxWidthInUnit = computed(() =>
    objectProps.value
      ? (objectProps.value.textboxWidth / widthPxPerUnit.value).toFixed(props.unit === "in" ? 2 : 1)
      : ""
  );

  function handleTextboxWidthChange(value: string) {
    const numValue = parseFloat(value);
    if (!isNaN(numValue) && numValue > 0) {
      const width = Math.max(1, Math.round(numValue * widthPxPerUnit.value));
      // Autofit sizes the box back to data.fixedWidth, so keep both in step.
      emit("updateObject", { width, data: { ...(props.selectedObject?.data || {}), fixedWidth: width } });
    }
  }

  function handleAutofitChange(autofit: boolean) {
    const currentData = props.selectedObject?.data || {};
    emit("updateObject", {
      data: {
        ...currentData,
        autofit,
        maxFontSize: currentData.maxFontSize ?? props.selectedObject?.fontSize ?? 16,
        // Autofit needs a bound to fit into; start from the box as it is.
        fixedHeight:
          currentData.fixedHeight === undefined
            ? Math.round(props.selectedObject?.height || 30)
            : currentData.fixedHeight,
      },
    });
  }

  // Wrapping turns the box into a frame: text stays inside it and the frame
  // keeps its size. Off means one line, cut at the frame's right edge.
  function handleWrapChange(wrap: boolean) {
    const currentData = props.selectedObject?.data || {};
    emit("updateObject", {
      data: {
        ...currentData,
        wrap,
        fixedWidth: currentData.fixedWidth || Math.round(props.selectedObject?.width || 150),
      },
    });
  }

  function handleFixedHeightChange(value: string) {
    const numValue = parseInt(value, 10);
    const currentData = props.selectedObject?.data || {};
    emit("updateObject", {
      data: {
        ...currentData,
        fixedHeight: isNaN(numValue) || numValue <= 0 ? null : numValue,
      },
    });
  }

  function handleFixedWidthChange(value: string) {
    const numValue = parseInt(value, 10);
    const currentData = props.selectedObject?.data || {};
    const width = Number.isFinite(numValue) && numValue > 0 ? numValue : null;
    emit("updateObject", {
      ...(width === null ? {} : { width }),
      data: { ...currentData, fixedWidth: width },
    });
  }

  function handleInsertField(value: unknown) {
    if (value && typeof value === "string") {
      emit("insertField", value);
    }
  }
</script>

<template>
  <!-- One row at any width, that scrolls sideways: another row would push the design down. -->
  <div
    v-if="objectProps"
    class="flex h-[50px] items-center gap-2 overflow-x-auto overflow-y-hidden rounded-lg border bg-card p-2 [scrollbar-width:none] *:shrink-0"
  >
    <!-- Insert Data Field - Prominently first -->
    <div class="flex items-center">
      <Select model-value="" @update:model-value="handleInsertField">
        <SelectTrigger :aria-label="$t('components.label_template.editor.properties.insert_field')" class="h-8 w-40">
          <SelectValue :placeholder="$t('components.label_template.editor.properties.insert_field')" />
        </SelectTrigger>
        <SelectContent>
          <div class="px-2 py-1.5 text-xs font-semibold text-muted-foreground">
            {{ $t("components.label_template.editor.properties.entity_fields") }}
          </div>
          <SelectItem v-for="field in entityDataFields" :key="field.field" :value="field.field">
            {{ t(`components.label_template.editor.data_fields.${field.key}`) }}
          </SelectItem>
          <div class="px-2 py-1.5 text-xs font-semibold text-muted-foreground">{{ t("cables.settings.title") }}</div>
          <SelectItem v-for="field in cableFields" :key="field" :value="field">
            {{ field.replaceAll("_", " ") }}
          </SelectItem>
          <div class="px-2 py-1.5 text-xs font-semibold text-muted-foreground">
            {{ $t("components.label_template.editor.properties.link_fields") }}
          </div>
          <SelectItem v-for="field in linkDataFields" :key="field.field" :value="field.field">
            {{ t(`components.label_template.editor.data_fields.${field.key}`) }}
          </SelectItem>
          <!-- Common Fields -->
          <div class="px-2 py-1.5 text-xs font-semibold text-muted-foreground">
            {{ $t("components.label_template.editor.properties.common_fields") }}
          </div>
          <SelectItem v-for="field in commonDataFields" :key="field.field" :value="field.field">
            {{ t(`components.label_template.editor.data_fields.${field.key}`) }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <!-- Font Size -->
    <div class="flex items-center gap-1">
      <MdiFormatSize class="size-4 text-muted-foreground" />
      <Input
        type="number"
        :model-value="objectProps.fontSize"
        :aria-label="$t('components.label_template.editor.properties.font_size')"
        class="h-8 w-16"
        min="6"
        max="72"
        @update:model-value="handleFontSizeChange(String($event))"
      />
    </div>

    <!-- Bold Toggle -->
    <Button
      :variant="objectProps.fontWeight === 'bold' ? 'default' : 'outline'"
      :aria-pressed="objectProps.fontWeight === 'bold'"
      size="icon"
      class="size-8"
      :aria-label="$t('components.label_template.editor.toolbar.bold')"
      @click="handleFontWeightChange(objectProps.fontWeight !== 'bold')"
    >
      <MdiFormatBold class="size-4" />
    </Button>
    <Button
      :variant="objectProps.wrap ? 'default' : 'outline'"
      size="icon"
      class="size-8"
      :aria-pressed="objectProps.wrap"
      :aria-label="$t('components.label_template.editor.toolbar.wrap')"
      :title="$t('components.label_template.editor.toolbar.wrap')"
      @click="handleWrapChange(!objectProps.wrap)"
    >
      <MdiWrap class="size-4" />
    </Button>

    <!-- Text Alignment -->
    <div class="flex items-center">
      <Button
        :variant="objectProps.textAlign === 'left' ? 'default' : 'outline'"
        :aria-pressed="objectProps.textAlign === 'left'"
        size="icon"
        class="size-8 rounded-r-none"
        :aria-label="$t('components.label_template.editor.toolbar.align_left')"
        @click="handleTextAlignChange('left')"
      >
        <MdiFormatAlignLeft class="size-4" />
      </Button>
      <Button
        :variant="objectProps.textAlign === 'center' ? 'default' : 'outline'"
        :aria-pressed="objectProps.textAlign === 'center'"
        size="icon"
        class="size-8 rounded-none border-x-0"
        :aria-label="$t('components.label_template.editor.toolbar.align_center')"
        @click="handleTextAlignChange('center')"
      >
        <MdiFormatAlignCenter class="size-4" />
      </Button>
      <Button
        :variant="objectProps.textAlign === 'right' ? 'default' : 'outline'"
        :aria-pressed="objectProps.textAlign === 'right'"
        size="icon"
        class="size-8 rounded-l-none"
        :aria-label="$t('components.label_template.editor.toolbar.align_right')"
        @click="handleTextAlignChange('right')"
      >
        <MdiFormatAlignRight class="size-4" />
      </Button>
    </div>

    <!-- Text Color -->
    <div class="flex items-center gap-1">
      <input
        type="color"
        :value="objectProps.fill"
        :aria-label="$t('components.label_template.editor.properties.text_color')"
        class="size-8 cursor-pointer rounded border"
        @input="handleColorChange"
      />
    </div>

    <!-- Text Width -->
    <div class="flex items-center gap-1">
      <span class="text-xs text-muted-foreground" aria-hidden="true">W</span>
      <Input
        type="number"
        :model-value="textboxWidthInUnit"
        :aria-label="$t('components.label_template.editor.properties.text_width')"
        :step="widthStep"
        class="h-8 w-[4.5rem]"
        min="0"
        @change="handleTextboxWidthChange(($event.target as HTMLInputElement).value)"
      />
      <span class="shrink-0 text-xs text-muted-foreground">{{ unit }}</span>
    </div>

    <!-- Autofit Popover -->
    <Popover>
      <PopoverTrigger as-child>
        <Button variant="outline" size="sm" :class="{ 'border-primary': objectProps.autofit }">
          {{ $t("components.label_template.editor.properties.autofit") }}
          <span v-if="objectProps.autofit" class="ml-1 size-2 rounded-full bg-primary" />
        </Button>
      </PopoverTrigger>
      <PopoverContent class="w-64" align="start">
        <div class="space-y-3">
          <div class="flex items-center justify-between">
            <Label for="autofit" class="text-sm">
              {{ $t("components.label_template.editor.properties.autofit") }}
            </Label>
            <Checkbox
              id="autofit"
              :model-value="objectProps.autofit"
              @update:model-value="handleAutofitChange($event === true)"
            />
          </div>

          <template v-if="objectProps.autofit">
            <div class="grid grid-cols-2 gap-2">
              <div class="space-y-1">
                <Label for="fixedWidth" class="text-xs text-muted-foreground">
                  {{ $t("components.label_template.editor.properties.max_width") }}
                </Label>
                <div class="flex items-center gap-1">
                  <Input
                    id="fixedWidth"
                    type="number"
                    :model-value="objectProps.fixedWidth || ''"
                    :placeholder="$t('components.label_template.editor.properties.auto')"
                    class="h-7 text-xs"
                    min="20"
                    @update:model-value="handleFixedWidthChange(String($event))"
                  />
                  <span class="text-xs text-muted-foreground">px</span>
                </div>
              </div>
              <div class="space-y-1">
                <Label for="fixedHeight" class="text-xs text-muted-foreground">
                  {{ $t("components.label_template.editor.properties.max_height") }}
                </Label>
                <div class="flex items-center gap-1">
                  <Input
                    id="fixedHeight"
                    type="number"
                    :model-value="objectProps.fixedHeight || ''"
                    :placeholder="$t('components.label_template.editor.properties.auto')"
                    class="h-7 text-xs"
                    min="10"
                    @update:model-value="handleFixedHeightChange(String($event))"
                  />
                  <span class="text-xs text-muted-foreground">px</span>
                </div>
              </div>
            </div>
            <p class="text-xs text-muted-foreground">
              {{ $t("components.label_template.editor.properties.autofit_hint") }}
            </p>
          </template>
        </div>
      </PopoverContent>
    </Popover>
  </div>
</template>
