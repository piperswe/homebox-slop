<script setup lang="ts">
  import { refreshGaragePages } from "~/lib/garage-refresh-pages";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import WheelSpecForm from "~/components/Garage/WheelSpecForm.vue";
  import WheelFitmentForm from "~/components/Garage/WheelFitmentForm.vue";
  import WheelMeasurements from "~/components/Garage/WheelMeasurements.vue";
  import WheelDistance from "~/components/Garage/WheelDistance.vue";
  import {
    GarageInstallationActionKind as Change,
    type GarageWheelLayout,
    type InstallationView,
    type TireSetsPage,
    type TireSetView,
    type WheelFitmentChange,
    type WheelItemView,
    type WheelPositionItemView,
    type WheelPositionView,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    itemId: string;
    vehicleKind?: string;
    distanceUnit?: string;
    canRegister?: boolean;
    layouts?: GarageWheelLayout[];
  }>();
  const emit = defineEmits<{ changed: [itemId: string] }>();
  const { t } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const page = ref<TireSetsPage>();
  const physical = ref<WheelItemView | null>();
  const loadedLayouts = ref<GarageWheelLayout[]>([]);
  const error = ref("");
  const initialLoading = ref(false);
  const loadingMore = ref(false);
  const selected = ref("");
  const editing = ref(false);
  const measuring = ref(false);
  const fitting = ref<{
    initial?: WheelFitmentChange[];
    rotate?: boolean;
    externalSource?: boolean;
    movingKind?: string;
    originalSlot?: { hostId: string; position: string };
  }>();
  const formRevision = ref(0);
  const distanceRevision = ref(0);
  const heading = useId();
  const tableId = useId();
  const availableLayouts = computed(() => props.layouts ?? loadedLayouts.value);
  const unit = computed(() => (props.distanceUnit === "mi" ? "mi" : "km"));
  const displayedSets = computed(() => {
    const mounted = page.value?.mountedSets ?? [];
    const mountedIDs = new Set(mounted.map(set => set.itemId));
    return [...mounted, ...(page.value?.tireSets.filter(set => !mountedIDs.has(set.itemId)) ?? [])];
  });
  const measurementPositions = computed(
    () => page.value?.positions.map(row => row.position).filter(position => position !== "mounted") ?? []
  );
  const isVisible = computed(
    () =>
      !!props.vehicleKind ||
      !!physical.value ||
      (!!props.canRegister &&
        (readOnly.value || initialLoading.value || !!error.value || (!!page.value?.canWrite && !page.value.layout)))
  );
  let controller: AbortController | undefined;

  function current(group: string, user: string, item: string) {
    return group === tenant.value && user === session.value && item === props.itemId && !readOnly.value;
  }

  async function load(appending = false, preserve = false) {
    if (appending && (initialLoading.value || loadingMore.value || !page.value?.nextCursor)) return;
    controller?.abort();
    const control = new AbortController();
    controller = control;
    const [group, user, item] = [tenant.value, session.value, props.itemId];
    if (!group || !user || readOnly.value) return;
    error.value = "";
    if (appending) loadingMore.value = true;
    else {
      initialLoading.value = true;
      distanceRevision.value++;
    }
    const readPage = async (cursor?: string | null) => {
      const result = await api.garage.tireSets(group, item, cursor, control.signal);
      if (
        control.signal.aborted ||
        !current(group, user, item) ||
        result.error ||
        result.fromCache ||
        result.data.groupId !== group
      )
        return;
      return result.data;
    };
    const depth = page.value?.tireSets.length ?? 0;
    try {
      const [data, spec, definitions] =
        (await garageRequest(
          Promise.all([
            preserve && !appending
              ? refreshGaragePages(
                  readPage,
                  result => result.nextCursor,
                  result => result.tireSets.length,
                  (previous, next) => ({ ...next, tireSets: [...previous.tireSets, ...next.tireSets] }),
                  depth
                )
              : readPage(appending ? page.value?.nextCursor : undefined),
            !appending && !props.vehicleKind ? api.garage.wheelItem(group, item, control.signal) : null,
            !appending && !props.layouts ? api.garage.definitions(group, control.signal) : null,
          ]),
          control.signal
        )) ?? [];
      if (control.signal.aborted || !current(group, user, item)) return;
      if (!data || spec?.error || definitions?.error) {
        error.value = t("garage_wheels.load_error");
        return;
      }
      page.value = appending && page.value ? { ...data, tireSets: [...page.value.tireSets, ...data.tireSets] } : data;
      if (spec) physical.value = spec.data;
      if (definitions) loadedLayouts.value = definitions.data.options.wheelLayouts;
      if (!page.value.positions.some(row => row.position === selected.value))
        selected.value = page.value.positions[0]?.position ?? "";
      return true;
    } catch {
      if (!control.signal.aborted && current(group, user, item)) error.value = t("garage_wheels.load_error");
    } finally {
      if (controller === control) {
        initialLoading.value = false;
        loadingMore.value = false;
      }
    }
  }

  let pendingRefresh = false;
  async function refreshSnapshots() {
    if (editing.value || fitting.value || measuring.value) {
      pendingRefresh = true;
      return;
    }
    pendingRefresh = false;
    if (readOnly.value || !tenant.value || !session.value) return false;
    return await load(false, true);
  }

  watch(
    [tenant, session, readOnly, () => props.itemId],
    () => {
      pendingRefresh = false;
      page.value = undefined;
      physical.value = undefined;
      error.value = "";
      selected.value = "";
      editing.value = false;
      measuring.value = false;
      fitting.value = undefined;
      initialLoading.value = false;
      loadingMore.value = false;
      void load();
    },
    { immediate: true, flush: "sync" }
  );
  onScopeDispose(() => controller?.abort());
  watch([editing, fitting, measuring], () => {
    if (pendingRefresh && !editing.value && !fitting.value && !measuring.value) void refreshSnapshots();
  });
  onPageRefresh(async () => {
    const refreshed = await refreshSnapshots();
    if (refreshed !== true) throw new Error(error.value || t("garage_wheels.load_error"));
  });

  function begin(input: typeof fitting.value) {
    if (editing.value || fitting.value || measuring.value) return;
    fitting.value = input;
    formRevision.value++;
  }

  function change(
    kind: Change,
    mount?: InstallationView,
    part?: string,
    hostId?: string,
    position = ""
  ): WheelFitmentChange {
    return {
      kind,
      partId: part ?? mount?.partId ?? "",
      hostId,
      position,
      installationId: mount?.id,
      expectedRevision: mount?.revision ?? 0,
      observed: false,
      at: { date: page.value?.today ?? "", order: 1 },
    };
  }

  function changeover(set: TireSetView) {
    const removals = new Map<string, WheelFitmentChange>();
    for (const other of page.value?.mountedSets ?? []) {
      const mount = other.mount;
      if (
        mount?.hostId === props.itemId &&
        other.itemId !== set.itemId &&
        other.positions.some(position => set.positions.includes(position))
      ) {
        removals.set(mount.id, change(Change.RemovePart, mount));
      }
    }
    for (const corner of page.value?.positions ?? []) {
      if (!set.positions.includes(corner.position)) continue;
      for (const mount of corner.mounted) {
        if (mount.hostId === props.itemId && (mount.kind === "wheel" || mount.kind === "tire")) {
          removals.set(mount.id, change(Change.RemovePart, mount));
        }
      }
    }
    const incoming = change(
      set.mount ? Change.TransferPart : Change.FitPart,
      set.mount ?? undefined,
      set.itemId,
      props.itemId
    );
    begin({
      initial: [...removals.values(), incoming],
      externalSource: !!set.mount,
    });
  }

  function beginPositionChange(part: WheelPositionItemView, corner: WheelPositionView, kind: Change) {
    const direct = part.hostId === props.itemId || part.hostId === corner.setId;
    begin({
      initial: [change(kind, part)],
      movingKind: part.kind,
      originalSlot: { hostId: part.hostId, position: direct ? corner.position : "mounted" },
    });
  }

  const rotation = computed(() => {
    if (props.vehicleKind !== "automobile" || page.value?.layout !== "four" || page.value.positions.length !== 4)
      return;
    const sets = page.value.mountedSets;
    if (sets.some(set => set.rearSize && set.rearSize.toLowerCase() !== set.size.toLowerCase())) return;
    const mounts = page.value.positions.map(row => ({
      position: row.position,
      mount: row.mounted.find(item => item.kind === "wheel") ?? row.mounted.find(item => item.kind === "tire"),
      size:
        row.mounted.find(item => item.kind === "tire")?.size || row.mounted.find(item => item.kind === "wheel")?.size,
    }));
    const first = mounts[0];
    if (
      !first?.mount ||
      !first.size ||
      mounts.some(
        row => row.mount?.hostId !== first.mount?.hostId || row.size?.toLowerCase() !== first.size?.toLowerCase()
      )
    )
      return;
    return mounts.map(row =>
      change(
        Change.TransferPart,
        row.mount,
        undefined,
        row.mount?.hostId,
        row.position.startsWith("front_")
          ? row.position.replace("front_", "rear_")
          : row.position.replace("rear_", "front_")
      )
    );
  });

  async function saved() {
    fitting.value = undefined;
    editing.value = false;
    emit("changed", props.itemId);
    await load();
  }
  defineExpose({ panelVisible: isVisible, loading: initialLoading, refreshSnapshots });
