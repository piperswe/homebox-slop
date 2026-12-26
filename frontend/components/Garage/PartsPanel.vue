<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import ComponentDetails from "~/components/Garage/ComponentDetails.vue";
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
  const { t } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const entries = ref<InstallationView[]>([]);
  const components = ref<ComponentView[]>([]);
  const cursor = ref<string | null>(null);
  const canWrite = ref(false);
  const error = ref("");
  const loading = ref(false);
  const today = ref("");
  const draft = ref<InstallationCommandInput>();
  const preview = ref<InstallationActionView>();
  const busy = ref(false);
  const query = ref("");
  const candidates = ref<EntitySummary[]>([]);
  const roles = ref<ServiceRole[]>([]);
  const heading = useId();
  const change = computed(() => draft.value?.changes?.[0]);
  const pickingPart = computed(() => change.value?.kind === FitAction.FitPart);
  const pickingHost = computed(() => change.value?.kind === FitAction.TransferPart);

  function stillCurrent(group: string, user: string, item: string) {
    return tenant.value === group && session.value === user && props.itemId === item && !readOnly.value;
  }

  async function load(next?: string | null, signal?: AbortSignal) {
    const [group, user, item] = [tenant.value, session.value, props.itemId];
    if (!group || !user || readOnly.value) return;
    loading.value = true;
    const [response, profiles] = await Promise.all([
      api.garage.installations(group, item, next, signal),
      next ? null : api.garage.components(group, item, undefined, signal),
    ]);
    if (signal?.aborted || !stillCurrent(group, user, item)) return;
    loading.value = false;
    if (response.error) {
      error.value = t("garage_parts.load_error");
      return;
    }
    entries.value = next ? [...entries.value, ...response.data.installations] : response.data.installations;
    cursor.value = response.data.nextCursor ?? null;
    if (profiles && !profiles.error) components.value = profiles.data.components;
  }

  watch(
    [tenant, session, () => props.itemId, readOnly],
    async ([group, user, item, offline], _, cleanup) => {
      entries.value = [];
      components.value = [];
      cursor.value = null;
      canWrite.value = false;
      draft.value = undefined;
      preview.value = undefined;
      error.value = "";
      loading.value = false;
      if (!group || !user || offline) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      const result = await garageRequest(
        api.garage.meters(group, item, undefined, controller.signal),
        controller.signal
      );
      if (result && !result.error && stillCurrent(group, user, item)) {
        canWrite.value = result.data.canWrite;
        today.value = result.data.today;
      }
      await garageRequest(load(null, controller.signal), controller.signal);
    },
    { immediate: true, flush: "sync" }
  );

  watch(
    [query, pickingPart, pickingHost],
    async ([text, part, host], _, cleanup) => {
      const [group, user, item] = [tenant.value, session.value, props.itemId];
      if (!group || !user || (!part && !host) || readOnly.value) return;
      let active = true;
      cleanup(() => {
        active = false;
      });
      const result = await api.items.getAll({ q: text, pageSize: 40, isLocation: false, live: 1 }, group);
      if (active && stillCurrent(group, user, item) && !result.error) {
        candidates.value = result.data.items.filter(
          row => row.quantity === 1 && !row.archived && row.id !== (part ? item : change.value?.partId)
        );
      }
    },
    { immediate: true }
  );

  watch(
    () => change.value?.hostId,
    async (host, _, cleanup) => {
      roles.value = [];
      const [group, user, item] = [tenant.value, session.value, props.itemId];
      if (!group || !user || !host || readOnly.value) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      const result = await garageRequest(api.garage.equipmentRoles(group, host, controller.signal), controller.signal);
      if (result && stillCurrent(group, user, item) && !result.error)
        roles.value = result.data.filter(role => !role.retired);
    }
  );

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
    draft.value = {
      requestKey: crypto.randomUUID(),
      reason: "",
      changes: [
        {
          kind,
          partId: row?.partId ?? "",
          hostId: kind === FitAction.FitPart ? props.itemId : undefined,
          installationId: row?.id,
          expectedRevision: row?.revision ?? 0,
          at: { date: today.value, order: 1 },
          fitReadings: [],
          removalReadings: [],
          observed: false,
        },
      ],
    };
  }

  function undo(actionId: string) {
    draft.value = { requestKey: crypto.randomUUID(), undoOfId: actionId, reason: "", changes: [] };
  }

  async function submit(predict: boolean) {
    const [group, user, item, input] = [tenant.value, session.value, props.itemId, draft.value];
    if (!group || !user || !input || !canWrite.value || busy.value || !stillCurrent(group, user, item)) return;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.garage.changeInstallations(group, input, predict);
      if (!stillCurrent(group, user, item) || input !== draft.value) return;
      if (result.error) {
        error.value = t("garage_parts.save_error");
      } else if (predict) {
        preview.value = result.data;
      } else {
        draft.value = undefined;
        await load();
      }
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <section
    v-if="showEmpty || entries.length || components.length"
    :aria-labelledby="heading"
    class="space-y-3 rounded-lg border bg-card p-4 sm:p-5"
  >
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 :id="heading" class="text-lg font-semibold">{{ t("garage_parts.title") }}</h2>
      <Button v-if="canWrite && !draft" type="button" variant="outline" @click="edit(FitAction.FitPart)">{{
        t("garage_parts.fit_existing")
      }}</Button>
    </div>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <p v-if="loading" role="status" class="text-sm text-muted-foreground">{{ t("service_log.loading") }}</p>
    <p v-else-if="!entries.length" class="text-sm text-muted-foreground">{{ t("garage_parts.empty") }}</p>
    <ul v-else class="divide-y">
      <li v-for="row in entries" :key="row.id" class="flex flex-wrap justify-between gap-2 py-3">
        <div class="space-y-1">
          <NuxtLink
            :to="baseRoute(`/item/${row.hostId === itemId ? row.partId : row.hostId}`)"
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
            <Button v-if="row.actionId" type="button" size="sm" variant="ghost" @click="undo(row.actionId)">{{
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
        <NuxtLink :to="baseRoute(`/item/${part.partId}`)" class="font-medium underline">{{ part.name }}</NuxtLink>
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
          <label v-if="pickingPart || pickingHost" class="grid gap-1 sm:col-span-2"
            >{{ t("garage_parts.find_inventory") }}<input v-model="query" class="rounded-md border bg-background p-2"
          /></label>
          <label v-if="pickingPart" class="grid gap-1"
            >{{ t("garage_parts.part") }}
            <select v-model="change.partId" class="rounded-md border bg-background p-2" required>
              <option value="">{{ t("service_log.choose") }}</option>
              <option v-for="item in candidates" :key="item.id" :value="item.id">{{ item.name }}</option>
            </select>
          </label>
          <label v-if="pickingHost" class="grid gap-1"
            >{{ t("garage_parts.host") }}
            <select
              v-model="change.hostId"
              class="rounded-md border bg-background p-2"
              required
              @change="change.roleId = undefined"
            >
              <option value="">{{ t("service_log.choose") }}</option>
              <option v-for="item in candidates" :key="item.id" :value="item.id">{{ item.name }}</option>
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
          <label v-if="pickingPart" class="flex items-center gap-2"
            ><input v-model="change.observed" type="checkbox" />{{ t("garage_parts.observed") }}</label
          >
        </template>
        <label v-else class="grid gap-1 sm:col-span-2"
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
      :can-write="canWrite"
      :mounted-history="entries.some(row => row.partId === itemId && !row.voided)"
      @saved="load()"
    />
  </section>
</template>
