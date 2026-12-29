<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import ItemViewSelectable from "~/components/Item/View/Selectable.vue";
  import type { ItemBrowseView } from "~/components/Item/View/browse";
  import { Button } from "~/components/ui/button";
  import OwnershipCostPanel from "~/components/Garage/OwnershipCostPanel.vue";
  import LocationSelector from "~/components/Location/Selector.vue";
  import { Input } from "~/components/ui/input";
  import {
    GarageLifecycle,
    type EntitySummary,
    type GarageVehicleKind,
    type VehiclePage,
  } from "~/lib/api/types/data-contracts";
  import { garagePhotoURL, vehicleKindName } from "~/lib/garage";
  import { utf8Length } from "~/lib/utils";

  definePageMeta({ middleware: ["auth"] });
  const { t, te } = useI18n();
  const { garage: api, items } = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const page = ref<VehiclePage>();
  const kinds = ref<GarageVehicleKind[]>([]);
  const lifecycle = ref(GarageLifecycle.Active);
  const kind = ref("");
  const submittedSearch = ref("");
  const search = ref("");
  const searchTooLong = computed(() => utf8Length(search.value.trim()) > 255);
  function submitSearch() {
    if (!searchTooLong.value) submittedSearch.value = search.value.trim();
  }
  const view = ref<"list" | "suggestions" | "all">("list");
  const loading = ref(false);
  const failure = ref(false);
  const creationFailed = ref(false);
  const creating = ref(false);
  const showCreate = ref(false);
  const name = ref("");
  const location = ref<EntitySummary | null>(null);
  let request: AbortController | undefined;
  let createRequest: AbortController | undefined;
  const query = computed(() => JSON.stringify([view.value, lifecycle.value, kind.value, submittedSearch.value]));
  const loadedQuery = ref("");
  const loadedView = ref<typeof view.value>();
  const matchesQuery = computed(() => loadedQuery.value === query.value);
  const viewPage = computed(() => (loadedView.value === view.value ? page.value : undefined));
  const canCreate = computed(
    () => !!page.value?.canWrite && !readOnly.value && !creating.value && !!name.value.trim() && !!location.value
  );

  const vehicleItems = computed(
    () => viewPage.value?.vehicles.flatMap(vehicle => (vehicle.item ? [vehicle.item] : [])) ?? []
  );
  const vehicleDetails = computed(
    () =>
      new Map(
        viewPage.value?.vehicles.map(vehicle => [
          vehicle.entityId,
          [
            vehicle.modelYear,
            vehicle.manufacturer,
            vehicle.model,
            vehicleKindName(kinds.value, vehicle.kind, t, te),
            vehicle.openIssues ? t("garage.issues.open_count", vehicle.openIssues) : undefined,
          ]
            .filter(Boolean)
            .join(" · "),
        ])
      )
  );
  const { mode: presentation } = useDetailPresentation();
  function detailLink(id: string, setup: boolean) {
    if (presentation.value !== "adaptive") return `/garage/${id}`;
    return `/item/${id}${setup ? "?tab=issues" : ""}`;
  }
  const browse: ItemBrowseView = {
    href: item => detailLink(item.id, view.value !== "list"),
    details: item => vehicleDetails.value.get(item.id),
    photoUrl: garagePhotoURL,
  };

  const lifecycleOptions = [GarageLifecycle.Active, GarageLifecycle.Former, GarageLifecycle.Archived];
  useHead({ title: () => `HomeBox | ${t("garage.title")}` });

  let retryCursor: string | undefined;

  async function load(cursor?: string): Promise<boolean> {
    if (cursor && !matchesQuery.value) return false;
    request?.abort();
    const pending = new AbortController();
    request = pending;
    failure.value = false;
    retryCursor = cursor;
    const groupId = tenant.value;
    const owner = session.value;
    const requestQuery = query.value;
    const requestView = view.value;
    if (!groupId || !owner || readOnly.value) return false;
    const isCurrent = () =>
      !pending.signal.aborted && groupId === tenant.value && owner === session.value && !readOnly.value;
    const resultCurrent = () => isCurrent() && requestQuery === query.value;
    const previous = cursor ? (page.value?.vehicles ?? []) : [];
    const params = {
      q: submittedSearch.value,
      includeItem: true,
      ...(cursor ? { cursor } : {}),
      ...(view.value === "list"
        ? { lifecycle: lifecycle.value, kind: kind.value }
        : { candidates: true, suggested: view.value === "suggestions" }),
    };
    loading.value = true;
    try {
      const result = await garageRequest(api.list(groupId, params, pending.signal), pending.signal);
      if (!resultCurrent() || !result) return false;
      if (
        result.error ||
        result.fromCache ||
        result.data.groupId !== groupId ||
        result.data.vehicles.some(vehicle => vehicle.item?.id !== vehicle.entityId)
      ) {
        failure.value = true;
        return false;
      }
      page.value = { ...result.data, vehicles: [...previous, ...result.data.vehicles] };
      loadedQuery.value = requestQuery;
      loadedView.value = requestView;
      return true;
    } catch {
      if (resultCurrent()) failure.value = true;
      return false;
    } finally {
      if (isCurrent()) loading.value = false;
    }
  }

  watch(
    [tenant, session],
    () => {
      request?.abort();
      createRequest?.abort();
      page.value = undefined;
      loadedQuery.value = "";
      loadedView.value = undefined;
      loading.value = false;
      creating.value = false;
      name.value = "";
      location.value = null;
      showCreate.value = false;
      creationFailed.value = false;
      kinds.value = [];
    },
    { immediate: true, flush: "sync" }
  );
  watch(
    [tenant, session, readOnly],
    ([groupId, userSession, offline], _, onCleanup) => {
      const current = new AbortController();
      onCleanup(() => current.abort());
      if (!groupId || !userSession || offline) return;
      void garageRequest(api.definitions(groupId, current.signal), current.signal)
        .then(result => {
          if (result && !result.error && !current.signal.aborted) kinds.value = result.data.kinds;
        })
        .catch(() => undefined);
    },
    { immediate: true, flush: "sync" }
  );

  watch([tenant, session, lifecycle, kind, submittedSearch, view], () => void load(), { immediate: true });
  watch(
    readOnly,
    offline => {
      if (offline) {
        request?.abort();
        loading.value = false;
      } else {
        void load();
      }
    },
    { flush: "sync" }
  );
  onPageRefresh(async () => {
    if (!(await load())) throw new Error("failed to reload Garage vehicles");
  });

  function changeView(next: typeof view.value) {
    search.value = "";
    submittedSearch.value = "";
    view.value = next;
    showCreate.value = false;
  }

  async function createItem() {
    const groupId = tenant.value;
    const owner = session.value;
    const parentId = location.value?.id;
    if (!groupId || !owner || !parentId || !canCreate.value) return;
    const current = new AbortController();
    createRequest = current;
    const isCurrent = () => !current.signal.aborted && groupId === tenant.value && owner === session.value;
    creating.value = true;
    creationFailed.value = false;
    try {
      const result = await garageRequest(
        items.create(
          { name: name.value.trim(), description: "", quantity: 1, tagIds: [], parentId },
          current.signal,
          groupId
        ),
        current.signal
      );
      if (!result || !isCurrent()) return;
      creationFailed.value = result.error || !result.data?.id;
      if (!creationFailed.value && !readOnly.value) await navigateTo(detailLink(result.data.id, true));
    } catch {
      if (isCurrent()) creationFailed.value = true;
    } finally {
      if (isCurrent()) creating.value = false;
    }
  }

  onScopeDispose(() => {
    request?.abort();
    createRequest?.abort();
  });
