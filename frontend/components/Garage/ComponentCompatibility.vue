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

  async function load(next?: string | null) {
    if (!current.value) return;
    const result = await api.garage.compatibility(props.tenant, props.part, next);
    if (!current.value) return;
    if (result.error) error.value = t("garage_parts.load_error");
    else {
      evidence.value = next ? [...evidence.value, ...result.data.evidence] : result.data.evidence;
      cursor.value = result.data.nextCursor;
    }
  }

  watch(opened, value => {
    if (value) void load();
  });
  watch([query, () => !!draft.value], async ([q, active], _, cleanup) => {
    if (!active || !current.value) return;
    let latest = true;
    cleanup(() => {
      latest = false;
    });
    const result = await api.items.getAll({ q, live: 1, isLocation: false, pageSize: 30 }, props.tenant);
    if (latest && current.value && !result.error)
      candidates.value = result.data.items.filter(item => item.id !== props.part && item.quantity === 1);
  });
  watch(
    () => draft.value?.hostId,
    async (id, _, cleanup) => {
      roles.value = [];
      if (!id || !current.value || editing.value) return;
      const controller = new AbortController();
      cleanup(() => controller.abort());
      const result = await garageRequest(
        api.garage.equipmentRoles(props.tenant, id, controller.signal),
        controller.signal
      );
      if (result && current.value && !result.error) roles.value = result.data.filter(role => !role.retired);
    }
  );

  function edit(row?: CompatibilityView) {
    editing.value = row?.id;
    error.value = "";
    const defaults = { hostId: "", roleId: "", state: Fit.FitUnknown, source: "owner", reference: "", constraints: "" };
    draft.value = { ...defaults, ...row, requestKey: crypto.randomUUID(), expectedRevision: row?.revision ?? 0 };
  }

  async function save() {
    if (!current.value || !props.canWrite || busy.value || !draft.value) return;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.garage.saveCompatibility(props.tenant, props.part, draft.value, editing.value);
      if (!current.value) return;
      if (result.error) error.value = t("garage_parts.save_error");
      else {
        draft.value = undefined;
        await load();
      }
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <details class="space-y-2 rounded border p-3" @toggle="opened = ($event.target as HTMLDetailsElement).open">
    <summary class="cursor-pointer text-sm font-medium">{{ t("garage_parts.compatibility") }}</summary>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <ul v-if="evidence.length" class="divide-y text-sm">
      <li v-for="row in evidence" :key="row.id" class="space-y-1 py-2">
        <p>{{ t(`garage_parts.fit_${row.state}`) }} · {{ t(`garage_parts.evidence_${row.source}`) }}</p>
        <NuxtLink :to="baseRoute(`/item/${row.hostId}`)" class="underline">{{
          candidates.find(item => item.id === row.hostId)?.name ?? t("garage_parts.host")
        }}</NuxtLink>
        <p v-if="row.reference || row.constraints">{{ row.reference }} {{ row.constraints }}</p>
        <Button v-if="canWrite" type="button" size="sm" variant="ghost" @click="edit(row)">{{
          t("garage_parts.edit_evidence")
        }}</Button>
      </li>
    </ul>
    <div class="flex flex-wrap gap-2">
      <Button v-if="cursor" type="button" size="sm" variant="outline" @click="load(cursor)">{{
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
              @change="draft.roleId = ''"
            >
              <option value="">{{ t("service_log.choose") }}</option>
              <option v-for="item in candidates" :key="item.id" :value="item.id">{{ item.name }}</option>
            </select>
          </label>
          <label class="grid gap-1 text-sm"
            >{{ t("garage_parts.position") }}
            <select v-model="draft.roleId" required class="rounded-md border bg-background p-2">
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
          @click="draft = undefined"
          >{{ t("global.cancel") }}</Button
        >
      </div>
    </form>
  </details>
</template>
