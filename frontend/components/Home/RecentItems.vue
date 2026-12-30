<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import DotList from "~/components/App/DotList.vue";
  import ItemPhotoPlaceholder from "~/components/Item/PhotoPlaceholder.vue";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";
  import { cardSubtitle } from "~~/lib/card-subtitle";

  /** The newest items as short rows, for screens where a table has no room. */
  defineProps<{ items: EntitySummary[] }>();

  const api = useUserApi();
  const { t } = useI18n();
  const preferences = useViewPreferences();

  const photo = (item: EntitySummary) =>
    item.imageId ? api.authURL(`/entities/${item.id}/attachments/${item.thumbnailId || item.imageId}`) : undefined;

  const facts = (item: EntitySummary) => [
    cardSubtitle(item, preferences.value.itemCardSubtitle, true),
    item.parent?.name,
    // A place of its own, away from the item it belongs to.
    item.location && item.location.id !== item.parent?.id && item.location.name,
    !item.entityType?.isLocation && item.quantity !== 1 && `×${item.quantity}`,
    item.insured && t("global.insured"),
  ];
</script>

<template>
  <ul class="divide-y overflow-hidden rounded-lg border bg-card text-card-foreground shadow" data-testid="recent-items">
    <li v-for="item in items" :key="item.id" data-list-row>
      <NuxtLink
        :to="`/${item.entityType?.isLocation ? 'location' : 'item'}/${item.id}`"
        class="flex items-center gap-3 p-2 hover:bg-accent hover:text-accent-foreground"
      >
        <img
          v-if="photo(item)"
          class="size-12 shrink-0 rounded-md object-cover"
          loading="lazy"
          :src="photo(item)"
          alt=""
        />
        <ItemPhotoPlaceholder v-else class="size-12 shrink-0 rounded-md [&_svg]:size-6" :icon="item.entityType?.icon" />
        <span class="min-w-0 grow">
          <span class="line-clamp-2 font-medium [overflow-wrap:anywhere]">{{ item.name }}</span>
          <DotList class="text-sm text-muted-foreground" :parts="facts(item)" />
        </span>
      </NuxtLink>
    </li>
  </ul>
</template>
