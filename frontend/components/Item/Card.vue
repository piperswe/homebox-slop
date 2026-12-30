<template>
  <Card class="relative grid grid-rows-[auto_1fr] overflow-hidden" data-list-row>
    <div v-if="tableRow" class="absolute left-0 top-0 z-20 p-1 coarse:p-0">
      <Checkbox
        class="size-6 bg-background coarse:m-2.5"
        :model-value="tableRow.getIsSelected()"
        :disabled="selectionDisabled"
        :aria-label="$t('components.item.view.selectable.select_card')"
        @update:model-value="tableRow.toggleSelected()"
      />
    </div>
    <div v-if="imageUrl" class="relative col-start-1 row-start-1 min-h-[200px]">
      <img
        v-if="!preferences.legacyImageFit"
        class="absolute size-full object-cover blur-md"
        loading="lazy"
        :src="imageUrl"
        alt=""
      />
      <img
        class="absolute size-full shadow-md"
        :class="preferences.legacyImageFit ? 'object-cover' : 'object-contain'"
        loading="lazy"
        :src="imageUrl"
        :alt="item.name"
      />
    </div>
    <ItemPhotoPlaceholder
      v-else
      class="col-start-1 row-start-1 min-h-24 sm:min-h-[200px]"
      :icon="item.entityType?.icon"
    />
    <div class="col-start-1 row-start-2 flex min-w-0 flex-col gap-y-1 p-4 pt-2">
      <h2 class="line-clamp-2 text-ellipsis text-wrap text-lg font-bold">
        <NuxtLink
          :to="href ?? '/' + (item.entityType?.isLocation ? 'location' : 'item') + '/' + item.id"
          class="after:absolute after:inset-0"
        >
          {{ item.name }}
        </NuxtLink>
      </h2>
      <p v-if="details?.length" class="text-sm text-muted-foreground"><DotList :parts="details" /></p>
      <p v-if="subtitle !== null" class="truncate text-sm text-muted-foreground" data-testid="card-subtitle">
        <span class="sr-only">{{ subtitleLabel }}: </span>{{ subtitle }}
      </p>
      <Separator v-if="hasFacts || item.description" class="mb-1" />
      <div v-if="hasFacts" class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
        <span v-if="item.insured" class="inline-flex items-center gap-1">
          <MdiShieldCheck class="size-4 text-primary" aria-hidden="true" />
          {{ $t("global.insured") }}
        </span>
        <span v-if="item.archived" class="inline-flex items-center gap-1">
          <MdiArchive class="size-4 text-muted-foreground" aria-hidden="true" />
          {{ $t("global.archived") }}
        </span>
        <!-- Tells a location apart in a list that mixes them; its quantity means nothing. -->
        <Badge v-if="item.entityType?.isLocation" variant="outline" class="ml-auto" data-testid="card-type">
          {{ item.entityType.name }}
        </Badge>
        <!-- One is what a card stands for anyway. -->
        <Badge v-else-if="item.quantity !== 1" variant="outline" class="ml-auto" data-testid="card-quantity">
          <span class="sr-only">{{ $t("global.quantity") }}:</span>×{{ item.quantity }}
        </Badge>
      </div>
      <Markdown class="mb-2 line-clamp-3 text-ellipsis [&_a]:relative [&_a]:z-10" :source="item.description" />
      <div class="-mr-1 mt-auto flex flex-wrap justify-end gap-2 [&_a]:relative [&_a]:z-10">
        <TagChip v-for="tag in itemTags" :key="tag.id" :tag="tag" size="sm" :ancestors="tag.ancestors" />
      </div>
    </div>
    <!-- Overlaid on the image rather than nested in the card link, since links can't contain links.
         In the same grid cell as the image, so that a long path makes both taller. -->
    <div
      v-if="item.parent || ownLocation"
      class="pointer-events-none relative col-start-1 row-start-1 flex min-w-0 flex-wrap content-end items-end gap-1 p-1"
      :class="{ 'pt-9 coarse:pt-11': tableRow }"
    >
      <Badge
        v-if="item.parent"
        class="pointer-events-auto text-wrap rounded-lg bg-secondary text-secondary-foreground hover:bg-secondary/70 hover:underline"
      >
        <NuxtLink class="inline-flex min-h-6 items-center" :to="parentLink">
          {{ locationString }}
        </NuxtLink>
      </Badge>
      <Badge
        v-if="ownLocation"
        class="pointer-events-auto gap-1 text-wrap rounded-lg bg-secondary text-secondary-foreground hover:bg-secondary/70 hover:underline"
        :title="$t('items.own_location')"
      >
        <MdiMapMarkerOutline class="size-3 shrink-0" aria-hidden="true" />
        <NuxtLink class="inline-flex min-h-6 items-center" :to="`/location/${ownLocation.id}`">
          {{ ownLocationString }}
        </NuxtLink>
      </Badge>
    </div>
  </Card>
