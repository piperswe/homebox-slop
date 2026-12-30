<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { statCardData } from "./statistics";
  import { itemsTable } from "./table";
  import { useTagStore } from "~/stores/tags";
  import { useLocationStore } from "~~/stores/locations";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import Subtitle from "~/components/global/Subtitle.vue";
  import StatCard from "~/components/global/StatCard/StatCard.vue";
  import LocationCard from "~/components/Location/Card.vue";
  import TagChip from "~/components/Tag/Chip.vue";
  import Table from "~/components/Item/View/Table.vue";
  import RecentItems from "~/components/Home/RecentItems.vue";
  import { Button } from "@/components/ui/button";
  import { RECENT_MODES, type RecentMode } from "~~/lib/overview/recent";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth", "oidc-return"],
  });
  usePageTitle(() => t("menu.home"));

  const api = useUserApi();
  const breakpoints = useBreakpoints();

  const locationStore = useLocationStore();
  watch(
    () => locationStore.generation,
    () => void locationStore.loadParents(),
    { immediate: true }
  );
  const locations = computed(() => locationStore.parentLocations);

  const tagsStore = useTagStore();
  const tags = computed(() => tagsStore.tags);

  // With hundreds of them, Home would be a very long page. Both have pages of their own.
  const LOCATIONS_SHOWN = 12;
  const TAGS_SHOWN = 24;
  const allLocations = ref(false);
  const allTags = ref(false);
  const locationList = useId();
  const tagList = useId();
  const shownLocations = computed(() =>
    allLocations.value ? locations.value : locations.value.slice(0, LOCATIONS_SHOWN)
  );
  const shownTags = computed(() => (allTags.value ? tags.value : tags.value.slice(0, TAGS_SHOWN)));

  const recentMode = ref<RecentMode>("added");
  const itemTable = itemsTable(api, recentMode);
  const stats = statCardData(api);
</script>

<template>
  <div>
    <BaseContainer class="flex flex-col gap-4">
      <AppPageHeader :title="$t('menu.home')" class="mb-0" />

      <section>
        <Subtitle> {{ $t("home.quick_statistics") }} </Subtitle>
        <div class="grid grid-cols-2 gap-2 md:gap-6 lg:grid-cols-4">
          <StatCard
            v-for="(stat, i) in stats"
            :key="i"
            :title="stat.label"
            :value="stat.value"
            :type="stat.type"
            :subtitle="stat.hint"
          />
        </div>
      </section>

      <section>
        <Subtitle> {{ $t(`home.recently_${recentMode}`) }} </Subtitle>
        <div class="mb-3 flex flex-wrap gap-2" role="group" :aria-label="$t('home.recent_switcher')">
          <Button
            v-for="mode in RECENT_MODES"
            :key="mode"
            size="sm"
            :variant="recentMode === mode ? 'default' : 'outline'"
            :aria-pressed="recentMode === mode"
            @click="recentMode = mode"
          >
            {{ $t(`home.recent_mode.${mode}`) }}
          </Button>
        </div>

        <p v-if="itemTable.loading" class="ml-2 text-sm">{{ $t("global.loading") }}</p>
        <p v-else-if="itemTable.unavailable" class="ml-2 text-sm">{{ $t("offline.not_cached") }}</p>
        <p v-else-if="itemTable.items.length === 0" class="ml-2 text-sm">{{ $t("items.no_results") }}</p>
        <!-- Beside the sidebar, the table has room for its columns only from here on. -->
        <BaseCard v-else-if="breakpoints.xl">
          <Table :items="itemTable.items" />
        </BaseCard>
        <RecentItems v-else :items="itemTable.items" />
      </section>

      <section>
        <Subtitle> {{ $t("home.storage_locations") }} </Subtitle>
        <p v-if="locationStore.parents !== null && locations.length === 0" class="ml-2 text-sm">
          {{ $t("locations.no_results") }}
        </p>
        <div v-else :id="locationList" class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <LocationCard v-for="location in shownLocations" :key="location.id" :location="location" />
        </div>
        <Button
          v-if="locations.length > LOCATIONS_SHOWN"
          variant="outline"
          size="sm"
          class="mt-4"
          :aria-expanded="allLocations"
          :aria-controls="locationList"
          @click="allLocations = !allLocations"
        >
          {{ allLocations ? $t("global.show_less") : $t("locations.show_all_children", { count: locations.length }) }}
        </Button>
      </section>

      <section>
        <Subtitle> {{ $t("home.tags") }} </Subtitle>
        <p v-if="tagsStore.allTags !== null && tags.length === 0" class="ml-2 text-sm">{{ $t("tags.no_results") }}</p>
        <div v-else :id="tagList" class="flex flex-wrap gap-4">
          <TagChip v-for="tag in shownTags" :key="tag.id" size="lg" :tag="tag" class="shadow-md" />
        </div>
        <Button
          v-if="tags.length > TAGS_SHOWN"
          variant="outline"
          size="sm"
          class="mt-4"
          :aria-expanded="allTags"
          :aria-controls="tagList"
          @click="allTags = !allTags"
        >
          {{ allTags ? $t("tags.show_fewer") : $t("tags.show_all", { count: tags.length }) }}
        </Button>
      </section>
    </BaseContainer>
  </div>
</template>
