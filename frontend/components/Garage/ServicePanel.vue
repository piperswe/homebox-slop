<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import ServiceEditor from "~/components/Garage/ServiceEditor.vue";
  import ServiceDirectory from "~/components/Garage/ServiceDirectory.vue";
  import ServiceInvoiceForm from "~/components/Garage/ServiceInvoiceForm.vue";
  import { Button } from "~/components/ui/button";
  import { GarageLifecycle } from "~/lib/api/types/data-contracts";
  import { FINISHED_SERVICE_HISTORY_CURSOR, formattedServiceAmount } from "~/lib/garage-service";
  import { parseDateOnly } from "~/lib/datelib/dateOnly";
  import type {
    HistoricalService,
    ItemAttachment,
    MaintenanceEntryWithDetails,
    MeterSummary,
    ServiceAppointmentView,
    ServiceHistoryPage,
    ServiceInvoiceView,
    ServiceOperation,
    ServiceProvider,
    ServiceRole,
    ServiceVisit,
  } from "~/lib/api/types/data-contracts";

  const props = withDefaults(
    defineProps<{
      itemId?: string;
      acceptRecordLink?: boolean;
      maintenance?: boolean;
      showHistory?: boolean;
    }>(),
    {
      itemId: undefined,
      maintenance: false,
      showHistory: true,
      acceptRecordLink: true,
    }
  );
  const emit = defineEmits<{ changed: []; recordLinkHandled: [kind: "appointment" | "visit", id: string] }>();
  const { t } = useI18n();
  const { operationLabel } = useServiceOperationLabels();
  const api = useUserApi();

  const confirm = useConfirm();
  const route = useRoute();
  const router = useRouter();
  const { tenant, session, readOnly } = useGarageContext();
  const history = ref<ServiceHistoryPage>();
  const loading = ref(false);
  const error = ref("");
  const providers = ref<ServiceProvider[]>([]);
  const operations = ref<ServiceOperation[]>([]);
  const roles = ref<ServiceRole[]>([]);
  const attachments = ref<ItemAttachment[]>([]);
  const meters = ref<MeterSummary[]>([]);
  const mode = ref<"visit" | "history" | "directory" | "invoice">();
  const editVisit = ref<ServiceVisit>();
  const editHistory = ref<HistoricalService>();
  const editInvoice = ref<ServiceInvoiceView>();
  const legacyEntry = ref<MaintenanceEntryWithDetails>();
  const editAppointment = ref<ServiceAppointmentView>();
  const reconcile = ref<HistoricalService>();
  const readDetails = ref<ServiceVisit | HistoricalService>();
  const exactDate = ref("");
  const editorKey = ref(0);
  const busy = ref(false);
  const confirmedQuery = ref("");
  const currencyDigits = computed(() => history.value?.currencyExponent ?? 2);
  const canWrite = computed(
    () => !!history.value?.canWrite && !!session.value && !readOnly.value && history.value.groupId === tenant.value
  );
  const records = computed(() =>
    [
      ...(!props.maintenance
        ? (history.value?.visits ?? []).map(visit => ({
            id: visit.id,
            title: visit.title,
            day: String(visit.date),
            visit,
            source: undefined,
          }))
        : []),
      ...(!props.showHistory
        ? []
        : (history.value?.historical ?? []).map(source => ({
            id: source.id,
            title: source.title,
            day: source.dateFrom ?? "",
            visit: undefined,
            source,
          }))),
    ].sort((a, b) => b.day.localeCompare(a.day) || a.id.localeCompare(b.id))
  );
  let controller: AbortController | undefined;
  let editorLoad: AbortController | undefined;
  let pendingHistory: Promise<void> | undefined;
  const reconciliationMax = computed(() => {
    const today = history.value?.today ?? "";
    const bound = reconcile.value?.dateTo;
    return bound && bound < today ? bound : today;
  });
  let disposed = false;
  let editorRequest = 0;

  function panelIsCurrent() {
    return !disposed && router.currentRoute.value.path === route.path;
  }

  function close() {
    editorRequest++;
    editorLoad?.abort();
    busy.value = false;
    mode.value = undefined;
    editVisit.value = undefined;
    editHistory.value = undefined;
    editInvoice.value = undefined;
    legacyEntry.value = undefined;
    editAppointment.value = undefined;
    reconcile.value = undefined;
    readDetails.value = undefined;
  }

  async function dismissEditor() {
    if (!panelIsCurrent()) return;
    close();
    const currentRoute = router.currentRoute.value;
    if (!props.itemId || currentRoute.fullPath !== route.fullPath) return;
    const query = { ...currentRoute.query };
    if (query.appointment === undefined && query.visit === undefined) return;
    delete query.appointment;
    delete query.visit;
    await router.replace({ path: currentRoute.path, query, hash: currentRoute.hash });
  }

  function load(reset = true): Promise<void> {
    const running = fetchHistory(reset);
    pendingHistory = running;
    void running.finally(() => {
      if (pendingHistory === running) pendingHistory = undefined;
    });
    return running;
  }

  async function fetchHistory(reset: boolean): Promise<void> {
    controller?.abort();
    const ctl = new AbortController();
    controller = ctl;
    if (reset) {
      history.value = undefined;
      close();
    }
    error.value = "";
    loading.value = false;
    const groupId = tenant.value;
    const user = session.value;
    const item = props.itemId;
    if (!groupId || !user || readOnly.value) return;
    const current = () =>
      panelIsCurrent() &&
      controller === ctl &&
      !ctl.signal.aborted &&
      groupId === tenant.value &&
      session.value === user &&
      item === props.itemId &&
      !readOnly.value;
    loading.value = true;
    const previous = history.value;
    const params = previous
      ? {
          cursor: !props.maintenance
            ? previous.nextVisit || FINISHED_SERVICE_HISTORY_CURSOR
            : FINISHED_SERVICE_HISTORY_CURSOR,
          historicalCursor: props.showHistory
            ? previous.nextHistorical || FINISHED_SERVICE_HISTORY_CURSOR
            : FINISHED_SERVICE_HISTORY_CURSOR,
        }
      : {};
    try {
      const result = await garageRequest(api.garage.serviceHistory(groupId, item, params, ctl.signal), ctl.signal);
      if (!result || !current()) return;
      if (result.error || result.data.groupId !== groupId) {
        error.value = t("service_log.load_error");
        return;
      }
      history.value = previous
        ? {
            ...result.data,
            visits: [...previous.visits, ...result.data.visits],
            historical: [...previous.historical, ...result.data.historical],
          }
        : result.data;
      if (reset) await openRequestedRecord();
    } catch {
      if (current()) error.value = t("service_log.load_error");
    } finally {
      if (current()) loading.value = false;
    }
  }

  async function waitForInitialHistory() {
    if (history.value || !pendingHistory) return panelIsCurrent();
    const request = ++editorRequest;
    const item = props.itemId;
    const group = tenant.value;
    const user = session.value;
    while (!history.value && pendingHistory) {
      const running: Promise<void> = pendingHistory;
      await running;
      if (running === pendingHistory) break;
    }
    return (
      request === editorRequest &&
      panelIsCurrent() &&
      item === props.itemId &&
      group === tenant.value &&
      user === session.value &&
      !readOnly.value
    );
  }

  const retryRecord = ref(false);
  async function openRequestedRecord() {
    retryRecord.value = false;
    if (!props.acceptRecordLink) {
      confirmedQuery.value = "";
      return;
    }
    const appointment = typeof route.query.appointment === "string" ? route.query.appointment : "";
    const visit = typeof route.query.visit === "string" ? route.query.visit : "";
    const requested = appointment ? `appointment/${appointment}` : visit ? `visit/${visit}` : "";
    if (!requested) {
      confirmedQuery.value = "";
      return;
    }
    if (!props.itemId || !history.value || confirmedQuery.value === requested) return;
    confirmedQuery.value = requested;
    let transientFailure = false;
    try {
      const outcome = appointment ? await openAppointment(appointment) : await openVisit(visit);
      transientFailure = outcome === "retry";
    } finally {
      if (confirmedQuery.value === requested) {
        if (!mode.value && !readDetails.value) confirmedQuery.value = "";
        retryRecord.value = transientFailure;
        if (!transientFailure) emit("recordLinkHandled", appointment ? "appointment" : "visit", appointment || visit);
      }
    }
  }

  watch(
    [tenant, session, readOnly, () => props.itemId],
    () => {
      confirmedQuery.value = "";
      void load();
    },
    { immediate: true, flush: "sync" }
  );
  onScopeDispose(() => {
    disposed = true;
    controller?.abort();
    editorLoad?.abort();
  });
  watch(
    [() => props.acceptRecordLink, () => route.query.appointment, () => route.query.visit],
    () => void openRequestedRecord()
  );
  onPageRefresh(async () => {
    if (!mode.value && !reconcile.value && !readDetails.value) return load();
  });

  async function prepare(request: number) {
    const groupId = tenant.value;
    const itemId = props.itemId;
    const user = session.value;
    if (!groupId || !itemId || !user || !canWrite.value) return false;
    const contextMatches = () =>
      request === editorRequest &&
      panelIsCurrent() &&
      groupId === tenant.value &&
      itemId === props.itemId &&
      user === session.value &&
      !readOnly.value;
    busy.value = true;
    error.value = "";
    editorLoad?.abort();
    const ctl = new AbortController();
    editorLoad = ctl;
    try {
      const [catalog, shops, components, usage, item] = await Promise.all([
        api.garage.serviceOperations(groupId, itemId),
        api.garage.serviceProviders(groupId),
        api.garage.equipmentRoles(groupId, itemId),
        api.garage.allMeters(groupId, itemId, ctl.signal),
        api.items.garageInventory(itemId, groupId, ctl.signal),
      ]);
      if (!contextMatches()) return false;
      if (catalog.error || shops.error || components.error || !usage || item.error || item.data.id !== itemId) {
        error.value = t("service_log.load_error");
        return false;
      }
      operations.value = catalog.data;
      providers.value = shops.data;
      roles.value = components.data;
      meters.value = usage.filter(m => m.mode === "counter");
      attachments.value = item.data.attachments ?? [];
      editorKey.value++;
      return true;
    } catch {
      if (contextMatches()) error.value = t("service_log.load_error");
      return false;
    } finally {
      if (request === editorRequest) busy.value = false;
    }
  }

  async function newRecord(kind: "visit" | "history" | "directory" | "invoice" = "visit") {
    close();
    const request = editorRequest;
    if ((await prepare(request)) && request === editorRequest) mode.value = kind;
  }

  async function enrich(entry: MaintenanceEntryWithDetails) {
    close();
    const request = editorRequest;
    if (entry.itemID === props.itemId && (await prepare(request)) && request === editorRequest) {
      legacyEntry.value = entry;
      mode.value = "visit";
    }
  }

  async function openReadOnly(id: string, visit: boolean, recordItem = props.itemId) {
    close();
    error.value = "";
    const request = editorRequest;
    const groupId = tenant.value;
    const user = session.value;
    if (!groupId || !user || !recordItem || readOnly.value) return;
    const result = await (visit
      ? api.garage.serviceVisit(groupId, recordItem, id)
      : api.garage.historicalService(groupId, recordItem, id));
    if (
      request !== editorRequest ||
      !panelIsCurrent() ||
      tenant.value !== groupId ||
      session.value !== user ||
      readOnly.value
    )
      return;
    if (result.error) {
      error.value = t("service_log.load_error");
      if (result.status === 0 || result.status >= 500) return "retry";
    } else readDetails.value = result.data;
  }

  function reportedAmount(record: ServiceVisit | HistoricalService) {
    if (record.totalMinor == null || !record.currency) return "";
    return formattedServiceAmount(record.totalMinor, record.currencyExponent, record.currency, getLocaleCode());
  }
  async function openVisit(id: string) {
    if (!history.value && !(await waitForInitialHistory())) return;
    if (!canWrite.value) return openReadOnly(id, true);
    close();
    const request = editorRequest;
    if (!(await prepare(request)) || request !== editorRequest || !tenant.value || !props.itemId) return "retry";
    const groupId = tenant.value;
    const user = session.value;
    const itemId = props.itemId;
    const result = await api.garage.serviceVisit(groupId, itemId, id);
    if (
      request !== editorRequest ||
      !panelIsCurrent() ||
      tenant.value !== groupId ||
      session.value !== user ||
      props.itemId !== itemId ||
      readOnly.value
    )
      return;
    if (result.error) {
      error.value = t("service_log.load_error");
      if (result.status === 0 || result.status >= 500) return "retry";
    } else if (result.data.invoiceId) {
      const invoice = await api.garage.serviceInvoice(groupId, result.data.invoiceId);
      if (
        request !== editorRequest ||
        !panelIsCurrent() ||
        tenant.value !== groupId ||
        session.value !== user ||
        props.itemId !== itemId ||
        readOnly.value
      )
        return;
      if (invoice.error) {
        error.value = t("service_log.load_error");
        if (invoice.status === 0 || invoice.status >= 500) return "retry";
      } else {
        editInvoice.value = invoice.data;
        mode.value = "invoice";
      }
    } else {
      editVisit.value = result.data;
      mode.value = "visit";
    }
  }

  async function openAppointment(id: string) {
    if (!history.value && !(await waitForInitialHistory())) return;
    close();
    const request = editorRequest;
    const groupId = tenant.value;
    const user = session.value;
    const itemId = props.itemId;
    if (!groupId || !user || !itemId || readOnly.value) return;
    const sameContext = () =>
      request === editorRequest &&
      panelIsCurrent() &&
      tenant.value === groupId &&
      session.value === user &&
      props.itemId === itemId &&
      !readOnly.value;
    const result = await api.garage.serviceAppointment(groupId, itemId, id);
    if (!sameContext()) return;
    if (result.error) {
      error.value = t("garage.appointments.load_error");
      if (result.status === 0 || result.status >= 500) return "retry";
    } else if (result.data.visitId) {
      return openVisit(result.data.visitId);
    } else if (
      result.data.state !== "pending" ||
      !canWrite.value ||
      history.value?.lifecycle !== GarageLifecycle.Active
    ) {
      error.value = t("garage.appointments.unavailable");
    } else if ((await prepare(request)) && sameContext()) {
      editAppointment.value = result.data;
      mode.value = "visit";
    } else return "retry";
  }

  async function openHistory(id: string, redate = false) {
    if (!canWrite.value) return openReadOnly(id, false);
    close();
    const request = editorRequest;
    if (!(await prepare(request)) || request !== editorRequest || !tenant.value || !props.itemId) return;
    const groupId = tenant.value;
    const user = session.value;
    const itemId = props.itemId;
    const result = await api.garage.historicalService(groupId, itemId, id);
    if (
      request !== editorRequest ||
      !panelIsCurrent() ||
      tenant.value !== groupId ||
      session.value !== user ||
      props.itemId !== itemId ||
      readOnly.value
    )
      return;
    if (result.error) {
      error.value = t("service_log.load_error");
    } else if (redate) {
      reconcile.value = result.data;
      exactDate.value = result.data.precision === "day" ? (result.data.dateFrom ?? "") : "";
    } else {
      editHistory.value = result.data;
      mode.value = "history";
    }
  }

  async function saveExactDate() {
    const groupId = tenant.value;
    const user = session.value;
    const itemId = props.itemId;
    const source = reconcile.value;
    if (busy.value || !canWrite.value || !groupId || !itemId || !source) return;
    if (
      !parseDateOnly(exactDate.value) ||
      exactDate.value > reconciliationMax.value ||
      (source.dateFrom && exactDate.value < source.dateFrom)
    ) {
      error.value = t("service_log.invalid_history_date");
      return;
    }
    busy.value = true;
    const result = await api.garage.reconcileHistoricalService(groupId, itemId, source.id, {
      date: exactDate.value,
      requestKey: crypto.randomUUID(),
      expectedRevision: source.revision,
    });
    busy.value = false;
    if (
      !panelIsCurrent() ||
      reconcile.value !== source ||
      tenant.value !== groupId ||
      session.value !== user ||
      props.itemId !== itemId ||
      readOnly.value
    )
      return;
    if (result.error) error.value = (result.data as { error?: string })?.error || t("service_log.save_error");
    else await changed();
  }

  async function removeRecord(kind: "visit" | "history") {
    const itemId = props.itemId;
    const groupId = tenant.value;
    const user = session.value;
    const record = kind === "visit" ? editVisit.value : editHistory.value;
    if (!itemId || !groupId || !record || !canWrite.value) return;
    const sameContext = () =>
      panelIsCurrent() &&
      (kind === "visit" ? editVisit.value : editHistory.value) === record &&
      tenant.value === groupId &&
      session.value === user &&
      props.itemId === itemId &&
      !readOnly.value;
    const answer = await confirm.open(t("service_log.delete_confirm"));
    if (answer.isCanceled || !sameContext()) return;
    const command = { requestKey: crypto.randomUUID(), expectedRevision: record.revision };
    const result = await (kind === "visit"
      ? api.garage.deleteServiceVisit(groupId, itemId, record.id, command)
      : api.garage.deleteHistoricalService(groupId, itemId, record.id, command));
    if (!sameContext()) return;
    if (result.error) error.value = t("service_log.save_error");
    else await changed();
  }

  async function undoReconciliation() {
    const itemId = props.itemId;
    const groupId = tenant.value;
    const user = session.value;
    const visit = editVisit.value;
    const sourceId = visit?.sourceHistoryId;
    if (!itemId || !groupId || !sourceId || !canWrite.value) return;
    const sameContext = () =>
      panelIsCurrent() &&
      editVisit.value === visit &&
      tenant.value === groupId &&
      session.value === user &&
      props.itemId === itemId &&
      !readOnly.value;
    const answer = await confirm.open(t("service_log.undo_confirm"));
    if (answer.isCanceled || !sameContext()) return;
    const source = await api.garage.historicalService(groupId, itemId, sourceId);
    if (!sameContext()) return;
    if (source.error) {
      error.value = t("service_log.load_error");
      return;
    }
    const result = await api.garage.undoServiceReconciliation(groupId, itemId, sourceId, {
      requestKey: crypto.randomUUID(),
      expectedRevision: source.data.revision,
    });
    if (!sameContext()) return;
    if (result.error) error.value = t("service_log.save_error");
    else await changed();
  }

  async function changed() {
    if (!panelIsCurrent()) return;
    const completedAppointment = !!editAppointment.value;
    await dismissEditor();
    if (!panelIsCurrent()) return;
    if (completedAppointment) {
      void runPageRefresh();
      return;
    }
    emit("changed");
    void load();
  }

  defineExpose({ enrich, openVisit, openAppointment, ready: computed(() => !!history.value && !loading.value) });
