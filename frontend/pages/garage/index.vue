<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { useI18n } from "vue-i18n";
  import ItemViewSelectable from "~/components/Item/View/Selectable.vue";
  import type { ItemBrowseView } from "~/components/Item/View/browse";
  import BaseContainer from "~/components/Base/Container.vue";
  import AppFeatureOff from "~/components/App/FeatureOff.vue";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Button } from "~/components/ui/button";
  import { toast } from "@/components/ui/sonner";
  import OwnershipCostPanel from "~/components/Garage/OwnershipCostPanel.vue";
  import LocationSelector from "~/components/Location/Selector.vue";
  import { Input } from "~/components/ui/input";
  import { Checkbox } from "~/components/ui/checkbox";
  import {
    GarageLifecycle,
    type EntitySummary,
    type GarageVehicleKind,
    type VehiclePage,
  } from "~/lib/api/types/data-contracts";
  import MdiPlus from "~icons/mdi/plus";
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
  const route = useRoute();
  const router = useRouter();
  /** Adding a vehicle has its own address, so that Back leads to the list. */
  const adding = computed(() => (["new", "existing"] as const).find(way => way === route.query.add));
  /** Counts the changes of that address, so that a slow answer does not move a page that was left. */
  let visit = 0;
  const taggedOnly = ref(true);
  const noneTagged = ref(false);
  const view = computed(() => {
    if (!adding.value) return "list";
    return adding.value === "existing" && (!taggedOnly.value || noneTagged.value) ? "all" : "suggestions";
  });
  const loading = ref(false);
  const failure = ref(false);
  const creationFailed = ref(false);
  const creating = ref(false);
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
            .filter(fact => !!fact)
            .map(String),
        ])
      )
  );
  function detailLink(id: string, setup: boolean) {
    return `/item/${id}${setup ? "/edit?setup=vehicle" : ""}`;
  }
  const browse: ItemBrowseView = {
    href: item => detailLink(item.id, view.value !== "list"),
    details: item => vehicleDetails.value.get(item.id),
    photoUrl: garagePhotoURL,
  };

  const lifecycleOptions = [GarageLifecycle.Active, GarageLifecycle.Former, GarageLifecycle.Archived];
  usePageTitle(() => t(adding.value ? "garage.add" : "garage.title"));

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
      if (requestView === "suggestions" && !submittedSearch.value)
        noneTagged.value = !page.value.vehicles.length && !page.value.nextCursor;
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
      noneTagged.value = false;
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
  /** An item can have got a vehicle tag since all items were listed for want of one. */
  async function recheckTagged() {
    if (!noneTagged.value || view.value !== "all" || !tenant.value || readOnly.value) return;
    const [groupId, owner, recheck] = [tenant.value, session.value, visit];
    const result = await api.list(groupId, { includeItem: true, candidates: true, suggested: true }).catch(() => null);
    if (groupId !== tenant.value || owner !== session.value || recheck !== visit) return;
    if (!result || result.error || result.fromCache || result.data.groupId !== groupId) return;
    if (!result.data.vehicles.length) return;
    // A search goes on in all items, now with the choice to limit it.
    if (submittedSearch.value) taggedOnly.value = false;
    noneTagged.value = false;
    await nextTick();
  }
  onPageRefresh(async () => {
    await recheckTagged();
    if (!(await load())) throw new Error("failed to reload Garage vehicles");
  });

  watch(
    adding,
    (way, before) => {
      visit++;
      search.value = "";
      submittedSearch.value = "";
      if (way && before) return;
      taggedOnly.value = true;
      noneTagged.value = false;
    },
    { flush: "sync" }
  );
  function add(way: "new" | "existing") {
    const to = { path: "/garage", query: { add: way } };
    // Changing between the two is not a step to go back over.
    void (adding.value ? router.replace(to) : router.push(to));
  }

  async function createItem() {
    const groupId = tenant.value;
    const owner = session.value;
    const parentId = location.value?.id;
    if (!groupId || !owner || !parentId || !canCreate.value) return;
    const current = new AbortController();
    const started = visit;
    const sent = name.value;
    createRequest = current;
    const isCurrent = () => !current.signal.aborted && groupId === tenant.value && owner === session.value;
    creating.value = true;
    creationFailed.value = false;
    try {
      const result = await garageRequest(
        items.create(
          { name: sent.trim(), description: "", quantity: 1, tagIds: [], parentId },
          current.signal,
          groupId
        ),
        current.signal
      );
      if (!result || !isCurrent()) return;
      creationFailed.value = result.error || !result.data?.id;
      if (creationFailed.value) return;
      if (started !== visit) {
        toast.success(t("garage.item_added", { name: sent.trim() }));
        if (name.value === sent) name.value = "";
      } else if (!readOnly.value) await navigateTo(detailLink(result.data.id, true));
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
  <BaseContainer class="space-y-5">
    <AppPageHeader
      :title="$t(adding ? 'garage.add' : 'garage.title')"
      :back="adding ? { to: '/garage', label: $t('garage.title') } : undefined"
      class="mb-0"
    >
      <template v-if="page?.canWrite && !adding" #actions>
        <Button @click="add('new')">
          <MdiPlus />
          {{ $t("garage.add") }}
        </Button>
      </template>
    </AppPageHeader>

    <p v-if="readOnly" role="status" class="rounded-lg border bg-card p-4">{{ $t("garage.offline") }}</p>
    <template v-else>
      <AppFeatureOff v-if="tenant && page && !page.enabled" :feature="$t('garage.title')" :collection="tenant" />
      <p v-else-if="page && !page.canWrite" class="rounded-lg border bg-card p-4">{{ $t("garage.paused") }}</p>
      <nav v-if="!adding" :aria-label="$t('garage.lifecycle_filter')" class="flex flex-wrap gap-2">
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
      <div v-else class="flex flex-wrap gap-2" role="group" :aria-label="$t('garage.add')">
        <Button
          v-for="way in ['new', 'existing'] as const"
          :key="way"
          :variant="adding === way ? 'default' : 'outline'"
          :aria-pressed="adding === way"
          @click="add(way)"
        >
          {{ $t(`garage.add_from.${way}`) }}
        </Button>
      </div>

      <form v-if="adding === 'new'" class="space-y-3 rounded-lg border bg-card p-4" @submit.prevent="createItem">
        <p class="text-sm text-muted-foreground">{{ $t("garage.add_from.new_help") }}</p>
        <div class="space-y-1">
          <label for="garage-new-name" class="block text-sm font-medium">{{ $t("global.name") }}</label>
          <Input id="garage-new-name" v-model="name" maxlength="255" required />
        </div>
        <LocationSelector v-model="location" />
        <Button type="submit" :disabled="!canCreate">{{ $t("garage.create_continue") }}</Button>
        <p v-if="creationFailed" role="alert">{{ $t("garage.create_error") }}</p>
      </form>
      <p v-else-if="adding" class="text-sm text-muted-foreground">
        {{ $t(noneTagged ? "garage.add_from.none_tagged" : "garage.add_from.existing_help") }}
      </p>

      <form
        v-if="adding !== 'new'"
        class="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-end"
        @submit.prevent="submitSearch"
      >
        <div class="min-w-0 flex-1 space-y-1 sm:min-w-64">
          <label for="garage-search" class="block text-sm font-medium">{{ $t("garage.search") }}</label>
          <Input
            id="garage-search"
            v-model="search"
            type="search"
            :aria-invalid="searchTooLong"
            :aria-describedby="searchTooLong ? 'garage-search-error' : undefined"
            @search="submitSearch"
          />
        </div>
        <div v-if="!adding" class="space-y-1">
          <label for="garage-kind" class="block text-sm font-medium">{{ $t("garage.kind") }}</label>
          <FormSelect
            id="garage-kind"
            v-model="kind"
            class="sm:w-auto sm:min-w-40"
            :options="[
              { value: '', label: $t('garage.all_kinds') },
              ...kinds.map(entry => ({ value: entry.key, label: vehicleKindName(kinds, entry.key, t, te) })),
            ]"
          />
        </div>
        <Button type="submit" variant="outline" class="h-10">{{ $t("menu.search") }}</Button>
        <!-- Below the row, so that the fields and the button stay level. -->
        <p v-if="searchTooLong" id="garage-search-error" role="alert" class="basis-full text-sm text-destructive">
          {{ $t("components.form.too_long_bytes", { max: 255 }) }}
        </p>
      </form>
      <label
        v-if="adding === 'existing' && !noneTagged"
        class="flex min-h-9 w-fit items-center gap-2 text-sm coarse:min-h-11"
      >
        <Checkbox v-model="taggedOnly" />
        {{ $t("garage.add_from.tagged_only") }}
      </label>

      <p v-if="loading && adding !== 'new'" role="status" class="text-sm text-muted-foreground">
        {{ $t("global.loading") }}
      </p>
      <div v-if="failure" role="alert" class="flex flex-wrap items-center gap-3">
        <p>{{ $t("garage.load_error") }}</p>
        <Button variant="outline" @click="load(retryCursor)">{{ $t("garage.retry") }}</Button>
      </div>
      <template v-if="adding !== 'new'">
        <div
          v-if="matchesQuery && page && !page.vehicles.length"
          class="flex flex-wrap items-center gap-3 rounded-lg border bg-card p-4"
        >
          <p>{{ $t(adding ? "garage.add_from.no_match" : "garage.no_vehicles") }}</p>
          <Button v-if="view === 'suggestions'" variant="outline" @click="taggedOnly = false">
            {{ $t("garage.add_from.all") }}
          </Button>
        </div>
        <ItemViewSelectable
          v-if="vehicleItems.length"
          :items="vehicleItems"
          :browse="browse"
          :title="adding ? undefined : $t('garage.vehicles')"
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
      <OwnershipCostPanel v-if="page?.enabled && !adding" />
    </template>
  </BaseContainer>
</template>
