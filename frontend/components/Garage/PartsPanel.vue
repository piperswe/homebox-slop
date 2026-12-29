<script setup lang="ts">
  import { refreshGaragePages } from "~/lib/garage-refresh-pages";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import ComponentDetails from "~/components/Garage/ComponentDetails.vue";
  import FitmentReadings from "~/components/Garage/FitmentReadings.vue";
  import InstallationScheduleImpactList from "~/components/Garage/InstallationScheduleImpactList.vue";
  import {
    GarageInstallationActionKind as FitAction,
    type ComponentView,
    type EntitySummary,
    type InstallationActionView,
    type InstallationCommandInput,
    type InstallationView,
    type ServiceRole,
  } from "~/lib/api/types/data-contracts";
  import { baseRoute } from "~/lib/api/base";

  const props = defineProps<{ itemId: string; showEmpty?: boolean }>();
  const emit = defineEmits<{ changed: [itemId: string] }>();
  const { t } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const readMeters = useDetailMeters();
  const entries = ref<InstallationView[]>([]);
  const components = ref<ComponentView[]>([]);
  const componentProfilesLoaded = ref(false);
  const cursor = ref<string | null>(null);
  const canWrite = ref(false);
  const error = ref("");
  const listError = ref(false);
  const profilesError = ref(false);
  const failedRead = ref<{ cursor?: string | null; preserve: boolean }>();
  const listReady = ref(false);
  const loading = ref(false);
  const today = ref("");
  const draft = ref<InstallationCommandInput>();
  const original = ref<InstallationView>();
  const preview = ref<InstallationActionView>();
  const busy = ref(false);
  const query = ref("");
  const candidates = ref<EntitySummary[]>([]);
  const roles = ref<ServiceRole[]>([]);
  const selected = shallowReactive(new Map<string, Pick<EntitySummary, "id" | "name">>());
  const inventoryOptions = computed(() => {
    const options = new Map(candidates.value.map(row => [row.id, row]));
    return [...options.values(), ...Array.from(selected.values()).filter(row => !options.has(row.id))];
  });
  const heading = useId();
  const change = computed(() => draft.value?.changes?.[0]);
  const pickingPart = computed(() => change.value?.kind === FitAction.FitPart);
  const pickingHost = computed(() => change.value?.kind === FitAction.TransferPart);
  const correcting = computed(() => change.value?.kind === FitAction.CorrectFit);
  const fitting = computed(() => pickingPart.value || pickingHost.value || correcting.value);

  function stillCurrent(group: string, user: string, item: string) {
    return tenant.value === group && session.value === user && props.itemId === item && !readOnly.value;
  }

  async function loadComponentProfiles(group: string, user: string, item: string, signal?: AbortSignal) {
    const results: ComponentView[] = [];
    let next: string | null | undefined;
    do {
      const result = await api.garage.components(group, item, next, signal);
      if (signal?.aborted || !stillCurrent(group, user, item)) return;
      if (result.error || result.fromCache) {
        profilesError.value = true;
        return;
      }
      results.push(...result.data.components);
      next = result.data.nextCursor;
    } while (next);
    components.value = results;
    componentProfilesLoaded.value = true;
  }

  let listRequest: AbortController | undefined;
  let submitRequest: AbortController | undefined;
  let deferredRefresh = false;

  async function load(next?: string | null, preserve = false) {
    listRequest?.abort();
    const request = new AbortController();
    listRequest = request;
    const [group, user, item] = [tenant.value, session.value, props.itemId];
    if (!group || !user || readOnly.value) return;
    const { signal } = request;
    const current = () => !signal.aborted && stillCurrent(group, user, item);
    const readPage = async (cursor?: string | null) => {
      const result = await api.garage.installations(group, item, cursor, signal);
      if (!current() || result.error || result.fromCache) return;
      return result.data;
    };
    loading.value = true;
    listError.value = false;
    failedRead.value = undefined;
    if (!next) profilesError.value = false;
    const failPage = () => {
      listError.value = true;
      failedRead.value = { cursor: next, preserve };
    };
    try {
      const [page] = await Promise.all([
        preserve && !next
          ? refreshGaragePages(
              readPage,
              result => result.nextCursor,
              result => result.installations.length,
              (previous, result) => ({
                ...result,
                installations: [...previous.installations, ...result.installations],
              }),
              entries.value.length
            )
          : readPage(next),
        next
          ? null
          : loadComponentProfiles(group, user, item, signal).catch(() => {
              if (current()) profilesError.value = true;
            }),
      ]);
      if (!current()) return;
      if (!page) {
        failPage();
        return;
      }
      listReady.value = true;
      entries.value = next ? [...entries.value, ...page.installations] : page.installations;
      cursor.value = page.nextCursor ?? null;
    } catch {
      if (current()) failPage();
    } finally {
      if (listRequest === request) loading.value = false;
    }
  }

  watch(
    [tenant, session, () => props.itemId, readOnly],
    async ([group, user, item, offline], _, cleanup) => {
      listRequest?.abort();
      submitRequest?.abort();
      busy.value = false;
      deferredRefresh = false;
      entries.value = [];
      components.value = [];
      componentProfilesLoaded.value = false;
      cursor.value = null;
      canWrite.value = false;
      draft.value = undefined;
      preview.value = undefined;
      error.value = "";
      listError.value = false;
      profilesError.value = false;
      failedRead.value = undefined;
      listReady.value = false;
      loading.value = false;
      candidates.value = [];
      selected.clear();
      today.value = "";
      if (!group || !user || offline) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      try {
        const result = await readMeters(group, item, undefined, controller.signal);
        if (!controller.signal.aborted && !result.error && !result.fromCache && stillCurrent(group, user, item)) {
          canWrite.value = result.data.canWrite;
          today.value = result.data.today;
        }
      } catch {
        if (!controller.signal.aborted && stillCurrent(group, user, item)) canWrite.value = false;
      } finally {
        if (!controller.signal.aborted && stillCurrent(group, user, item)) await load();
      }
    },
    { immediate: true, flush: "sync" }
  );

  async function refreshSnapshots() {
    if (draft.value || busy.value) {
      deferredRefresh = true;
      return;
    }
    deferredRefresh = false;
    await load(undefined, true);
  }
  watch([draft, busy], () => {
    if (deferredRefresh && !draft.value && !busy.value) void refreshSnapshots();
  });
  onScopeDispose(() => {
    listRequest?.abort();
    submitRequest?.abort();
  });
  onPageRefresh(async () => {
    await refreshSnapshots();
    if (listError.value || profilesError.value) throw new Error(t("garage_parts.load_error"));
  });

  watch(
    [query, fitting, tenant, session, () => props.itemId, readOnly, () => draft.value?.requestKey],
    async ([text, activeForm, group, user, item, offline, requestKey], _, cleanup) => {
      candidates.value = [];
      if (!group || !user || !activeForm || offline) return;
      const request = new AbortController();
      cleanup(() => request.abort());
      try {
        const result = await api.items.getAll(
          { q: text, pageSize: 40, isLocation: false, live: 1 },
          group,
          request.signal
        );
        if (
          !request.signal.aborted &&
          requestKey === draft.value?.requestKey &&
          text === query.value &&
          stillCurrent(group, user, item) &&
          !result.error &&
          !result.fromCache
        ) {
          candidates.value = result.data.items.filter(row => row.quantity === 1 && !row.archived);
        }
      } catch {
        // Keep selected rows visible when this search cannot be completed.
      }
    },
    { immediate: true }
  );

  watch(
    [() => change.value?.hostId, () => draft.value?.requestKey, tenant, session, () => props.itemId, readOnly],
    async ([host, requestKey, group, user, item, offline], _, cleanup) => {
      roles.value = [];
      if (!group || !user || !host || offline) return;
      const request = new AbortController();
      cleanup(() => request.abort());
      try {
        const result = await api.garage.equipmentRoles(group, host, request.signal);
        if (
          !request.signal.aborted &&
          requestKey === draft.value?.requestKey &&
          host === change.value?.hostId &&
          stillCurrent(group, user, item) &&
          !result.error &&
          !result.fromCache
        ) {
          roles.value = result.data.filter(
            role => !role.retired || (correcting.value && role.id === original.value?.roleId)
          );
        }
      } catch {
        // An unavailable directory provides no selectable roles.
      }
    }
  );

  function retainSelection(id?: string | null) {
    const row = candidates.value.find(row => row.id === id);
    if (row) selected.set(row.id, { id: row.id, name: row.name });
  }

  function changeTarget(kind: "part" | "host") {
    const input = change.value;
    if (!input) return;
    retainSelection(input.partId);
    retainSelection(input.hostId);
    if (input.adapterId === input.partId || input.adapterId === input.hostId) input.adapterId = undefined;
    if (kind === "host") {
      input.roleId = undefined;
      input.fitReadings = [];
    }
  }

  watch(
    draft,
    () => {
      preview.value = undefined;
    },
    { deep: true, flush: "sync" }
  );

  function edit(kind: FitAction, row?: InstallationView) {
    query.value = "";
    error.value = "";
    selected.clear();
    original.value = row;
    const correction = kind === FitAction.CorrectFit && row;
    draft.value = {
      requestKey: crypto.randomUUID(),
      reason: "",
      changes: [
        {
          kind,
          partId: row?.partId ?? "",
          hostId: kind === FitAction.FitPart ? props.itemId : correction ? row.hostId : undefined,
          installationId: row?.id,
          expectedRevision: row?.revision ?? 0,
          at: correction ? { ...row.start } : { date: today.value, order: 1 },
          end: correction && row.end ? { ...row.end } : undefined,
          roleId: correction ? row.roleId : undefined,
          adapterId: correction ? row.adapterId : undefined,
          fitLineId: correction ? row.fitLineId : undefined,
          removalLineId: correction ? row.removeLineId : undefined,
          fitReadings: correction ? [...row.startReadings] : [],
          removalReadings: correction ? [...row.endReadings] : [],
          observed: correction ? row.observed : false,
        },
      ],
    };
  }

  function undo(actionId: string) {
    draft.value = { requestKey: crypto.randomUUID(), undoOfId: actionId, reason: "", changes: [] };
  }

  function setEnd(enabled: boolean) {
    if (!change.value) return;
    change.value.end = enabled ? { date: today.value, order: 1 } : undefined;
    if (!enabled) change.value.removalReadings = [];
  }

  async function submit(predict: boolean) {
    const [group, user, item, input] = [tenant.value, session.value, props.itemId, draft.value];
    if (!group || !user || !input || !canWrite.value || busy.value || !stillCurrent(group, user, item)) return;
    const request = new AbortController();
    submitRequest = request;
    const current = () => !request.signal.aborted && stillCurrent(group, user, item) && input === draft.value;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.garage.changeInstallations(group, input, predict, request.signal);
      if (!current()) return;
      if (result.error || result.fromCache) {
        error.value = t("garage_parts.save_error");
      } else if (predict) {
        preview.value = result.data;
      } else {
        draft.value = undefined;
        emit("changed", item);
        await load(undefined, true);
      }
    } catch {
      if (current()) error.value = t("garage_parts.save_error");
    } finally {
      if (submitRequest === request) {
        submitRequest = undefined;
        busy.value = false;
      }
    }
  }
  const panelVisible = computed(
    () =>
      props.showEmpty ||
      listError.value ||
      profilesError.value ||
      entries.value.length > 0 ||
      components.value.length > 0
  );
  defineExpose({ panelVisible, refreshSnapshots });
