<script setup lang="ts">
  import { Input } from "@/components/ui/input";
  import { Switch } from "@/components/ui/switch";
  import { Label } from "@/components/ui/label";
  import type { DuplicateSettings } from "~/composables/use-preferences";

  type Props = {
    modelValue: DuplicateSettings;
  };

  type Emits = {
    (e: "update:modelValue", value: DuplicateSettings): void;
  };

  const props = defineProps<Props>();

  const emit = defineEmits<Emits>();
  const id = useId();
  const enabled = computed(() => props.modelValue.copyPrefixOverride !== null);
  const lastPrefix = ref(props.modelValue.copyPrefixOverride ?? "");

  watch(
    () => props.modelValue.copyPrefixOverride,
    value => {
      // A disabled override keeps its last draft until a new prefix is supplied.
      if (value !== null) lastPrefix.value = value;
    },
    { flush: "sync" }
  );

  function update<K extends keyof DuplicateSettings>(key: K, value: DuplicateSettings[K]) {
    emit("update:modelValue", { ...props.modelValue, [key]: value });
  }

  function setPrefix(value: string | number) {
    if (!enabled.value) return;
    const text = String(value);
    lastPrefix.value = text;
    update("copyPrefixOverride", text);
  }
</script>

<template>
  <div class="flex flex-col gap-4">
    <div class="flex flex-col gap-3">
      <div class="flex items-center gap-2">
        <Switch
          :id="`${id}-maintenance`"
          :model-value="modelValue.copyMaintenance"
          @update:model-value="update('copyMaintenance', $event)"
        />
        <Label :for="`${id}-maintenance`">
          {{ $t("items.duplicate.copy_maintenance") }}
        </Label>
      </div>

      <div class="flex items-center gap-2">
        <Switch
          :id="`${id}-attachments`"
          :model-value="modelValue.copyAttachments"
          @update:model-value="update('copyAttachments', $event)"
        />
        <Label :for="`${id}-attachments`">
          {{ $t("items.duplicate.copy_attachments") }}
        </Label>
      </div>

      <div class="flex items-center gap-2">
        <Switch
          :id="`${id}-custom-fields`"
          :model-value="modelValue.copyCustomFields"
          @update:model-value="update('copyCustomFields', $event)"
        />
        <Label :for="`${id}-custom-fields`">
          {{ $t("items.duplicate.copy_custom_fields") }}
        </Label>
      </div>

      <div class="flex items-center gap-2">
        <Switch
          :id="`${id}-enable-prefix`"
          :model-value="enabled"
          @update:model-value="update('copyPrefixOverride', $event ? lastPrefix : null)"
        />
        <Label :for="`${id}-enable-prefix`">{{ $t("items.duplicate.enable_custom_prefix") }}</Label>
      </div>

      <div class="flex flex-col gap-2">
        <Label :for="`${id}-prefix`" :class="{ 'opacity-50': !enabled }">
          {{ $t("items.duplicate.custom_prefix") }}
        </Label>
        <Input
          :id="`${id}-prefix`"
          :model-value="modelValue.copyPrefixOverride ?? lastPrefix"
          :disabled="!enabled"
          :placeholder="$t('items.duplicate.prefix')"
          class="w-full"
          @update:model-value="setPrefix"
        />
        <p class="text-sm text-muted-foreground">
          {{ $t("items.duplicate.prefix_instructions") }}
        </p>
      </div>
    </div>
  </div>
</template>
