<script setup lang="ts">
  import { TabsContent, TabsList, TabsRoot, TabsTrigger } from "reka-ui";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import OwnershipCostPanel from "~/components/Garage/OwnershipCostPanel.vue";
  import IssueWorkspace from "~/components/Garage/IssueWorkspace.vue";
  import ProfileForm from "~/components/Garage/ProfileForm.vue";
  import MeterPanel from "~/components/Garage/MeterPanel.vue";
  import ConnectorPanel from "~/components/Garage/ConnectorPanel.vue";
  import OwnershipPanel from "~/components/Garage/OwnershipPanel.vue";
  import SchedulePanel from "~/components/Garage/SchedulePanel.vue";
  import CapturePanel from "~/components/Garage/CapturePanel.vue";
  import ServicePanel from "~/components/Garage/ServicePanel.vue";
  import PartsPanel from "~/components/Garage/PartsPanel.vue";
  import WheelsPanel from "~/components/Garage/WheelsPanel.vue";
  import EnergyPanel from "~/components/Garage/EnergyPanel.vue";
  import {
    GarageLifecycle,
    type GarageVehicleDefinitions,
    type VehicleDetail,
    type VehicleIdentifiers,
  } from "~/lib/api/types/data-contracts";
  import { formatVehicleDate, garagePhotoURL, vehicleKindName } from "~/lib/garage";
  import { formatGarageInventoryAmount } from "~/lib/garage-ownership";

  definePageMeta({ middleware: ["auth"] });
  const { t, te, locale } = useI18n();
  const route = useRoute();
  const router = useRouter();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const id = computed(() => String(route.params.id));
  const detail = ref<VehicleDetail>();
  const issueWorkspace = ref<InstanceType<typeof IssueWorkspace>>();
  const schedulePanel = ref<InstanceType<typeof SchedulePanel>>();
  const energyPanel = ref<InstanceType<typeof EnergyPanel>>();
  const ownershipPanel = ref<InstanceType<typeof OwnershipCostPanel>>();
  const meters = ref<InstanceType<typeof MeterPanel>>();
  const wheels = ref<InstanceType<typeof WheelsPanel>>();
  const parts = ref<InstanceType<typeof PartsPanel>>();

  function refreshVehicleService(origin: "service" | "meter" | "parts" | "wheels" = "service") {
    void schedulePanel.value?.refresh();
    void ownershipPanel.value?.refresh();
    void energyPanel.value?.refresh();
    if (origin !== "meter") void meters.value?.refreshSnapshots();
    if (origin !== "wheels") void wheels.value?.refreshSnapshots();
    if (origin !== "parts" && origin !== "wheels") void parts.value?.refreshSnapshots();
    if (origin === "service") void issueWorkspace.value?.refreshSnapshots();
  }
  const editDetail = ref<VehicleDetail>();
  const definitions = ref<GarageVehicleDefinitions>();
  const identifiers = ref<VehicleIdentifiers>();
  const error = ref(false);
  const privateError = ref(false);
  const loading = ref(false);
  const privateLoading = ref(false);
  const profileFields = ["market", "generation", "trim", "powertrain", "drivetrain", "paintCode"] as const;
  const capabilityFields = [
    "identifierFormat",
    "wheelLayout",
    "propulsion",
    "finalDrive",
    "suspension",
    "battery",
    "distanceUnit",
  ] as const;

  const tabs = ["overview", "service", "issues", "equipment", "usage", "ownership", "imports", "activity"] as const;
  const requestedTab = computed(() => tabs.find(tab => tab === route.query.tab));
  const hasServiceLink = computed(() =>
    [route.query.appointment, route.query.visit].some(value => typeof value === "string" && value.length > 0)
  );
  const ownershipHash = computed(() => route.hash === "#garage-ownership");
  const selectedTab = computed(() => {
    if (!detail.value?.profile) return "issues";
    return requestedTab.value ?? (hasServiceLink.value ? "service" : ownershipHash.value ? "ownership" : "overview");
  });

  let switchingTab = false;

  function serviceRecordLinkHandled(kind: "appointment" | "visit", recordId: string) {
    const current = router.currentRoute.value;
    if (switchingTab || current.fullPath !== route.fullPath || current.query[kind] !== recordId) return;
    // Handle a service link once so browser history cannot reopen it over a draft.
    const query = { ...current.query };
    delete query.appointment;
    delete query.visit;
    void router.replace({ path: current.path, hash: current.hash, query: { ...query, tab: selectedTab.value } });
  }

  async function selectTab(tab: string | number) {
    if (switchingTab || tab === selectedTab.value || !tabs.some(value => value === tab)) return;
    const {
      path,
      query: { appointment, visit, ...query },
    } = route;
    const hash = ownershipHash.value ? "" : route.hash;
    switchingTab = true;
    try {
      if (ownershipHash.value || appointment !== undefined || visit !== undefined) {
        // Leave a tab location in history without replaying the warranty or editor link.
        const failure = await router.replace({ path, hash, query: { ...query, tab: selectedTab.value } });
        if (failure) return;
      }
      await router.push({ path, hash, query: { ...query, tab: tab === "overview" ? undefined : String(tab) } });
    } finally {
      switchingTab = false;
    }
  }

  let request: AbortController | undefined;
  let privateRequest: AbortController | undefined;

  useHead({ title: () => `HomeBox | ${t("garage.title")}` });

  async function load(reset = true) {
    request?.abort();
    if (reset) {
      privateRequest?.abort();
      detail.value = undefined;
      definitions.value = undefined;
      editDetail.value = undefined;
      identifiers.value = undefined;
      privateLoading.value = false;
      privateError.value = false;
    }
    const current = new AbortController();
    request = current;
    loading.value = false;
    error.value = false;
    if (!tenant.value || !session.value || readOnly.value) return;
    const groupId = tenant.value;
    loading.value = !detail.value;
    const [result, definitionsResult] = await Promise.all([
      garageRequest(api.garage.get(groupId, id.value, false, current.signal), current.signal),
      garageRequest(api.garage.definitions(groupId, current.signal), current.signal),
    ]);
    if (!result || !definitionsResult || groupId !== tenant.value) return;
    loading.value = false;
    if (result.error || definitionsResult.error || result.data.groupId !== groupId) {
      if (!reset && detail.value) throw new Error(t("garage.load_error"));
      error.value = true;
      return;
    }
    detail.value = result.data;
    definitions.value = definitionsResult.data;
  }

  watch([tenant, session, readOnly, id], () => void load(), { immediate: true, flush: "sync" });
  onPageRefresh(() => load(false));
  onScopeDispose(() => {
    request?.abort();
    privateRequest?.abort();
  });

  async function readPrivate(edit: boolean) {
    if (!detail.value || detail.value.groupId !== tenant.value || readOnly.value) return;
    privateRequest?.abort();
    const current = new AbortController();
    privateRequest = current;
    privateError.value = false;
    privateLoading.value = true;
    const result = await garageRequest(
      api.garage.get(detail.value.groupId, id.value, true, current.signal),
      current.signal
    );
    if (!result) return;
    privateLoading.value = false;
    privateError.value = result.error || result.data.groupId !== tenant.value;
    if (privateError.value) return;
    if (edit) {
      identifiers.value = undefined;
      editDetail.value = result.data;
    } else {
      identifiers.value = result.data.profile?.identifiers ?? undefined;
    }
  }

  function saved(data: VehicleDetail) {
    if (data.groupId !== tenant.value) return;
    detail.value = data;
    editDetail.value = undefined;
  }

  function readingChanged(item: string) {
    if (item === id.value) refreshVehicleService("meter");
  }

  function currency(value: number) {
    return formatGarageInventoryAmount(value, detail.value?.currency ?? "", locale.value);
  }

  const photo = computed(() => {
    if (!detail.value?.photoId) return;
    return garagePhotoURL(api.authURL(`/entities/${id.value}/attachments/${detail.value.photoId}`));
  });
  const locationRoute = computed(() => (detail.value?.location ? `/location/${detail.value.location.id}` : ""));
  const itemRoute = computed(() => `/item/${id.value}`);
