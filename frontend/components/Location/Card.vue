<template>
  <Card>
    <NuxtLink :to="`/location/${location.id}`" class="group/location-card transition duration-300">
      <div
        :class="{
          'p-4': !dense,
          'px-3 py-2': dense,
        }"
      >
        <h2 class="flex items-center gap-2">
          <div class="relative size-6 shrink-0">
            <div
              class="absolute inset-0 flex items-center justify-center transition-transform duration-300 group-hover/location-card:-rotate-90"
            >
              <component
                :is="getIconComponent(location.entityType?.icon, MdiMapMarkerOutline)"
                class="size-6 group-hover/location-card:hidden"
                :style="location.entityType?.color ? { color: location.entityType.color } : undefined"
              />
              <MdiArrowUp class="hidden size-6 group-hover/location-card:block" />
            </div>
          </div>
          <span class="min-w-0 grow truncate text-left" :title="location.name">
            {{ location.name }}
          </span>
          <Badge v-if="count != null" class="shrink-0" :title="$t('locations.contained_items', { count })">
            <span aria-hidden="true">{{ count }}</span>
            <span class="sr-only">{{ $t("locations.contained_items", { count }) }}</span>
          </Badge>
        </h2>
      </div>
    </NuxtLink>
  </Card>
</template>

<script lang="ts" setup>
  import type { EntityOut, EntitySummary } from "~~/lib/api/types/data-contracts";
  import MdiArrowUp from "~icons/mdi/arrow-down";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import { Card } from "@/components/ui/card";
  import { Badge } from "@/components/ui/badge";
  import { getIconComponent } from "~/lib/icons";

  const props = defineProps({
    location: {
      type: Object as () => EntitySummary | EntityOut,
      required: true,
    },
    dense: {
      type: Boolean,
      default: false,
    },
  });

  // Everything owned in the location and the ones under it. An answer cached by
  // an older version has no such count, and then there is no badge.
  const count = computed(() => (props.location as EntitySummary).containedItemCount);
</script>
