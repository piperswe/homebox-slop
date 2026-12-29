<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import {
    GarageCompatibilityState as Fit,
    type CompatibilityInput,
    type CompatibilityView,
    type EntitySummary,
    type ServiceRole,
  } from "~/lib/api/types/data-contracts";
  import { baseRoute } from "~/lib/api/base";

  const props = defineProps<{ tenant: string; part: string; canWrite: boolean }>();
  const { t } = useI18n();
  const api = useUserApi();
  const { tenant: selectedTenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && props.tenant === selectedTenant.value && !readOnly.value
  );
  const evidence = ref<CompatibilityView[]>([]);
  const draft = ref<CompatibilityInput>();
  const editing = ref<string>();
  const cursor = ref<string | null>();
  const query = ref("");
  const error = ref("");
  const busy = ref(false);
  const opened = ref(false);
  const candidates = ref<EntitySummary[]>([]);
  const roles = ref<ServiceRole[]>([]);
  const hostNames = shallowRef<Record<string, string>>({});
  const selectedHost = ref<EntitySummary>();
  const listLoading = ref(false);
  const listFailed = ref(false);
  const roleLoading = ref(false);
  const roleFailed = ref(false);
  const rolesAttempt = ref(0);
  let listRequest: AbortController | undefined;
  let retryCursor: string | null | undefined;
  let mounted = true;
  onBeforeUnmount(() => {
    mounted = false;
    listRequest?.abort();
  });
  const matchesScope = (tenant: string, part: string) =>
    mounted && current.value && tenant === props.tenant && part === props.part;

  async function load(next?: string | null) {
    if (!current.value) return;
    listRequest?.abort();
    const request = new AbortController();
    listRequest = request;
    retryCursor = next;
    const { tenant, part } = props;
    const active = () => listRequest === request && !request.signal.aborted && matchesScope(tenant, part);
    listFailed.value = false;
    listLoading.value = true;
    try {
      const result = await api.garage.compatibility(tenant, part, next, request.signal);
      if (!active()) return;
      if (result.error) {
        listFailed.value = true;
        return;
      }
      evidence.value = next ? [...evidence.value, ...result.data.evidence] : result.data.evidence;
      cursor.value = result.data.nextCursor;
      const missing = [...new Set(result.data.evidence.map(row => row.hostId))].filter(id => !hostNames.value[id]);
      const names = await Promise.all(
        missing.map(async id => {
          try {
            const host = await api.items.getLive(id, tenant, request.signal);
            if (!host.error && host.data.id === id) return [id, host.data.name] as const;
          } catch {
            // The link and its neutral label remain usable.
          }
        })
      );
      if (active()) hostNames.value = { ...hostNames.value, ...Object.fromEntries(names.filter(name => name != null)) };
    } catch {
      if (active()) listFailed.value = true;
    } finally {
      if (listRequest === request) listLoading.value = false;
    }
  }

  watch(
    [opened, selectedTenant, session, readOnly, () => props.tenant, () => props.part],
    ([value], previous) => {
      if (
        previous &&
        (selectedTenant.value !== previous[1] ||
          session.value !== previous[2] ||
          readOnly.value !== previous[3] ||
          props.tenant !== previous[4] ||
          props.part !== previous[5])
      ) {
        listRequest?.abort();
        hostNames.value = {};
        evidence.value = [];
        cursor.value = undefined;
        draft.value = undefined;
        listFailed.value = false;
        error.value = "";
      }
      if (value) void load();
    },
    { flush: "sync" }
  );

  watch(
    [query, () => !!draft.value, selectedTenant, session, readOnly, () => props.part],
    async ([q, active], _, cleanup) => {
      if (!active || !current.value || editing.value) return;
      const { tenant, part } = props;
      let latest = true;
      cleanup(() => {
        latest = false;
      });
      try {
        const result = await api.items.getAll({ q, live: 1, isLocation: false, pageSize: 30 }, tenant);
        if (latest && matchesScope(tenant, part) && !result.error) {
          candidates.value = result.data.items.filter(item => item.id !== part && item.quantity === 1);
        }
      } catch {
        if (latest && matchesScope(tenant, part)) candidates.value = [];
      }
    }
  );

  const visibleCandidates = computed(() => {
    const host = selectedHost.value;
    return host && !candidates.value.some(candidate => candidate.id === host.id)
      ? [host, ...candidates.value]
      : candidates.value;
  });
  function selectedHostChanged() {
    if (!draft.value) return;
    selectedHost.value = visibleCandidates.value.find(candidate => candidate.id === draft.value?.hostId);
    draft.value.roleId = "";
  }

  watch(
    [() => draft.value?.hostId, rolesAttempt],
    async ([id], _, cleanup) => {
      roles.value = [];
      roleFailed.value = false;
      roleLoading.value = false;
      if (!id || !current.value || editing.value) return;
      const { tenant, part } = props;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      const active = () => !controller.signal.aborted && matchesScope(tenant, part) && draft.value?.hostId === id;
      roleLoading.value = true;
      try {
        const result = await api.garage.equipmentRoles(tenant, id, controller.signal);
        if (!active()) return;
        if (result.error) roleFailed.value = true;
        else roles.value = result.data.filter(role => !role.retired);
      } catch {
        if (active()) roleFailed.value = true;
      } finally {
        if (active()) roleLoading.value = false;
      }
    },
    { flush: "sync" }
  );

  function edit(row?: CompatibilityView) {
    if (draft.value || busy.value || !current.value || !props.canWrite) return;
    selectedHost.value = undefined;
    candidates.value = [];
    query.value = "";
    editing.value = row?.id;
    error.value = "";
    const defaults = { hostId: "", roleId: "", state: Fit.FitUnknown, source: "owner", reference: "", constraints: "" };
    draft.value = {
      ...defaults,
      ...(row && {
        hostId: row.hostId,
        roleId: row.roleId,
        adapterId: row.adapterId,
        state: row.state,
        source: row.source,
        reference: row.reference,
        constraints: row.constraints,
      }),
      requestKey: crypto.randomUUID(),
      expectedRevision: row?.revision ?? 0,
    };
  }

  async function save() {
    if (!current.value || !props.canWrite || busy.value || !draft.value) return;
    const { tenant, part } = props;
    const form = draft.value;
    const active = () => matchesScope(tenant, part) && draft.value === form;
    if (!editing.value && (roleLoading.value || roleFailed.value || !roles.value.some(role => role.id === form.roleId)))
      return;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.garage.saveCompatibility(tenant, part, { ...form }, editing.value);
      if (!active()) return;
      if (result.error) error.value = t("garage_parts.save_error");
      else {
        draft.value = undefined;
        await load();
      }
    } catch {
      if (active()) error.value = t("garage_parts.save_error");
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <details class="space-y-2 rounded border p-3" @toggle="opened = ($event.target as HTMLDetailsElement).open">
    <summary class="cursor-pointer text-sm font-medium">{{ t("garage_parts.compatibility") }}</summary>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <p v-if="listFailed" role="alert" class="text-sm text-destructive">
      {{ t("garage_parts.load_error") }}
      <Button type="button" variant="ghost" size="sm" @click="load(retryCursor)">{{
        t("components.overview.retry")
      }}</Button>
    </p>
    <ul v-if="evidence.length" class="divide-y text-sm">
      <li v-for="row in evidence" :key="row.id" class="space-y-1 py-2">
        <p>{{ t(`garage_parts.fit_${row.state}`) }} · {{ t(`garage_parts.evidence_${row.source}`) }}</p>
        <NuxtLink :to="baseRoute(`/item/${row.hostId}`)" class="underline">{{
          hostNames[row.hostId] ?? t("garage_parts.host")
        }}</NuxtLink>
        <p v-if="row.reference || row.constraints">{{ row.reference }} {{ row.constraints }}</p>
        <Button
          v-if="canWrite"
          type="button"
          size="sm"
          variant="ghost"
          :disabled="!!draft || busy"
          @click="edit(row)"
          >{{ t("garage_parts.edit_evidence") }}</Button
        >
      </li>
    </ul>
    <div class="flex flex-wrap gap-2">
      <Button v-if="cursor" type="button" size="sm" variant="outline" :disabled="listLoading" @click="load(cursor)">{{
        t("garage_parts.later")
      }}</Button>
      <Button v-if="canWrite && !draft" type="button" size="sm" variant="outline" @click="edit()">{{
        t("garage_parts.add_evidence")
      }}</Button>
    </div>
    <form v-if="draft" class="grid gap-2" @submit.prevent="save">
      <fieldset :disabled="busy" class="grid gap-2 sm:grid-cols-2">
        <template v-if="!editing">
          <label class="grid gap-1 text-sm sm:col-span-2"
            >{{ t("garage_parts.find_inventory") }}<input v-model="query" class="rounded-md border bg-background p-2"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ t("garage_parts.host") }}
            <select
              v-model="draft.hostId"
              required
              class="rounded-md border bg-background p-2"
              @change="selectedHostChanged"
            >
              <option value="">{{ t("service_log.choose") }}</option>
              <option v-for="item in visibleCandidates" :key="item.id" :value="item.id">{{ item.name }}</option>
            </select>
          </label>
          <p v-if="roleFailed" role="alert" class="text-sm text-destructive sm:col-span-2">
            {{ t("garage_parts.load_error") }}
            <Button type="button" variant="ghost" size="sm" @click="rolesAttempt++">{{
              t("components.overview.retry")
            }}</Button>
          </p>
          <p v-else-if="draft.hostId && !roleLoading && !roles.length" role="status" class="text-sm sm:col-span-2">
            {{ t("garage_parts.no_host_roles") }}
          </p>
          <label class="grid gap-1 text-sm"
            >{{ t("garage_parts.position") }}
            <select
              v-model="draft.roleId"
              :disabled="roleLoading || roleFailed"
              required
              class="rounded-md border bg-background p-2"
            >
              <option value="">{{ t("service_log.choose") }}</option>
              <option v-for="role in roles" :key="role.id" :value="role.id">{{ role.name }}</option>
            </select>
          </label>
        </template>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.compatibility") }}
          <select v-model="draft.state" class="rounded-md border bg-background p-2">
            <option v-for="fit in Object.values(Fit)" :key="fit" :value="fit">
              {{ t(`garage_parts.fit_${fit}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.source") }}
          <select v-model="draft.source" class="rounded-md border bg-background p-2">
            <option value="owner">{{ t("garage_parts.evidence_owner") }}</option>
            <option value="published">{{ t("garage_parts.evidence_published") }}</option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.reference")
          }}<input
            v-model="draft.reference"
            :required="draft.source === 'published'"
            class="rounded-md border bg-background p-2"
            maxlength="1000"
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.constraints")
          }}<input
            v-model="draft.constraints"
            :required="draft.state === Fit.FitConditional && !draft.adapterId"
            class="rounded-md border bg-background p-2"
            maxlength="1000"
        /></label>
      </fieldset>
      <div class="flex gap-2">
        <Button type="submit" :disabled="busy">{{ t("global.save") }}</Button><Button
          type="button"
          variant="ghost"
          :disabled="busy"
          @click="
            draft = undefined;
            error = '';
          "
          >{{ t("global.cancel") }}</Button
        >
      </div>
    </form>
  </details>
</template>