</script>

<template>
  <main class="mx-auto w-full max-w-4xl space-y-4 p-4 sm:p-6">
    <NuxtLink to="/garage" class="inline-flex min-h-10 items-center font-medium underline">{{
      $t("garage.back")
    }}</NuxtLink>
    <p v-if="readOnly" role="status" class="rounded-lg border bg-card p-4">{{ $t("garage.offline") }}</p>
    <p v-else-if="loading" role="status">{{ $t("global.loading") }}</p>
    <div v-else-if="error" role="alert" class="flex flex-wrap items-center gap-3">
      <p>{{ $t("garage.load_error") }}</p>
      <Button variant="outline" @click="load()">{{ $t("garage.retry") }}</Button>
    </div>
    <template v-else-if="detail">
      <header class="space-y-2">
        <h1 class="break-words text-2xl font-semibold">{{ detail.name }}</h1>
        <p v-if="detail.profile || detail.hasIssueHistory" class="text-sm font-medium">
          {{ $t(`garage.lifecycle.${detail.lifecycle}`) }}
        </p>
        <p class="text-muted-foreground">
          {{
            [
              detail.modelYear,
              detail.manufacturer,
              detail.model,
              vehicleKindName(definitions?.kinds ?? [], detail.kind, t, te),
            ]
              .filter(Boolean)
              .join(" · ")
          }}
        </p>
        <div class="flex flex-wrap gap-2">
          <Button as-child variant="outline"
            ><NuxtLink :to="itemRoute">{{ $t("garage.open_item") }}</NuxtLink></Button
          >
          <Button v-if="detail.profile" as-child variant="outline"
            ><NuxtLink :to="`${itemRoute}/maintenance`">{{ $t("global.maintenance") }}</NuxtLink></Button
          >
          <Button
            v-if="!editDetail && detail.canWrite && (detail.canEnable || detail.profile?.editable)"
            :disabled="privateLoading"
            @click="readPrivate(true)"
          >
            {{ $t(detail.profile ? "garage.edit" : "garage.enable_vehicle") }}
          </Button>
        </div>
      </header>
      <p v-if="!detail.enabled" class="rounded-lg border bg-card p-4">
        {{ $t("garage.disabled") }}
        <NuxtLink class="font-medium underline" to="/collection/settings">{{
          $t("collection.tabs.settings")
        }}</NuxtLink>
      </p>
      <p v-else-if="!detail.canWrite" class="rounded-lg border bg-card p-4">{{ $t("garage.paused") }}</p>
      <p v-if="privateError" role="alert">{{ $t("garage.load_error") }}</p>
      <ProfileForm
        v-if="editDetail && definitions"
        :detail="editDetail"
        :definitions="definitions"
        @saved="saved"
        @cancel="editDetail = undefined"
      />

      <p
        v-if="!detail.profile && !editDetail && (detail.canEnable || !detail.hasIssueHistory)"
        class="rounded-lg border bg-card p-4"
      >
        {{ $t(detail.canEnable ? "garage.setup_description" : "garage.ineligible") }}
      </p>

      <TabsRoot
        :model-value="selectedTab"
        :unmount-on-hide="false"
        activation-mode="manual"
        class="space-y-4"
        @update:model-value="selectTab"
      >
        <TabsList
          v-if="detail.profile"
          :aria-label="$t('garage.tabs.label')"
          class="flex flex-wrap gap-1 rounded-lg border bg-muted p-1.5"
        >
          <TabsTrigger
            v-for="tab in tabs"
            :key="tab"
            :value="tab"
            class="min-h-10 rounded-md px-3 py-2 text-sm font-medium text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[state=active]:bg-background data-[state=active]:text-foreground data-[state=active]:shadow-sm"
          >
            {{ $t(`garage.tabs.${tab}`) }}
          </TabsTrigger>
        </TabsList>
        <TabsContent v-if="detail.profile" value="overview" class="space-y-4">
          <section class="space-y-4 rounded-lg border bg-card p-4 sm:p-5">
            <h2 class="text-lg font-semibold">{{ $t("garage.overview") }}</h2>
            <div class="grid gap-4 sm:grid-cols-2">
              <NuxtLink v-if="photo" :to="itemRoute" :aria-label="$t('garage.open_item')" class="block">
                <img :src="photo" alt="" class="max-h-72 w-full rounded-md bg-muted object-contain" />
              </NuxtLink>
              <dl class="grid grid-cols-2 content-start gap-2 text-sm">
                <dt class="font-medium">{{ $t("global.location") }}</dt>
                <dd class="break-words">
                  <NuxtLink v-if="detail.location" :to="locationRoute" class="underline">{{
                    detail.location.name
                  }}</NuxtLink><span v-else>{{ $t("garage.missing") }}</span>
                </dd>
                <dt class="font-medium">{{ $t("items.purchase_price") }}</dt>
                <dd>
                  <NuxtLink
                    :to="`${itemRoute}${detail.purchasePrice ? '#purchase-details' : '/edit'}`"
                    class="underline"
                    >{{ detail.purchasePrice ? currency(detail.purchasePrice) : $t("garage.missing") }}</NuxtLink
                  >
                </dd>
                <dt class="font-medium">{{ $t("items.estimated_market_value") }}</dt>
                <dd>
                  <NuxtLink
                    :to="`${itemRoute}${detail.estimatedMarketValue == null ? '/edit' : '#market-value-details'}`"
                    class="underline"
                    >{{
                      detail.estimatedMarketValue == null ? $t("garage.missing") : currency(detail.estimatedMarketValue)
                    }}</NuxtLink
                  >
                </dd>
                <template v-for="field in profileFields" :key="field">
                  <dt v-if="detail.profile[field]" class="font-medium">{{ $t(`garage.fields.${field}`) }}</dt>
                  <dd v-if="detail.profile[field]" class="break-words">{{ detail.profile[field] }}</dd>
                </template>
              </dl>
            </div>
            <details class="rounded-md border p-3">
              <summary class="cursor-pointer font-medium">{{ $t("garage.configuration") }}</summary>
              <dl class="mt-3 grid grid-cols-2 gap-2 text-sm">
                <template v-for="field in capabilityFields" :key="field">
                  <dt>{{ $t(`garage.fields.${field}`) }}</dt>
                  <dd>
                    {{ $t(`garage.options.${detail.profile.capabilities[field]}`, detail.profile.capabilities[field]) }}
                  </dd>
                </template>
                <dt>{{ $t("garage.fields.registration") }}</dt>
                <dd>{{ $t(detail.profile.capabilities.registration ? "global.yes" : "global.no") }}</dd>
                <dt>{{ $t("garage.fields.ridingHours") }}</dt>
                <dd>{{ $t(detail.profile.capabilities.ridingHours ? "global.yes" : "global.no") }}</dd>
              </dl>
            </details>
            <p v-if="!detail.profile.editable" class="text-sm text-muted-foreground">{{ $t("garage.future_kind") }}</p>
            <p v-if="detail.lifecycle !== GarageLifecycle.Active" class="text-sm text-muted-foreground">
              {{ $t("garage.retired_pending", { count: detail.pendingMaintenance }) }}
              <NuxtLink :to="`${itemRoute}/maintenance`" class="underline">{{ $t("garage.review_work") }}</NuxtLink>
            </p>
            <Button
              v-if="!editDetail"
              variant="outline"
              :disabled="privateLoading"
              @click="identifiers ? (identifiers = undefined) : readPrivate(false)"
            >
              {{ $t(identifiers ? "garage.hide_identifiers" : "garage.show_identifiers") }}
            </Button>
            <dl v-if="identifiers" class="grid grid-cols-2 gap-2 text-sm">
              <dt>{{ $t("garage.fields.vin") }}</dt>
              <dd class="break-words">{{ identifiers.vin || $t("garage.missing") }}</dd>
              <dt>{{ $t("garage.fields.frameNumber") }}</dt>
              <dd class="break-words">{{ identifiers.frameNumber || $t("garage.missing") }}</dd>
              <dt>{{ $t("garage.item_serial") }}</dt>
              <dd class="break-words">{{ identifiers.itemSerial || $t("garage.missing") }}</dd>
            </dl>
          </section>
        </TabsContent>
        <TabsContent v-if="detail.profile" value="service" class="space-y-4">
          <SchedulePanel ref="schedulePanel" :item-id="id" />
          <ServicePanel
            :key="`service-${id}`"
            :item-id="id"
            @changed="refreshVehicleService()"
            @record-link-handled="serviceRecordLinkHandled"
          />
        </TabsContent>
        <TabsContent
          v-if="detail.profile || detail.canEnable || detail.hasIssueHistory"
          v-bind="detail.profile ? {} : { role: undefined, 'aria-labelledby': undefined, tabindex: undefined }"
          value="issues"
        >
          <IssueWorkspace
            ref="issueWorkspace"
            :key="`${detail.groupId}-${id}`"
            :group-id="detail.groupId"
            :item-id="id"
            :currency="detail.currency"
            :can-write="detail.canWrite && detail.lifecycle === GarageLifecycle.Active"
            @count="
              value => {
                if (detail) detail.openIssues = value;
              }
            "
          />
        </TabsContent>
        <TabsContent v-if="detail.profile" value="equipment" class="space-y-4">
          <WheelsPanel
            v-if="detail.profile.capabilities.wheelLayout !== 'none'"
            ref="wheels"
            :key="`wheels-${id}-${detail.profile.capabilities.wheelLayout}-${detail.lifecycle}`"
            :item-id="id"
            :vehicle-kind="detail.profile.kind"
            :distance-unit="detail.profile.capabilities.distanceUnit"
            :layouts="definitions?.options.wheelLayouts"
            @changed="refreshVehicleService('wheels')"
          />
          <PartsPanel
            ref="parts"
            :key="`parts-${id}`"
            :item-id="id"
            :show-empty="detail.enabled || detail.profile.capabilities.wheelLayout === 'none'"
            @changed="item => item === id && refreshVehicleService('parts')"
          />
        </TabsContent>
        <TabsContent v-if="detail.profile" value="usage" class="space-y-4">
          <MeterPanel
            ref="meters"
            :key="`${id}:${detail.lifecycle}`"
            :item-id="id"
            :vehicle-unit="detail.profile.capabilities.distanceUnit"
            show-offline
            @changed="readingChanged"
          />
          <EnergyPanel ref="energyPanel" :key="`energy-${id}`" :item-id="id" @changed="ownershipPanel?.refresh()" />
        </TabsContent>
        <TabsContent v-if="detail.profile" value="ownership" class="space-y-4">
          <OwnershipPanel :item-id="id" show-offline />
          <OwnershipCostPanel
            ref="ownershipPanel"
            :item-id="id"
            @sold="runPageRefresh"
            @expense-changed="energyPanel?.refresh()"
          />
        </TabsContent>
        <TabsContent v-if="detail.profile" value="imports" class="space-y-4">
          <CapturePanel v-if="detail.canWrite" :item-id="id" :currency="detail.currency" @changed="runPageRefresh" />
          <p v-else class="rounded-lg border bg-card p-4">{{ $t("garage.tabs.imports_unavailable") }}</p>
          <ConnectorPanel
            :item-id="id"
            :time-zone="detail.timeZone"
            :can-connect="detail.canWrite && detail.lifecycle === GarageLifecycle.Active"
            @observation-confirmed="issueWorkspace?.refreshObservation($event)"
          />
        </TabsContent>
        <TabsContent v-if="detail.profile" value="activity" class="space-y-4">
          <section class="space-y-3 rounded-lg border bg-card p-4 sm:p-5">
            <h2 class="text-lg font-semibold">{{ $t("garage.activity") }}</h2>
            <div
              v-if="detail.disposition && detail.disposition.precision !== 'day'"
              class="rounded-md border p-3 text-sm"
            >
              <p class="font-medium">{{ $t(`ownership.disposition.kinds.${detail.disposition.kind}`) }}</p>
              <p>{{ detail.disposition.date || $t("ownership.disposition.dates.unknown") }}</p>
            </div>
            <ol class="divide-y">
              <li
                v-for="(event, index) in detail.activity"
                :key="index"
                class="flex flex-wrap items-baseline justify-between gap-2 py-2"
              >
                <span class="min-w-0 break-words">{{
                  event.kind === "disposition" && detail.disposition
                    ? $t(`ownership.disposition.kinds.${detail.disposition.kind}`)
                    : event.name || $t(`garage.events.${event.kind}`)
                }}</span>
                <time :datetime="event.at" class="text-sm text-muted-foreground">{{
                  formatVehicleDate(event, locale, detail.timeZone)
                }}</time>
              </li>
            </ol>
          </section>
        </TabsContent>
      </TabsRoot>
    </template>
  </main>
</template>
