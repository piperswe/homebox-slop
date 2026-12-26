<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiGarage from "~icons/mdi/garage";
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
  import { vehicleKindName } from "~/lib/garage";

  definePageMeta({ middleware: ["auth"] });
  const { t } = useI18n();
  const { garage: api, items } = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const page = ref<VehiclePage>();
  const kinds = ref<GarageVehicleKind[]>([]);
  const lifecycle = ref(GarageLifecycle.Active);
  const kind = ref("");
  const submittedSearch = ref("");
  const search = ref("");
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

  const lifecycleOptions = [GarageLifecycle.Active, GarageLifecycle.Former, GarageLifecycle.Archived];
  useHead({ title: () => `HomeBox | ${t("garage.title")}` });

  async function load(cursor?: string) {
    request?.abort();
    const current = new AbortController();
    request = current;
    if (!cursor) page.value = undefined;
    failure.value = false;
    const groupId = tenant.value;
    if (!groupId || !session.value || readOnly.value) return;
    const previous = page.value?.vehicles ?? [];
    const params = {
      q: submittedSearch.value,
      ...(cursor ? { cursor } : {}),
      ...(view.value === "list"
        ? { lifecycle: lifecycle.value, kind: kind.value }
        : {
            candidates: true,
            suggested: view.value === "suggestions",
          }),
    };
    loading.value = true;
    const result = await garageRequest(api.list(groupId, params, current.signal), current.signal);
    if (!result || groupId !== tenant.value) return;
    loading.value = false;
    failure.value = result.error || result.data.groupId !== groupId;
    if (!failure.value) page.value = { ...result.data, vehicles: [...previous, ...result.data.vehicles] };
  }

  watch(
    [tenant, session, readOnly],
    ([groupId, userSession, offline], _, onCleanup) => {
      request?.abort();
      createRequest?.abort();
      page.value = undefined;
      loading.value = false;
      creating.value = false;
      name.value = "";
      location.value = null;
      showCreate.value = false;
      creationFailed.value = false;
      kinds.value = [];
      const current = new AbortController();
      onCleanup(() => current.abort());
      if (!groupId || !userSession || offline) return;
      void garageRequest(api.definitions(groupId, current.signal), current.signal).then(result => {
        if (result && !result.error) kinds.value = result.data.kinds;
      });
    },
    { immediate: true, flush: "sync" }
  );

  watch([tenant, session, readOnly, lifecycle, kind, submittedSearch, view], () => void load(), { immediate: true });
  onPageRefresh(() => load());

  function changeView(next: typeof view.value) {
    search.value = "";
    submittedSearch.value = "";
    view.value = next;
    showCreate.value = false;
  }

  async function createItem() {
    const groupId = tenant.value;
    if (!groupId || !name.value.trim() || !location.value || !page.value?.canWrite || readOnly.value || creating.value)
      return;
    const current = new AbortController();
    createRequest = current;
    creating.value = true;
    creationFailed.value = false;
    const result = await garageRequest(
      items.create(
        { name: name.value.trim(), description: "", quantity: 1, tagIds: [], parentId: location.value.id },
        current.signal,
        groupId
      ),
      current.signal
    );
    if (!result) return;
    creating.value = false;
    creationFailed.value = result.error;
    if (!result.error) await navigateTo(`/garage/${result.data.id}`);
  }

  onScopeDispose(() => {
    request?.abort();
    createRequest?.abort();
  });
</script>

<template>
  <main class="mx-auto w-full max-w-5xl space-y-5 p-4 sm:p-6">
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
          <Button type="submit" :disabled="creating || !name.trim() || !location">{{
            $t("garage.create_continue")
          }}</Button>
          <p v-if="creationFailed" role="alert">{{ $t("garage.create_error") }}</p>
        </form>
      </div>

      <form class="flex flex-col gap-2 sm:flex-row sm:items-end" @submit.prevent="submittedSearch = search.trim()">
        <div class="min-w-0 flex-1 space-y-1">
          <label for="garage-search" class="text-sm font-medium">{{ $t("garage.search") }}</label>
          <Input
            id="garage-search"
            v-model="search"
            type="search"
            maxlength="255"
            @search="submittedSearch = search.trim()"
          />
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
              {{ vehicleKindName(kinds, entry.key, t) }}
            </option>
          </select>
        </div>
        <Button type="submit" variant="outline">{{ $t("menu.search") }}</Button>
      </form>

      <p v-if="loading" role="status" class="text-sm text-muted-foreground">{{ $t("global.loading") }}</p>
      <div v-if="failure" role="alert" class="flex flex-wrap items-center gap-3">
        <p>{{ $t("garage.load_error") }}</p>
        <Button variant="outline" @click="load()">{{ $t("garage.retry") }}</Button>
      </div>
      <div v-if="page && !page.vehicles.length" class="space-y-3 rounded-lg border bg-card p-4">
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
      <ul v-if="page?.vehicles.length" class="grid gap-3 sm:grid-cols-2">
        <li v-for="vehicle in page.vehicles" :key="vehicle.entityId" class="min-w-0 rounded-lg border bg-card">
          <NuxtLink
            :to="`/garage/${vehicle.entityId}`"
            class="flex h-full items-center gap-3 rounded-lg p-4 hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <MdiGarage class="size-7 shrink-0 text-muted-foreground" aria-hidden="true" />
            <div class="min-w-0">
              <p class="break-words font-semibold">{{ vehicle.name }}</p>
              <p v-if="vehicle.openIssues" class="text-sm">{{ $t("garage.issues.open_count", vehicle.openIssues) }}</p>
              <p class="break-words text-sm text-muted-foreground">
                {{
                  [vehicle.modelYear, vehicle.manufacturer, vehicle.model, vehicleKindName(kinds, vehicle.kind, t)]
                    .filter(Boolean)
                    .join(" · ")
                }}
              </p>
            </div>
          </NuxtLink>
        </li>
      </ul>
      <Button
        v-if="page?.nextCursor"
        variant="outline"
        :disabled="loading"
        @click="load(page.nextCursor ?? undefined)"
        >{{ $t("garage.load_more") }}</Button
      >
    </template>
  </main>
</template>