</script>

<template>
  <section v-if="panelVisible" :aria-labelledby="heading" class="space-y-3 rounded-lg border bg-card p-4 sm:p-5">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 :id="heading" class="text-lg font-semibold">{{ t("garage_parts.title") }}</h2>
      <Button v-if="canWrite && !draft" type="button" variant="outline" @click="edit(FitAction.FitPart)">{{
        t("garage_parts.fit_existing")
      }}</Button>
    </div>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <div v-if="listError || profilesError" class="flex items-center gap-2">
      <p role="alert" class="text-sm text-destructive">{{ t("garage_parts.load_error") }}</p>
      <Button
        type="button"
        variant="outline"
        :disabled="loading"
        @click="load(failedRead?.cursor, failedRead?.preserve ?? true)"
        >{{ t("global.retry") }}</Button
      >
    </div>
    <p v-if="loading" role="status" class="text-sm text-muted-foreground">{{ t("service_log.loading") }}</p>
    <p v-if="!loading && listReady && !entries.length" class="text-sm text-muted-foreground">
      {{ t("garage_parts.empty") }}
    </p>
    <ul v-if="entries.length" class="divide-y">
      <li v-for="row in entries" :key="row.id" class="flex flex-wrap justify-between gap-2 py-3">
        <div class="space-y-1">
          <NuxtLink
            :to="baseRoute(`/item/${row.hostId === itemId ? row.partId : row.hostId}?tab=equipment`)"
            class="font-medium underline"
            >{{ row.hostId === itemId ? row.partName : row.hostName }}</NuxtLink
          >
          <p class="text-sm text-muted-foreground">
            {{ row.roleName }} {{ row.observed ? t("garage_parts.first_seen") : "" }} {{ row.start.date
            }}{{ row.end ? ` – ${row.end.date}` : "" }}
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2 text-sm">
          <span>{{
            t(row.voided ? "garage_parts.undone" : row.end ? "garage_parts.removed" : "garage_parts.mounted")
          }}</span>
          <template v-if="canWrite && !row.voided && !draft">
            <Button
              v-if="!row.end"
              type="button"
              size="sm"
              variant="outline"
              @click="edit(FitAction.RemovePart, row)"
              >{{ t("garage_parts.remove_part") }}</Button
            >
            <Button
              v-if="!row.end"
              type="button"
              size="sm"
              variant="outline"
              @click="edit(FitAction.TransferPart, row)"
              >{{ t("garage_parts.transfer_part") }}</Button
            >
            <Button type="button" size="sm" variant="ghost" @click="edit(FitAction.CorrectFit, row)">{{
              t("garage_parts.correct_fitment")
            }}</Button>
            <Button v-if="row.undoActionId" type="button" size="sm" variant="ghost" @click="undo(row.undoActionId)">{{
              t("garage_parts.undo")
            }}</Button>
          </template>
        </div>
      </li>
    </ul>
    <Button v-if="cursor" type="button" variant="outline" :disabled="loading" @click="load(cursor)">{{
      t("garage_parts.later")
    }}</Button>
    <ul v-if="components.some(part => part.partId !== itemId)" class="divide-y">
      <li
        v-for="part in components.filter(row => row.partId !== itemId)"
        :key="part.partId"
        class="flex flex-wrap items-center justify-between gap-2 py-2 text-sm"
      >
        <NuxtLink :to="baseRoute(`/item/${part.partId}?tab=equipment`)" class="font-medium underline">{{
          part.name
        }}</NuxtLink>
        <div class="flex flex-wrap gap-2">
          <span>{{ t(`garage_parts.kind_${part.kind}`) }} · {{ t(`garage_parts.origin_${part.origin}`) }}</span>
          <span>{{ t(part.currentHostId ? "garage_parts.mounted" : "garage_parts.spare") }}</span>
          <NuxtLink v-if="part.location" :to="baseRoute(`/location/${part.location.id}`)" class="underline">{{
            part.location.name
          }}</NuxtLink>
        </div>
      </li>
    </ul>
    <form v-if="draft" class="grid gap-3 rounded border p-3" @submit.prevent="submit(!preview)">
      <fieldset :disabled="busy" class="grid gap-3 sm:grid-cols-2">
        <template v-if="change">
          <label v-if="fitting" class="grid gap-1 sm:col-span-2"
            >{{ t("garage_parts.find_inventory") }}<input v-model="query" class="rounded-md border bg-background p-2"
          /></label>
          <label v-if="pickingPart" class="grid gap-1"
            >{{ t("garage_parts.part") }}
            <select
              v-model="change.partId"
              class="rounded-md border bg-background p-2"
              required
              @change="changeTarget('part')"
            >
              <option value="">{{ t("service_log.choose") }}</option>
              <option
                v-for="item in inventoryOptions.filter(row => row.id !== change?.hostId)"
                :key="item.id"
                :value="item.id"
              >
                {{ item.name }}
              </option>
            </select>
          </label>
          <label v-if="pickingHost" class="grid gap-1"
            >{{ t("garage_parts.host") }}
            <select
              v-model="change.hostId"
              class="rounded-md border bg-background p-2"
              required
              @change="changeTarget('host')"
            >
              <option value="">{{ t("service_log.choose") }}</option>
              <option
                v-for="item in inventoryOptions.filter(row => row.id !== change?.partId)"
                :key="item.id"
                :value="item.id"
              >
                {{ item.name }}
              </option>
            </select>
          </label>
          <label v-if="fitting" class="grid gap-1">
            {{ t("garage_parts.adapter") }}
            <select
              v-model="change.adapterId"
              class="rounded-md border bg-background p-2"
              @change="retainSelection(change.adapterId)"
            >
              <option :value="undefined">{{ t("service_log.choose") }}</option>
              <option
                v-if="change.adapterId && !inventoryOptions.some(row => row.id === change?.adapterId)"
                :value="change.adapterId"
              >
                {{ change.adapterId }}
              </option>
              <option
                v-for="item in inventoryOptions.filter(row => row.id !== change?.partId && row.id !== change?.hostId)"
                :key="item.id"
                :value="item.id"
              >
                {{ item.name }}
              </option>
            </select>
          </label>
          <label v-if="change.hostId && roles.length" class="grid gap-1"
            >{{ t("garage_parts.position") }}
            <select v-model="change.roleId" class="rounded-md border bg-background p-2">
              <option :value="undefined">{{ t("service_log.choose") }}</option>
              <option v-for="role in roles" :key="role.id" :value="role.id">{{ role.name }}</option>
            </select>
          </label>
          <label class="grid gap-1"
            >{{ t("garage_parts.at")
            }}<input
              v-model="change.at.date"
              type="date"
              class="rounded-md border bg-background p-2"
              :max="today"
              required
          /></label>
          <label class="grid gap-1"
            >{{ t("garage_parts.time")
            }}<input v-model="change.at.time" type="time" class="rounded-md border bg-background p-2"
          /></label>
          <label class="grid gap-1"
            >{{ t("garage_parts.event_order")
            }}<input
              v-model.number="change.at.order"
              type="number"
              min="1"
              max="1000000"
              class="rounded-md border bg-background p-2"
              required
          /></label>
          <label v-if="pickingPart || correcting" class="flex items-center gap-2"
            ><input v-model="change.observed" type="checkbox" />{{ t("garage_parts.observed") }}</label
          >
          <FitmentReadings
            v-if="tenant && change.hostId && change.fitReadings"
            v-model="change.fitReadings"
            :tenant="tenant"
            :host-id="change.hostId"
            :day="String(change.at.date)"
            :time="change.at.time"
            :label="t('garage_parts.fit_readings')"
          />
          <label v-if="correcting" class="flex items-center gap-2 sm:col-span-2">
            <input
              type="checkbox"
              :checked="!!change.end"
              :disabled="!!change.removalLineId"
              @change="setEnd(($event.target as HTMLInputElement).checked)"
            />{{ t("garage_parts.has_end") }}
          </label>
          <template v-if="change.end">
            <label class="grid gap-1"
              >{{ t("garage_parts.end_at")
              }}<input
                v-model="change.end.date"
                required
                type="date"
                class="rounded-md border bg-background p-2"
                :max="today"
            /></label>
            <label class="grid gap-1"
              >{{ t("garage_parts.end_time")
              }}<input v-model="change.end.time" type="time" class="rounded-md border bg-background p-2"
            /></label>
            <label class="grid gap-1"
              >{{ t("garage_parts.event_order")
              }}<input
                v-model.number="change.end.order"
                required
                type="number"
                min="1"
                max="1000000"
                class="rounded-md border bg-background p-2"
            /></label>
          </template>
          <FitmentReadings
            v-if="tenant && original && change.removalReadings && (!correcting || change.end)"
            v-model="change.removalReadings"
            :tenant="tenant"
            :host-id="original.hostId"
            :day="String(change.end?.date ?? change.at.date)"
            :time="(change.end ?? change.at).time"
            :label="t('garage_parts.remove_readings')"
          />
        </template>
        <label v-if="!change || correcting" class="grid gap-1 sm:col-span-2"
          >{{ t("garage_parts.reason")
          }}<input v-model="draft.reason" class="rounded-md border bg-background p-2" maxlength="1000" required
        /></label>
      </fieldset>
      <div v-if="preview" role="status" class="rounded bg-muted p-3 text-sm">
        <p>{{ t("garage_parts.preview_ready") }}</p>
        <ul class="list-inside list-disc">
          <li v-for="row in preview.changes" :key="row.id">
            {{ row.partName }} · {{ row.hostName }} ·
            {{ t(row.voided ? "garage_parts.undone" : row.end ? "garage_parts.removed" : "garage_parts.mounted") }}
          </li>
        </ul>
        <InstallationScheduleImpactList :impact="preview.scheduleImpact" />
      </div>
      <div class="flex gap-2">
        <Button type="submit" :disabled="busy">{{ t(preview ? "garage_parts.save" : "garage_parts.preview") }}</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="draft = undefined">{{
          t("global.cancel")
        }}</Button>
      </div>
    </form>
    <ComponentDetails
      v-if="tenant && session && !readOnly"
      :key="`${tenant}:${itemId}:${session}`"
      :tenant="tenant"
      :item-id="itemId"
      :component="components.find(part => part.partId === itemId)"
      :can-write="canWrite && componentProfilesLoaded"
      :mounted-history="entries.some(row => row.partId === itemId && !row.voided)"
      @saved="load()"
    />
  </section>
</template>