</script>

<template>
  <section v-if="!maintenance || itemId || records.length" class="space-y-4 rounded-lg border bg-card p-4 sm:p-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-semibold">{{ t("service_log.heading") }}</h2>
      <div v-if="itemId && canWrite" class="flex flex-wrap gap-2">
        <Button
          v-if="history?.lifecycle === GarageLifecycle.Active"
          v-write-guard
          size="sm"
          :disabled="busy"
          @click="newRecord()"
          >{{ t("service_log.new_visit") }}</Button
        >
        <Button v-write-guard size="sm" variant="outline" :disabled="busy" @click="newRecord('history')">{{
          t("service_log.new_history")
        }}</Button>
        <Button
          v-if="history?.lifecycle === GarageLifecycle.Active"
          v-write-guard
          size="sm"
          variant="outline"
          :disabled="busy"
          @click="newRecord('invoice')"
          >{{ t("service_log.shared_invoice") }}</Button
        >
        <Button v-write-guard size="sm" variant="outline" :disabled="busy" @click="newRecord('directory')">{{
          t("service_log.directory")
        }}</Button>
      </div>
    </div>
    <p v-if="readOnly" class="text-sm text-muted-foreground">{{ t("service_log.offline") }}</p>
    <p v-else-if="loading" aria-live="polite" class="text-sm text-muted-foreground">{{ t("service_log.loading") }}</p>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <Button v-if="retryRecord && error" variant="outline" :disabled="busy" @click="openRequestedRecord">{{
      t("global.retry")
    }}</Button>
    <template v-if="itemId && history && canWrite && mode">
      <ServiceDirectory
        v-if="mode === 'directory'"
        :key="editorKey"
        :item-id="itemId"
        :group-id="history.groupId"
        :providers="providers"
        :roles="roles"
        :operations="operations"
        @close="dismissEditor"
        @saved="changed"
      />
      <ServiceInvoiceForm
        v-else-if="mode === 'invoice'"
        :key="`${editorKey}:${editInvoice?.id ?? 'new'}`"
        :group-id="history.groupId"
        :item-id="itemId"
        :currency="history.currency"
        :exponent="currencyDigits"
        :today="history.today"
        :providers="providers"
        :attachments="attachments"
        :invoice="editInvoice"
        @close="dismissEditor"
        @saved="changed"
      />
      <div v-else-if="editVisit?.sourceHistoryId" class="space-y-3 rounded border p-4">
        <p>{{ t("service_log.reconciled_notice") }}</p>
        <p v-if="editVisit.notes" class="whitespace-pre-wrap break-words">{{ editVisit.notes }}</p>
        <p>{{ t(`service_log.payers.${editVisit.payer}`) }}</p>
        <Button size="sm" variant="outline" @click="openReadOnly(editVisit.sourceHistoryId!, false)">
          {{ t("service_log.history_evidence") }}
        </Button>

        <Button v-write-guard size="sm" variant="outline" @click="undoReconciliation">{{
          t("service_log.undo_reconciliation")
        }}</Button>
        <Button size="sm" variant="ghost" @click="dismissEditor">{{ t("service_log.cancel") }}</Button>
      </div>
      <template v-else>
        <ServiceEditor
          :key="`${editorKey}:${editVisit?.id ?? editHistory?.id ?? editAppointment?.id ?? legacyEntry?.id ?? 'new'}`"
          :item-id="itemId"
          :group-id="history.groupId"
          :today="history.today"
          :currency="history.currency"
          :exponent="currencyDigits"
          :operations="operations"
          :roles="roles"
          :providers="providers"
          :attachments="attachments"
          :meters="meters"
          :active="history.lifecycle === GarageLifecycle.Active"
          :historical="mode === 'history'"
          :history="editHistory"
          :visit="editVisit"
          :legacy="legacyEntry"
          :appointment="editAppointment"
          @close="dismissEditor"
          @saved="changed"
        />
        <Button
          v-if="editVisit || editHistory"
          v-write-guard
          size="sm"
          variant="outline"
          @click="removeRecord(mode === 'visit' ? 'visit' : 'history')"
        >
          {{ t("service_log.delete_record") }}
        </Button>
      </template>
    </template>
    <article v-if="readDetails && history" class="space-y-2 rounded border p-4">
      <h3 class="font-semibold">{{ readDetails.title }}</h3>
      <p v-if="readDetails.notes" class="whitespace-pre-wrap break-words">{{ readDetails.notes }}</p>
      <ul v-if="readDetails.evidence?.length" class="list-inside list-disc">
        <li v-for="link in readDetails.evidence" :key="link.attachmentId">
          <a
            class="underline"
            :href="api.garage.serviceEvidenceURL(history.groupId, link.itemId ?? readDetails.itemId, link.attachmentId)"
          >
            {{ t(link.kind === "receipt" ? "service_log.receipt" : "service_log.history_evidence") }}
          </a>
        </li>
      </ul>
      <Button size="sm" variant="ghost" @click="dismissEditor">{{ t("service_log.cancel") }}</Button>
    </article>
    <form
      v-if="reconcile && history && canWrite"
      class="flex flex-wrap items-end gap-3 rounded border p-3"
      @submit.prevent="saveExactDate()"
    >
      <label class="grid gap-1"
        >{{ t("service_log.exact_date") }}
        <input
          v-model="exactDate"
          type="date"
          required
          :min="reconcile.dateFrom ?? undefined"
          :max="reconciliationMax"
          class="rounded border bg-background p-2"
        />
      </label>
      <Button v-write-guard type="submit" :disabled="busy">{{ t("service_log.reconcile") }}</Button>
      <Button type="button" variant="ghost" @click="dismissEditor">{{ t("service_log.cancel") }}</Button>
    </form>
    <p v-if="history && !readOnly && !loading && !records.length && !maintenance" class="text-sm text-muted-foreground">
      {{ t("service_log.empty") }}
    </p>
    <ol v-if="records.length" class="divide-y">
      <li v-for="record in records" :key="record.id" class="space-y-2 py-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="min-w-0">
            <p class="break-words font-medium">{{ record.title }}</p>
            <p v-if="record.source" class="text-sm text-muted-foreground">
              {{ t(`service_log.precisions.${record.source.precision}`) }} ·
              {{ record.day || t("service_log.unknown") }}
              <span v-if="record.source.dateTo && record.source.dateTo !== record.day">
                – {{ record.source.dateTo }}</span
              >
              · {{ t(`service_log.confidences.${record.source.confidence}`) }} ·
              {{ t(`service_log.payers.${record.source.payer}`) }}
              <span v-if="reportedAmount(record.source)"> · {{ reportedAmount(record.source) }}</span>
            </p>
            <p v-else class="text-sm text-muted-foreground">
              {{ record.day }} <span v-if="record.visit?.providerName">· {{ record.visit.providerName }}</span>
            </p>
          </div>
          <div v-if="canWrite && itemId" class="flex flex-wrap gap-2">
            <Button v-if="record.visit" size="sm" variant="outline" @click="openVisit(record.id)">{{
              t("service_log.details")
            }}</Button>
            <template v-else>
              <Button size="sm" variant="outline" @click="openHistory(record.id)">{{
                t("service_log.details")
              }}</Button>
              <Button v-write-guard size="sm" variant="outline" @click="openHistory(record.id, true)">{{
                t("service_log.reconcile")
              }}</Button>
            </template>
          </div>
          <Button v-else-if="itemId" size="sm" variant="outline" @click="openReadOnly(record.id, !!record.visit)">{{
            t("service_log.details")
          }}</Button>
          <NuxtLink
            v-else-if="record.source && !itemId"
            class="text-sm underline"
            :to="`/item/${record.source.itemId}/maintenance`"
            >{{ t("service_log.open_item") }}</NuxtLink
          >
        </div>
        <ul v-if="(record.visit ?? record.source)?.lines.length" class="list-inside list-disc text-sm">
          <li v-for="line in (record.visit ?? record.source)?.lines" :key="line.id">
            {{ operationLabel(line.definition, line) }}
          </li>
        </ul>
      </li>
    </ol>
    <Button
      v-if="(showHistory && history?.nextHistorical) || (!maintenance && history?.nextVisit)"
      size="sm"
      variant="outline"
      :disabled="loading"
      @click="load(false)"
      >{{ t("service_log.more") }}</Button
    >
  </section>
</template>
