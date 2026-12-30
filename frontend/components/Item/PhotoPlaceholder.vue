<script setup lang="ts">
  import { getIconComponent } from "~/lib/icons";
  import MdiPackageVariantClosed from "~icons/mdi/package-variant-closed";

  /** Stands where a photo would be: a quiet tile with the icon of the entity type. */
  defineProps<{ icon?: string | null }>();
</script>

<template>
  <div
    class="flex items-center justify-center bg-muted text-muted-foreground"
    aria-hidden="true"
    data-photo-placeholder
  >
    <component :is="getIconComponent(icon, MdiPackageVariantClosed)" class="size-10 opacity-60" />
  </div>
</template>
