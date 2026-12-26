<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import DateTime from "~/components/global/DateTime.vue";
  import type {
    GarageServiceOccurrenceKey,
    GarageServicePlanProgress,
    ServiceAppointmentUpdate,
    ServiceAppointmentView,
  } from "~/lib/api/types/data-contracts";
  import { serviceDateRange } from "~/lib/garage-schedules";

  const props = defineProps<{
    itemId: string;
    groupId: string;
    today: string;
    statuses: GarageServicePlanProgress[];
    projectionLimited: boolean;
    roleNames: Record<string, string>;
    canWrite: boolean;
  }>();
  const { t } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();
  const route = useRoute();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  const rows = shallowRef<ServiceAppointmentView[]>([]);
  const nextCursor = ref<string>();
  const draft = ref<Omit<ServiceAppointmentUpdate, "scheduledDate"> & { scheduledDate: string }>();
  const editId = ref<string>();
  const loading = ref(false);
  const busy = ref(false);
  const error = ref("");
  const loadFailed = ref(false);
  const cancellationKeys = new Map<string, string>();
  let request: AbortController | undefined;

  function key(ref: GarageServiceOccurrenceKey) {
    return [ref.revisionId, ref.anchorId, ref.slot, ref.contextId, ref.phase, ref.session].join("/");
  }

  function completeLocation(appointment: string) {
    const path = `/item/${props.itemId}/maintenance`;
    if (route.path === path) {
      return { path, query: { ...route.query, appointment }, hash: route.hash };
    }
    return { path, query: { appointment } };
  }

  const candidates = computed(() =>
    props.statuses.filter(
      status =>
        !status.applicabilityReview &&
        !status.suppression &&
        status.state !== "completed" &&
        status.state !== "cancelled" &&
        status.decision?.kind !== "skip"
    )
  );
  const chosen = computed(() => new Set(draft.value?.targets.map(key)));
  const occupied = computed(
    () =>
      new Set(
        rows.value.flatMap(row =>
          row.id !== editId.value && row.state === "pending"
            ? row.targets.filter(target => target.outcome === "pending").map(target => key(target.occurrence))
            : []
        )
      )
  );
  const invalidTargets = computed(() =>
    (draft.value?.targets ?? []).filter(
      target => !candidates.value.some(status => key(status.occurrence) === key(target))
    )
  );

  async function load(cursor?: string) {
    request?.abort();
    if (!current.value) return true;
    const { groupId, itemId } = props;
    const controller = new AbortController();
    request = controller;
    loading.value = true;
    try {
      const result = await garageRequest(
        api.garage.serviceAppointments(groupId, itemId, cursor, controller.signal),
        controller.signal
      );
      if (!current.value || request !== controller || controller.signal.aborted || !result) return true;
      loadFailed.value = !!result.error;
      if (!result.error) {
        rows.value = cursor ? [...rows.value, ...result.data.items] : result.data.items;
        nextCursor.value = result.data.nextCursor ?? undefined;
      }
      return !loadFailed.value;
    } finally {
      if (!controller.signal.aborted) loading.value = false;
    }
  }

  function edit(row?: ServiceAppointmentView) {
    editId.value = row?.id;
    draft.value = {
      name: row?.name ?? "",
      notes: row?.notes ?? "",
      scheduledDate: String(row?.scheduledDate ?? props.today),
      expectedRevision: row?.revision ?? 0,
      requestKey: crypto.randomUUID(),
      targets: row?.targets.filter(target => target.outcome === "pending").map(target => target.occurrence) ?? [],
    };
    error.value = "";
  }

  function toggle(occurrence: GarageServiceOccurrenceKey) {
    if (!draft.value) return;
    const id = key(occurrence);
    draft.value.targets = chosen.value.has(id)
      ? draft.value.targets.filter(target => key(target) !== id)
      : [...draft.value.targets, occurrence];
  }

  async function save() {
    if (
      !current.value ||
      !props.canWrite ||
      props.projectionLimited ||
      !draft.value ||
      busy.value ||
      invalidTargets.value.length
    )
      return;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.garage.saveServiceAppointment(props.groupId, props.itemId, editId.value, draft.value);
      if (!current.value) return;
      if (result.error) error.value = (result.data as { error?: string })?.error || t("garage.appointments.save_error");
      else {
        rows.value = [result.data, ...rows.value.filter(row => row.id !== result.data.id)];
        draft.value = undefined;
        await runPageRefresh();
      }
    } finally {
      busy.value = false;
    }
  }

  async function cancel(row: ServiceAppointmentView) {
    if (!current.value || !props.canWrite || busy.value) return;
    const result = await confirm.open(t("garage.appointments.cancel_confirm"));
    if (result.isCanceled || !current.value || !props.canWrite) return;
    busy.value = true;
    error.value = "";
    const command = `${row.id}/${row.revision}`;
    const requestKey = cancellationKeys.get(command) ?? crypto.randomUUID();
    cancellationKeys.set(command, requestKey);
    try {
      const response = await api.garage.cancelServiceAppointment(props.groupId, props.itemId, row.id, {
        expectedRevision: row.revision,
        requestKey,
      });
      if (!current.value) return;
      if (response.error)
        error.value = (response.data as { error?: string })?.error || t("garage.appointments.save_error");
      else {
        cancellationKeys.delete(command);
        rows.value = rows.value.map(appointment => (appointment.id === row.id ? response.data : appointment));
        draft.value = undefined;
        await runPageRefresh();
      }
    } finally {
      busy.value = false;
    }
  }

  watch(
    () => draft.value && [draft.value.name, draft.value.notes, draft.value.scheduledDate, draft.value.targets],
    () => {
      if (draft.value && !busy.value) draft.value.requestKey = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );
  watch(
    current,
    value => {
      if (!value) {
        request?.abort();
        rows.value = [];
        draft.value = undefined;
        nextCursor.value = undefined;
        loading.value = false;
        loadFailed.value = false;
        error.value = "";
      } else void load();
    },
    { immediate: true }
  );
  onPageRefresh(async () => {
    if (!(await load())) throw new Error(t("garage.appointments.load_error"));
  });
  onScopeDispose(() => request?.abort());
</script>

<template>
  <section class="space-y-3 border-t pt-4" data-testid="service-appointments">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="font-semibold">{{ t("garage.appointments.title") }}</h3>
      <Button
        v-if="canWrite && !projectionLimited && candidates.length && !draft"
        type="button"
        size="sm"
        variant="outline"
        @click="edit()"
      >
        {{ t("garage.appointments.book") }}
      </Button>
    </div>
    <p v-if="error || loadFailed" role="alert" class="text-sm text-destructive">
      {{ error || t("garage.appointments.load_error") }}
    </p>
    <p v-if="loading" role="status" class="text-sm">
      {{ t("global.loading") }}
    </p>
    <form
      v-if="draft && canWrite && current && !projectionLimited"
      class="space-y-3 rounded-md border p-3"
      @submit.prevent="save"
    >
      <fieldset :disabled="busy" class="space-y-3">
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="grid gap-1 text-sm">
            {{ t("service_log.title") }}<Input v-model="draft.name" required maxlength="255" />
          </label>
          <label class="grid gap-1 text-sm">
            {{ t("garage.appointments.scheduled_day") }}<Input v-model="draft.scheduledDate" type="date" required />
          </label>
        </div>
        <label class="grid gap-1 text-sm">
          {{ t("service_log.notes") }}
          <textarea v-model="draft.notes" class="min-h-16 rounded-md border bg-background px-3 py-2" maxlength="2500" />
        </label>
        <fieldset class="space-y-2">
          <legend class="text-sm font-medium">
            {{ t("garage.appointments.targets") }}
          </legend>
          <div v-if="invalidTargets.length" class="flex flex-wrap items-center gap-2">
            <p class="text-sm text-muted-foreground">
              {{ t("garage.appointments.stale_targets") }}
            </p>
            <Button type="button" size="sm" variant="outline" @click="invalidTargets.forEach(toggle)">
              {{ t("garage.appointments.remove_unavailable") }}
            </Button>
          </div>
          <label v-for="status in candidates" :key="key(status.occurrence)" class="flex items-start gap-2 text-sm">
            <input
              class="mt-1"
              type="checkbox"
              :disabled="occupied.has(key(status.occurrence))"
              :checked="chosen.has(key(status.occurrence))"
              @change="toggle(status.occurrence)"
            />
            <span>
              {{
                [status.ruleName, roleNames[status.target.roleId], status.planName, serviceDateRange(status.window)]
                  .filter(Boolean)
                  .join(" · ")
              }}
              <span v-if="status.occurrence.session">{{
                t("garage.schedules.session_number", {
                  number: status.occurrence.session,
                })
              }}</span>
              <span v-if="occupied.has(key(status.occurrence))" class="text-muted-foreground">
                · {{ t("garage.appointments.already_booked") }}</span
              >
            </span>
          </label>
        </fieldset>
        <div class="flex flex-wrap gap-2">
          <Button type="submit" size="sm" :disabled="!draft.targets.length || !!invalidTargets.length">
            {{ t("garage.appointments.save") }}
          </Button>
          <Button type="button" size="sm" variant="ghost" @click="draft = undefined">{{
            t("service_log.cancel")
          }}</Button>
        </div>
      </fieldset>
    </form>
    <p v-if="!loading && !rows.length && !draft" class="text-sm text-muted-foreground">
      {{ t("garage.appointments.empty") }}
    </p>
    <ul v-if="rows.length" class="divide-y">
      <li v-for="row in rows" :key="row.id" class="space-y-2 py-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <p class="break-words font-medium">{{ row.name }}</p>
            <p class="text-sm text-muted-foreground">
              <DateTime :date="row.scheduledDate" format="human" datetime-type="date" />
              · {{ t(`garage.appointments.outcomes.${row.state}`) }}
            </p>
          </div>
          <div v-if="row.state === 'pending' && canWrite" class="flex flex-wrap gap-2">
            <Button v-if="!projectionLimited" as-child size="sm">
              <NuxtLink :to="completeLocation(row.id)">
                {{ t("maintenance.list.complete") }}
              </NuxtLink>
            </Button>
            <Button
              v-if="!projectionLimited"
              type="button"
              variant="outline"
              size="sm"
              :disabled="busy"
              @click="edit(row)"
            >
              {{ t("garage.appointments.reschedule") }}
            </Button>
            <Button type="button" variant="ghost" size="sm" :disabled="busy" @click="cancel(row)">
              {{ t("garage.appointments.cancel_booking") }}
            </Button>
          </div>
          <Button v-else-if="row.visitId" as-child size="sm" variant="outline">
            <NuxtLink
              :to="{
                path: `/item/${itemId}/maintenance`,
                query: { visit: row.visitId },
              }"
            >
              {{ t("service_log.details") }}
            </NuxtLink>
          </Button>
        </div>
        <ul class="list-inside list-disc text-sm">
          <li v-for="target in row.targets" :key="target.id">
            {{ [target.name, roleNames[target.target.roleId]].filter(Boolean).join(" · ") }}
            <span v-if="target.outcome !== 'pending' || !target.available" class="text-muted-foreground">
              ·
              {{ t(`garage.appointments.outcomes.${target.outcome === "pending" ? "unavailable" : target.outcome}`) }}
            </span>
          </li>
        </ul>
      </li>
    </ul>
    <Button v-if="nextCursor" type="button" variant="outline" size="sm" :disabled="loading" @click="load(nextCursor)">
      {{ t("service_log.more") }}
    </Button>
  </section>
</template>
