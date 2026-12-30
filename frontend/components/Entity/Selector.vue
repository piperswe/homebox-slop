<template>
  <Select :model-value="selectedEntityType" @update:model-value="id => onEntityTypeChanged(id as string)">
    <SelectTrigger :id="id" :aria-label="label ?? $t('global.entity_type')">
      <SelectValue :placeholder="$t('components.entity.selector.placeholder')" />
    </SelectTrigger>
    <SelectContent>
      <SelectItem v-for="type in entityTypes" :key="type.id" :value="type.id">
        <div class="flex items-center gap-2">
          <MdiMapMarkerOutline v-if="type.isLocation" class="size-4" />
          <MdiPackageVariantClosed v-else class="size-4" />
          <span>{{ type.name }}</span>
        </div>
      </SelectItem>
    </SelectContent>
  </Select>
</template>

<script setup lang="ts">
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import MdiPackageVariantClosed from "~icons/mdi/package-variant-closed";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "~/components/ui/select";
  import type { EntityTypeSummary } from "~/lib/api/types/data-contracts";

  defineProps<{
    entityTypes: EntityTypeSummary[];
    selectedEntityType?: string;
    onEntityTypeChanged: (id: string) => void;
    /** For a label beside it. */
    id?: string;
    /** What it is called when it is not for an item. */
    label?: string;
  }>();
</script>