</template>

<script setup lang="ts">
  import type { EntityOut, EntitySummary } from "~~/lib/api/types/data-contracts";
  import MdiShieldCheck from "~icons/mdi/shield-check";
  import MdiArchive from "~icons/mdi/archive";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import { Badge } from "@/components/ui/badge";
  import { Card } from "@/components/ui/card";
  import { Separator } from "@/components/ui/separator";
  import Markdown from "@/components/global/Markdown.vue";
  import TagChip from "@/components/Tag/Chip.vue";
  import DotList from "~/components/App/DotList.vue";
  import ItemPhotoPlaceholder from "~/components/Item/PhotoPlaceholder.vue";
  import type { PropType } from "vue";
  import type { Row } from "@tanstack/vue-table";
  import { Checkbox } from "@/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { cardSubtitle } from "~/lib/card-subtitle";

  const api = useUserApi();
  const preferences = useViewPreferences();
  const { t } = useI18n();

  const imageUrl = computed(() => {
    if (!props.item.imageId) {
      return undefined;
    }
    const attachmentId = props.item.thumbnailId || props.item.imageId;
    const url = api.authURL(`/entities/${props.item.id}/attachments/${attachmentId}`);
    return props.photoUrl?.(url) ?? url;
  });

  const itemTags = computed(() => {
    return useTagStore().withAncestors(props.item.tags);
  });

  const props = defineProps({
    href: { type: String, default: undefined },
    details: { type: Array as PropType<string[]>, default: undefined },
    photoUrl: {
      type: Function as PropType<(attachmentURL: string) => string>,
      default: undefined,
    },
    item: {
      type: Object as () => EntityOut | EntitySummary,
      required: true,
    },
    locationFlatTree: {
      type: Array as () => FlatTreeItem[],
      required: false,
      default: () => [],
    },
    selectionDisabled: { type: Boolean, default: false },
    tableRow: {
      type: Object as () => Row<EntitySummary>,
      required: false,
      default: () => null,
    },
  });

  const subtitle = computed(() =>
    cardSubtitle(props.item, preferences.value.itemCardSubtitle, preferences.value.hideBlankCardSubtitle)
  );
  const hasFacts = computed(
    () => props.item.insured || props.item.archived || props.item.entityType?.isLocation || props.item.quantity !== 1
  );
  const subtitleLabel = computed(() => t("items.asset_id"));

  const locationString = computed(
    () => props.locationFlatTree.find(l => l.id === props.item.parent?.id)?.treeString || props.item.parent?.name
  );

  // The parent can be an item, which lives under /item, not /location.
  const parentLink = computed(
    () => `/${props.item.parent?.entityType?.isLocation === false ? "item" : "location"}/${props.item.parent?.id}`
  );

  const ownLocation = computed(() =>
    "locationId" in props.item && !props.item.locationId ? null : props.item.location
  );
  const ownLocationString = computed(
    () => props.locationFlatTree.find(l => l.id === ownLocation.value?.id)?.treeString || ownLocation.value?.name
  );
</script>

<style lang="css"></style>