</script>

<template>
  <main class="mx-auto w-full space-y-5 p-4 sm:p-6">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">{{ $t("garage.title") }}</h1>
      <Button v-if="page?.canWrite && view === 'list'" @click="changeView('suggestions')">{{
        $t("garage.add")
      }}</Button>
      <Button v-if="view !== 'list'" variant="outline" @click="changeView('list')">{{ $t("garage.back") }}</Button>
    </header>

    <p v-if="readOnly" role="status" class="rounded-lg border bg-card p-4">{{ $t("garage.offline") }}</p>
    <template v-else>
      <p v-if="page && !page.enabled" class="rounded-lg border bg-card p-4">
        {{ $t("garage.disabled") }}
        <NuxtLink class="font-medium underline" to="/collection/settings">{{
          $t("collection.tabs.settings")
        }}</NuxtLink>
      </p>
      <p v-else-if="page && !page.canWrite" class="rounded-lg border bg-card p-4">{{ $t("garage.paused") }}</p>
      <OwnershipCostPanel v-if="page?.enabled && view === 'list'" />
      <nav v-if="view === 'list'" :aria-label="$t('garage.lifecycle_filter')" class="flex flex-wrap gap-2">
        <Button
          v-for="statusOption in lifecycleOptions"
          :key="statusOption"
          :variant="lifecycle === statusOption ? 'default' : 'outline'"
          :aria-pressed="lifecycle === statusOption"
          @click="lifecycle = statusOption"
        >
          {{ $t(`garage.lifecycle.${statusOption}`) }}
        </Button>
      </nav>
      <div v-else class="space-y-3">
        <h2 class="text-lg font-semibold">{{ $t("garage.choose_item") }}</h2>
        <div class="flex flex-wrap gap-2">
          <Button
            :aria-pressed="view === 'suggestions'"
            :variant="view === 'suggestions' ? 'default' : 'outline'"
            @click="changeView('suggestions')"
            >{{ $t("garage.suggested") }}</Button
          >
          <Button
            :aria-pressed="view === 'all'"
            :variant="view === 'all' ? 'default' : 'outline'"
            @click="changeView('all')"
            >{{ $t("garage.eligible") }}</Button
          >
          <Button
            variant="outline"
            :aria-expanded="showCreate"
            :disabled="!page?.canWrite"
            @click="showCreate = !showCreate"
            >{{ $t("garage.create_item") }}</Button
          >
        </div>
        <form v-if="showCreate" class="space-y-2 rounded-lg border bg-card p-4" @submit.prevent="createItem">
          <label for="garage-new-name" class="block text-sm font-medium">{{ $t("global.name") }}</label>
          <Input id="garage-new-name" v-model="name" maxlength="255" required />
          <LocationSelector v-model="location" />
          <Button type="submit" :disabled="!canCreate">{{ $t("garage.create_continue") }}</Button>
          <p v-if="creationFailed" role="alert">{{ $t("garage.create_error") }}</p>
        </form>
      </div>

      <form class="flex flex-col gap-2 sm:flex-row sm:items-end" @submit.prevent="submitSearch">
        <div class="min-w-0 flex-1 space-y-1">
          <label for="garage-search" class="text-sm font-medium">{{ $t("garage.search") }}</label>
          <Input
            id="garage-search"
            v-model="search"
            type="search"
            :aria-invalid="searchTooLong"
            :aria-describedby="searchTooLong ? 'garage-search-error' : undefined"
            @search="submitSearch"
          />
          <p v-if="searchTooLong" id="garage-search-error" role="alert" class="text-sm text-destructive">
            {{ $t("components.form.too_long_bytes", { max: 255 }) }}
          </p>
        </div>
        <div v-if="view === 'list'" class="space-y-1">
          <label for="garage-kind" class="block text-sm font-medium">{{ $t("garage.kind") }}</label>
          <select
            id="garage-kind"
            v-model="kind"
            class="h-10 w-full rounded-md border border-input bg-background px-3 sm:w-auto"
          >
            <option value="">{{ $t("garage.all_kinds") }}</option>
            <option v-for="entry in kinds" :key="entry.key" :value="entry.key">
              {{ vehicleKindName(kinds, entry.key, t, te) }}
            </option>
          </select>
        </div>
        <Button type="submit" variant="outline">{{ $t("menu.search") }}</Button>
      </form>

      <p v-if="loading" role="status" class="text-sm text-muted-foreground">{{ $t("global.loading") }}</p>
      <div v-if="failure" role="alert" class="flex flex-wrap items-center gap-3">
        <p>{{ $t("garage.load_error") }}</p>
        <Button variant="outline" @click="load(retryCursor)">{{ $t("garage.retry") }}</Button>
      </div>
      <div v-if="matchesQuery && page && !page.vehicles.length" class="space-y-3 rounded-lg border bg-card p-4">
        <p>
          {{
            $t(
              view === "suggestions"
                ? "garage.no_suggestions"
                : view === "all"
                  ? "garage.no_eligible"
                  : "garage.no_vehicles"
            )
          }}
        </p>
        <Button v-if="view === 'suggestions'" variant="outline" @click="changeView('all')">{{
          $t("garage.eligible")
        }}</Button>
      </div>
      <ItemViewSelectable
        v-if="vehicleItems.length"
        :items="vehicleItems"
        :browse="browse"
        :title="view === 'list' ? $t('garage.vehicles') : undefined"
        :hide-count="!!viewPage?.nextCursor"
      />
      <Button
        v-if="matchesQuery && page?.nextCursor"
        variant="outline"
        :disabled="loading"
        @click="load(page.nextCursor ?? undefined)"
        >{{ $t("garage.load_more") }}</Button
      >
    </template>
  </main>
</template>