</script>

<template>
  <section v-if="isVisible" :aria-labelledby="heading" class="space-y-4 rounded-lg border bg-card p-4 sm:p-5">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 :id="heading" class="text-lg font-semibold">{{ t("garage_wheels.title") }}</h2>
      <div v-if="page?.canWrite && !fitting && !editing && !measuring" class="flex flex-wrap gap-2">
        <Button v-if="!vehicleKind" variant="outline" @click="editing = true">{{
          t(physical ? "garage_wheels.edit_specs" : "garage_wheels.register")
        }}</Button>
        <Button
          v-if="page.positions.length || (physical && ['wheel', 'tire'].includes(physical.kind))"
          variant="outline"
          @click="begin({})"
          >{{ t("garage_wheels.mount") }}</Button
        >
        <Button v-if="rotation" variant="outline" @click="begin({ initial: rotation, rotate: true })">{{
          t("garage_wheels.rotate")
        }}</Button>
      </div>
    </div>
    <p v-if="readOnly" role="status">{{ t("garage.offline") }}</p>
    <p v-else-if="initialLoading && !page" role="status">{{ t("global.loading") }}</p>
    <div v-if="error" class="space-y-2">
      <p role="alert" class="text-destructive">{{ error }}</p>
      <Button variant="outline" @click="load()">{{ t("garage.retry") }}</Button>
    </div>
    <template v-if="page && tenant && !readOnly">
      <WheelSpecForm
        v-if="editing"
        :tenant="tenant"
        :item-id="itemId"
        :item="physical"
        :layouts="availableLayouts"
        :default-layout="page.layout"
        :today="page.today"
        :distance-unit="unit"
        @saved="saved"
        @cancel="editing = false"
      />
      <WheelFitmentForm
        v-if="fitting"
        :key="formRevision"
        :tenant="tenant"
        :host-id="itemId"
        :today="page.today"
        :distance-unit="unit"
        :layout="page.layout"
        :layouts="availableLayouts"
        :positions="page.positions"
        :selected="selected"
        :physical-host="physical"
        :initial="fitting.initial"
        :rotate="fitting.rotate"
        :external-source="fitting.externalSource"
        :moving-kind="fitting.movingKind"
        :original-slot="fitting.originalSlot"
        @saved="saved"
        @cancel="fitting = undefined"
      />
      <div v-if="physical && !editing && !measuring" class="space-y-2 rounded border p-3 text-sm">
        <p class="font-medium">
          {{ t(`garage_wheels.kinds.${physical.kind}`) }}<span v-if="physical.size"> · {{ physical.size }}</span
          ><span v-if="physical.rearSize"> / {{ physical.rearSize }}</span>
        </p>
        <p v-if="physical.manufactureCode || physical.manufacturedOn">
          {{ t("garage_wheels.fields.manufactureCode") }} ·
          {{ [physical.manufactureCode, fmtDate(physical.manufacturedOn)].filter(Boolean).join(" · ") }}
        </p>
        <dl
          v-if="
            physical.loadRating ||
            physical.speedRating ||
            physical.breakInDistance ||
            physical.warrantyDistance ||
            physical.warrantyMonths ||
            physical.warrantyNotes
          "
          class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1"
        >
          <template
            v-for="field in [
              'loadRating',
              'speedRating',
              'breakInDistance',
              'warrantyDistance',
              'warrantyMonths',
              'warrantyNotes',
            ] as const"
            :key="field"
          >
            <dt v-if="physical[field]" class="font-medium">{{ t(`garage_wheels.fields.${field}`) }}</dt>
            <dd v-if="physical[field]" class="break-words">
              {{ physical[field] }} <span v-if="field === 'breakInDistance'">{{ physical.breakInUnit }}</span><span
                v-if="field === 'warrantyDistance'"
                >{{ physical.warrantyUnit }}</span
              >
            </dd>
          </template>
        </dl>
        <NuxtLink class="block underline" :to="`/item/${itemId}#garage-ownership`">{{
          t("garage.ownership.manage_warranties")
        }}</NuxtLink>
        <NuxtLink v-if="physical.storage" class="block underline" :to="`/location/${physical.storage.id}`">{{
          physical.storage.name
        }}</NuxtLink>
        <NuxtLink class="block underline" :to="`/item/${itemId}#purchase-details`">{{
          t("items.purchase_details")
        }}</NuxtLink>
        <WheelDistance
          v-if="physical.kind !== 'inner_tube'"
          :item-id="itemId"
          :unit="unit"
          :refresh-version="distanceRevision"
        />
      </div>
      <div v-if="page.positions.length" class="grid items-start gap-3 lg:grid-cols-[minmax(10rem,1fr)_minmax(0,2fr)]">
        <figure class="space-y-2 rounded-lg border bg-muted/40 p-3">
          <figcaption class="text-sm font-medium">{{ t("garage_wheels.diagram") }}</figcaption>
          <div class="grid grid-cols-2 gap-2">
            <Button
              v-for="row in page.positions"
              :key="row.position"
              :variant="selected === row.position ? 'default' : 'outline'"
              class="min-h-12 whitespace-normal p-2"
              :class="{ 'col-span-2': ['front', 'rear'].includes(row.position) }"
              :aria-pressed="selected === row.position"
              :aria-controls="tableId"
              :disabled="!!fitting || editing || measuring"
              @click="selected = row.position"
            >
              {{ t(`garage_wheels.position.${row.position}`) }}
            </Button>
          </div>
        </figure>
        <div class="min-w-0 overflow-x-auto">
          <table :id="tableId" class="w-full text-left text-sm">
            <caption class="sr-only">
              {{
                t("garage_wheels.positions")
              }}
            </caption>
            <thead>
              <tr class="border-b">
                <th scope="col" class="w-px whitespace-nowrap p-2">{{ t("garage_wheels.position_label") }}</th>
                <th scope="col" class="p-2">{{ t("garage_wheels.fitted") }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="row in page.positions"
                :key="row.position"
                class="border-b last:border-none"
                :class="{ 'bg-muted/50': selected === row.position }"
              >
                <th scope="row" class="whitespace-nowrap p-2 align-top font-medium">
                  {{ t(`garage_wheels.position.${row.position}`) }}
                </th>
                <td class="space-y-1 p-2">
                  <p v-if="!row.mounted.length" class="text-muted-foreground">
                    {{ t(row.setId ? "garage_wheels.untracked_in_set" : "garage_wheels.no_fitment") }}
                  </p>
                  <ul v-else class="space-y-1">
                    <li v-for="part in row.mounted" :key="part.id" class="space-y-1">
                      <NuxtLink :to="`/item/${part.partId}`" class="font-medium underline">{{
                        part.partName
                      }}</NuxtLink><span v-if="part.size"> · {{ part.size }}</span>
                      <WheelDistance
                        v-if="part.kind !== 'inner_tube'"
                        :item-id="part.partId"
                        :unit="unit"
                        :refresh-version="distanceRevision"
                      />
                      <div v-if="page.canWrite && !fitting && !editing && !measuring" class="flex flex-wrap gap-1">
                        <Button size="sm" variant="ghost" @click="beginPositionChange(part, row, Change.RemovePart)">{{
                          t("garage_wheels.dismount")
                        }}</Button>
                        <Button
                          v-if="!physical"
                          size="sm"
                          variant="ghost"
                          @click="beginPositionChange(part, row, Change.TransferPart)"
                          >{{ t("garage_wheels.transfer") }}</Button
                        >
                      </div>
                    </li>
                  </ul>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
      <section v-if="vehicleKind && page.layout !== 'none'" class="space-y-2">
        <h3 class="font-semibold">{{ t("garage_wheels.sets") }}</h3>
        <p v-if="!displayedSets.length" class="text-sm text-muted-foreground">{{ t("garage_wheels.no_sets") }}</p>
        <ul class="grid gap-2 sm:grid-cols-2">
          <li v-for="set in displayedSets" :key="set.itemId" class="space-y-1 rounded border p-3 text-sm">
            <NuxtLink :to="`/item/${set.itemId}`" class="font-medium underline">{{ set.name }}</NuxtLink>
            <p v-if="set.size || set.rearSize">{{ [set.size, set.rearSize].filter(Boolean).join(" / ") }}</p>
            <p v-if="set.mount">{{ t("garage_wheels.mounted_on", { name: set.mount.hostName }) }}</p>
            <p v-else-if="set.storage">
              <NuxtLink :to="`/location/${set.storage.id}`" class="underline">{{ set.storage.name }}</NuxtLink>
            </p>
            <p v-else class="text-muted-foreground">{{ t("garage_wheels.no_storage") }}</p>
            <WheelDistance :item-id="set.itemId" :unit="unit" :refresh-version="distanceRevision" />
            <div v-if="page.canWrite && !fitting && !editing && !measuring" class="flex flex-wrap gap-2">
              <template v-if="set.mount?.hostId === itemId">
                <Button
                  size="sm"
                  variant="outline"
                  @click="begin({ initial: [change(Change.RemovePart, set.mount)] })"
                  >{{ t("garage_wheels.dismount") }}</Button
                >
                <Button
                  size="sm"
                  variant="outline"
                  @click="begin({ initial: [change(Change.TransferPart, set.mount)], movingKind: set.kind })"
                  >{{ t("garage_wheels.transfer") }}</Button
                >
              </template>
              <Button
                v-else-if="set.layout === page.layout && set.lifecycle === 'active'"
                size="sm"
                variant="outline"
                @click="changeover(set)"
                >{{ t(set.mount ? "garage_wheels.transfer_here" : "garage_wheels.mount_or_swap") }}</Button
              >
            </div>
          </li>
        </ul>
        <Button
          v-if="page.nextCursor"
          variant="outline"
          :disabled="initialLoading || loadingMore"
          @click="load(true)"
          >{{ t("garage.load_more") }}</Button
        >
      </section>
      <WheelMeasurements
        v-if="page.positions.length || (physical && ['wheel', 'tire'].includes(physical.kind))"
        :item-id="itemId"
        :today="page.today"
        :positions="measurementPositions"
        :selected="selected"
        :can-write="page.canWrite"
        @changed="emit('changed', itemId)"
        @editing="measuring = $event"
      />
    </template>
  </section>
</template>
