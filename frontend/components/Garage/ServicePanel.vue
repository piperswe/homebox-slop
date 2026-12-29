<script setup lang="ts">
  import { DialogRoot, DialogTitle, DialogDescription } from "reka-ui";
  import { useI18n } from "vue-i18n";
  import ServiceRecordDetails from "~/components/Garage/ServiceRecordDetails.vue";
  import DialogContent from "~/components/ui/dialog/DialogContent.vue";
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
      /** The day of the records in the slot, which are read again more often than the ones here. */
      today?: string;
      /** The vehicle's Service tab starts records from its own menu and lists them in the slot. */
      vehicle?: boolean;
      /** Where the provider, role and operation editor is shown instead of here. */
      directoryTarget?: HTMLElement;
    }>(),
    {
      itemId: undefined,
      maintenance: false,
      showHistory: true,
      acceptRecordLink: true,
      today: "",
      directoryTarget: undefined,
    }
  );
  const emit = defineEmits<{
    changed: [];
    recordLinkHandled: [kind: "appointment" | "visit", id: string];
  }>();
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
  const readParent = ref<ServiceVisit>();
  const detailsError = ref("");
  const detailsRetry = ref(false);
  const sectionHeading = ref<HTMLElement>();
  const detailsHeading = ref<HTMLElement>();
  const editorRegion = ref<HTMLElement>();
  const exactDateInput = ref<HTMLElement>();
  let launcher: HTMLElement | undefined;
  let detailLoad: AbortController | undefined;
  const readVisit = computed(() => {
    const record = readDetails.value;
    return record && "date" in record ? record : undefined;
  });
  const editableDetails = computed(() => {
    const record = readDetails.value;
    return canWrite.value && record && ("date" in record ? !record.sourceHistoryId : !record.reconciledVisitId);
  });
  const exactDate = ref("");
  const editorKey = ref(0);
  const busy = ref(false);
  const form = ref<{ busy: boolean }>();
  // A link or its own Cancel can close a form that is still saving. It cannot report the
  // result then, so the lists are read again when its request ends.
  watch(
    form,
    (_, closed) => {
      if (!closed?.busy) return;
      const stop = watch(
        () => closed.busy,
        () => {
          stop();
          if (panelIsCurrent()) emit("changed");
        }
      );
    },
    { flush: "sync" }
  );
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
  const latestDay = computed(() => {
    const loaded = history.value?.today ?? "";
    return props.today > loaded ? props.today : loaded;
  });
  const reconciliationMax = computed(() => {
    const bound = reconcile.value?.dateTo;
    return bound && bound < latestDay.value ? bound : latestDay.value;
  });
  let disposed = false;
  let editorRequest = 0;

  function panelIsCurrent() {
    return !disposed && router.currentRoute.value.path === route.path;
  }

  function close() {
    editorRequest++;
    editorLoad?.abort();
    detailLoad?.abort();
    busy.value = false;
    mode.value = undefined;
    editVisit.value = undefined;
    editHistory.value = undefined;
    editInvoice.value = undefined;
    legacyEntry.value = undefined;
    editAppointment.value = undefined;
    reconcile.value = undefined;
    readDetails.value = undefined;
    readParent.value = undefined;
    detailsError.value = "";
    detailsRetry.value = false;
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
    await router.replace({
      path: currentRoute.path,
      query,
      hash: currentRoute.hash,
    });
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
      if (result.error || result.data.groupId !== groupId || (item && result.data.itemId !== item)) {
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
    detailLoad?.abort();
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

  async function focusEditor() {
    await nextTick();
    if (!panelIsCurrent()) return;
    const field = editorRegion.value?.querySelector<HTMLElement>(
      "form :is(input, select, textarea, [role='combobox']):not([type=hidden], [aria-hidden])"
    );
    (exactDateInput.value ?? field ?? editorRegion.value ?? sectionHeading.value)?.focus();
  }

  /**
   * Starts a record from the vehicle's menu, and moves the focus to it or to the reason it
   * failed. The same choice again returns to the new record that is already open.
   */
  async function add(kind: Parameters<typeof newRecord>[0]) {
    if (mode.value === kind && !readDetails.value && !legacyEntry.value && !editAppointment.value) return focusEditor();
    const request = editorRequest + 1;
    await newRecord(kind);
    if (request === editorRequest) await focusEditor();
  }

  async function enrich(entry: MaintenanceEntryWithDetails) {
    close();
    const request = editorRequest;
    if (entry.itemID === props.itemId && (await prepare(request)) && request === editorRequest) {
      legacyEntry.value = entry;
      mode.value = "visit";
      if (props.vehicle) await focusEditor();
    }
  }

  function restoreDetailsFocus(event: Event) {
    event.preventDefault();
    if (!panelIsCurrent()) return;
    if (mode.value && readDetails.value) editorRegion.value?.focus();
    else if (launcher?.isConnected) launcher.focus();
    else sectionHeading.value?.focus();
  }

  function keepDetailsOpen(event: Event) {
    if (confirm.isRevealed.value) event.preventDefault();
  }

  function cancelEdit() {
    if (!readDetails.value) return dismissEditor();
    mode.value = undefined;
    editVisit.value = undefined;
    editHistory.value = undefined;
    editInvoice.value = undefined;
    error.value = "";
  }

  function detailsLauncher(event?: Event) {
    return event?.currentTarget instanceof HTMLElement ? event.currentTarget : undefined;
  }

  async function openDetails(id: string, visit: boolean, event?: Event) {
    const trigger = detailsLauncher(event);
    if (!history.value && !(await waitForInitialHistory())) return;
    close();
    launcher = trigger;
    error.value = "";
    const request = editorRequest;
    const groupId = tenant.value;
    const user = session.value;
    const itemId = props.itemId;
    if (!groupId || !user || !itemId || readOnly.value) return;
    const current = () =>
      request === editorRequest &&
      panelIsCurrent() &&
      tenant.value === groupId &&
      session.value === user &&
      props.itemId === itemId &&
      !readOnly.value;
    try {
      const result = await (visit
        ? api.garage.serviceVisit(groupId, itemId, id)
        : api.garage.historicalService(groupId, itemId, id));
      if (!current()) return;
      if (!result.error && result.data.id === id && result.data.itemId === itemId) {
        readDetails.value = result.data;
        return;
      }
      error.value = t("service_log.load_error");
      if (result.status === 0 || result.status >= 500) return "retry";
    } catch {
      if (current()) {
        error.value = t("service_log.load_error");
        return "retry";
      }
    }
  }

  function reportedAmount(record: ServiceVisit | HistoricalService) {
    if (record.totalMinor == null || !record.currency) return "";
    return formattedServiceAmount(record.totalMinor, record.currencyExponent, record.currency, getLocaleCode());
  }

  function openVisit(id: string, event?: Event) {
    return openDetails(id, true, event);
  }

  async function showHistoricalSource() {
    const visit = readVisit.value;
    const sourceId = visit?.sourceHistoryId;
    const groupId = tenant.value;
    if (!visit || !sourceId || !groupId || busy.value) return;
    const ctl = new AbortController();
    detailLoad?.abort();
    detailLoad = ctl;
    busy.value = true;
    detailsError.value = "";
    detailsRetry.value = false;
    try {
      const result = await api.garage.historicalService(groupId, visit.itemId, sourceId, ctl.signal);
      if (ctl.signal.aborted || !panelIsCurrent() || readDetails.value !== visit) return;
      if (result.error || result.data.id !== sourceId || result.data.itemId !== visit.itemId) {
        detailsError.value = t("service_log.load_error");
        return;
      }
      readParent.value = visit;
      readDetails.value = result.data;
      await nextTick();
      detailsHeading.value?.focus();
    } catch {
      if (!ctl.signal.aborted && panelIsCurrent()) detailsError.value = t("service_log.load_error");
    } finally {
      if (!ctl.signal.aborted) busy.value = false;
    }
  }

  /** Opens the historical evidence that a reconciled visit retains. */
  async function openSource(visitId: string, event?: Event) {
    await openVisit(visitId, event);
    if (readVisit.value?.id === visitId) await showHistoricalSource();
  }

  async function backToVisit() {
    if (!readParent.value) return;
    readDetails.value = readParent.value;
    readParent.value = undefined;
    detailsError.value = "";
    await nextTick();
    detailsHeading.value?.focus();
  }

  async function editDetails() {
    const record = readDetails.value;
    const groupId = tenant.value;
    if (!record || !groupId || !editableDetails.value || busy.value) return;
    const request = ++editorRequest;
    const ctl = new AbortController();
    detailLoad?.abort();
    detailLoad = ctl;
    const current = () => !ctl.signal.aborted && request === editorRequest && panelIsCurrent() && editableDetails.value;
    detailsError.value = "";
    detailsRetry.value = false;
    busy.value = true;
    try {
      const result = await ("date" in record
        ? api.garage.serviceVisit(groupId, record.itemId, record.id, ctl.signal)
        : api.garage.historicalService(groupId, record.itemId, record.id, ctl.signal));
      if (!current()) return;
      if (result.error || result.data.id !== record.id || result.data.itemId !== record.itemId) throw new Error();
      const fresh = result.data;
      readDetails.value = fresh;
      if (!editableDetails.value) return;
      if (!(await prepare(request)) || !current()) {
        if (current()) throw new Error();
        return;
      }
      busy.value = true;
      if ("date" in fresh) {
        if (fresh.invoiceId) {
          const invoice = await api.garage.serviceInvoice(groupId, fresh.invoiceId, ctl.signal);
          if (!current()) return;
          if (
            invoice.error ||
            invoice.data.id !== fresh.invoiceId ||
            !invoice.data.visits.some(row => row.id === fresh.id && row.itemId === fresh.itemId)
          )
            throw new Error();
          editInvoice.value = invoice.data;
          mode.value = "invoice";
        } else {
          editVisit.value = fresh;
          mode.value = "visit";
        }
      } else {
        editHistory.value = fresh;
        mode.value = "history";
      }
    } catch {
      if (current()) {
        error.value = "";
        detailsError.value = t("service_log.load_error");
        detailsRetry.value = true;
      }
    } finally {
      if (!ctl.signal.aborted && request === editorRequest) busy.value = false;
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
      if (props.vehicle) await focusEditor();
    } else return "retry";
  }

  async function openReconciliation(id: string) {
    if (!canWrite.value || !tenant.value || !props.itemId) return;
    close();
    error.value = "";
    const request = editorRequest;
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
      !canWrite.value
    )
      return;
    if (result.error) {
      error.value = t("service_log.load_error");
      return;
    }
    reconcile.value = result.data;
    exactDate.value = result.data.precision === "day" ? (result.data.dateFrom ?? "") : "";
    if (props.vehicle) await focusEditor();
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
    const request = editorRequest;
    busy.value = true;
    const result = await api.garage.reconcileHistoricalService(groupId, itemId, source.id, {
      date: exactDate.value,
      requestKey: crypto.randomUUID(),
      expectedRevision: source.revision,
    });
    if (request === editorRequest) busy.value = false;
    if (
      !panelIsCurrent() ||
      tenant.value !== groupId ||
      session.value !== user ||
      props.itemId !== itemId ||
      readOnly.value
    )
      return;
    if (reconcile.value !== source) {
      // The user went on to another record, which stays open. The lists still have to follow.
      if (!result.error) emit("changed");
    } else if (result.error) error.value = (result.data as { error?: string })?.error || t("service_log.save_error");
    else await changed();
  }

  async function removeRecord(kind: "visit" | "history") {
    const itemId = props.itemId;
    const groupId = tenant.value;
    const user = session.value;
    const record = kind === "visit" ? editVisit.value : editHistory.value;
    if (!itemId || !groupId || !record || !canWrite.value) return;
    const sameItem = () =>
      panelIsCurrent() &&
      tenant.value === groupId &&
      session.value === user &&
      props.itemId === itemId &&
      !readOnly.value;
    const sameContext = () => sameItem() && (kind === "visit" ? editVisit.value : editHistory.value) === record;
    const answer = await confirm.open({
      title: t("service_log.delete_record"),
      message: t("service_log.delete_confirm"),
      tone: "destructive",
    });
    if (answer.isCanceled || !sameContext()) return;
    const command = {
      requestKey: crypto.randomUUID(),
      expectedRevision: record.revision,
    };
    const result = await (kind === "visit"
      ? api.garage.deleteServiceVisit(groupId, itemId, record.id, command)
      : api.garage.deleteHistoricalService(groupId, itemId, record.id, command));
    if (!sameContext()) {
      if (sameItem() && !result.error) emit("changed");
      return;
    }
    if (result.error) error.value = t("service_log.save_error");
    else await changed();
  }

  async function undoReconciliation() {
    const itemId = props.itemId;
    const groupId = tenant.value;
    const user = session.value;
    const visit = readVisit.value;
    const sourceId = visit?.sourceHistoryId;
    if (busy.value || !itemId || !groupId || !sourceId || !canWrite.value) return;
    const request = editorRequest;
    const sameItem = () =>
      panelIsCurrent() &&
      canWrite.value &&
      tenant.value === groupId &&
      session.value === user &&
      props.itemId === itemId &&
      !readOnly.value;
    const sameContext = () => sameItem() && readVisit.value === visit;
    detailsError.value = "";
    detailsRetry.value = false;
    busy.value = true;
    try {
      const answer = await confirm.open({
        title: t("service_log.undo_reconciliation"),
        message: t("service_log.undo_confirm"),
        tone: "destructive",
      });
      if (answer.isCanceled || !sameContext()) return;
      const source = await api.garage.historicalService(groupId, itemId, sourceId);
      if (!sameContext()) return;
      if (source.error) {
        detailsError.value = t("service_log.load_error");
        return;
      }
      const result = await api.garage.undoServiceReconciliation(groupId, itemId, sourceId, {
        requestKey: crypto.randomUUID(),
        expectedRevision: source.data.revision,
      });
      if (!sameContext()) {
        if (sameItem() && !result.error) emit("changed");
        return;
      }
      if (result.error) detailsError.value = t("service_log.save_error");
      else await changed();
    } catch {
      if (sameContext()) detailsError.value = t("service_log.save_error");
    } finally {
      if (request === editorRequest) busy.value = false;
    }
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

  defineExpose({
    add,
    enrich,
    openVisit,
    openDetails,
    openSource,
    openAppointment,
    openReconciliation,
    canWrite,
    /** Something is being read or saved here, and starting another record would close it. */
    busy: computed(() => busy.value || !!form.value?.busy),
    active: computed(() => history.value?.lifecycle === GarageLifecycle.Active),
    /** A record can be opened. A form that is saving stays, so that it can show why it failed. */
    ready: computed(() => !!history.value && !loading.value && !form.value?.busy),
  });
</script>

<template>
  <section v-if="!maintenance || itemId || records.length" class="space-y-4 rounded-lg border bg-card p-4 sm:p-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 ref="sectionHeading" tabindex="-1" class="text-lg font-semibold">
        {{ t("service_log.heading") }}
      </h2>
      <div v-if="itemId && canWrite && !vehicle" class="flex flex-wrap gap-2">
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
    <p v-if="readOnly" class="text-sm text-muted-foreground">
      {{ t("service_log.offline") }}
    </p>
    <p v-else-if="loading && !vehicle" aria-live="polite" class="text-sm text-muted-foreground">
      {{ t("service_log.loading") }}
    </p>
    <p v-if="error" role="alert" class="text-sm text-destructive">
      {{ error }}
    </p>
    <Button v-if="retryRecord && error" variant="outline" :disabled="busy" @click="openRequestedRecord">{{
      t("global.retry")
    }}</Button>
    <Button v-else-if="error && !history && !loading" size="sm" variant="outline" @click="load()">{{
      t("global.retry")
    }}</Button>
    <Teleport :to="directoryTarget" :disabled="!directoryTarget || mode !== 'directory'">
      <div v-if="itemId && history && canWrite && mode" ref="editorRegion" tabindex="-1" class="space-y-2 outline-none">
        <ServiceDirectory
          v-if="mode === 'directory'"
          :key="editorKey"
          :item-id="itemId"
          :group-id="history.groupId"
          :providers="providers"
          :roles="roles"
          :operations="operations"
          @close="cancelEdit"
          @saved="changed"
        />
        <ServiceInvoiceForm
          v-else-if="mode === 'invoice'"
          ref="form"
          :key="`${editorKey}:${editInvoice?.id ?? 'new'}`"
          :group-id="history.groupId"
          :item-id="itemId"
          :currency="history.currency"
          :exponent="currencyDigits"
          :today="latestDay"
          :providers="providers"
          :attachments="attachments"
          :invoice="editInvoice"
          @close="cancelEdit"
          @saved="changed"
        />
        <template v-else>
          <ServiceEditor
            ref="form"
            :key="`${editorKey}:${editVisit?.id ?? editHistory?.id ?? editAppointment?.id ?? legacyEntry?.id ?? 'new'}`"
            :item-id="itemId"
            :group-id="history.groupId"
            :today="latestDay"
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
            @close="cancelEdit"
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
      </div>
    </Teleport>
    <DialogRoot :open="!!readDetails && !mode" @update:open="value => !value && dismissEditor()">
      <DialogContent
        disable-close
        class="flex max-h-[min(90dvh,56rem)] w-[calc(100%-1rem)] max-w-3xl flex-col gap-0 overflow-hidden rounded-lg p-0"
        @open-auto-focus.prevent="detailsHeading?.focus()"
        @close-auto-focus="restoreDetailsFocus"
        @pointer-down-outside="keepDetailsOpen"
        @interact-outside="keepDetailsOpen"
        @escape-key-down="keepDetailsOpen"
      >
        <template v-if="readDetails && history">
          <header class="flex shrink-0 flex-wrap items-start justify-between gap-3 border-b p-4 sm:px-6">
            <div class="min-w-0 flex-1">
              <DialogDescription class="text-sm text-muted-foreground">
                {{ t("date" in readDetails ? "service_log.visit" : "service_log.historical") }}
              </DialogDescription>
              <DialogTitle as-child>
                <h3 ref="detailsHeading" tabindex="-1" class="break-words text-xl font-semibold">
                  {{ readDetails.title }}
                </h3>
              </DialogTitle>
            </div>
            <div class="flex gap-1">
              <Button v-if="editableDetails" v-write-guard size="sm" :disabled="busy" @click="editDetails">
                {{ t("global.edit") }}
              </Button>
              <Button size="sm" variant="ghost" @click="dismissEditor">{{ t("global.close") }}</Button>
            </div>
          </header>
          <div class="min-h-0 overflow-y-auto overscroll-contain p-4 sm:px-6">
            <div v-if="detailsError" class="mb-4 flex flex-wrap items-center gap-2">
              <p role="alert" class="text-sm text-destructive">
                {{ detailsError }}
              </p>
              <Button v-if="detailsRetry && editableDetails" size="sm" variant="outline" @click="editDetails">
                {{ t("global.retry") }}
              </Button>
            </div>
            <ServiceRecordDetails
              :record="readDetails"
              :group-id="history.groupId"
              :currency="history.currency"
              :exponent="currencyDigits"
            />
            <div v-if="readVisit?.sourceHistoryId || readParent" class="mt-4 space-y-2 border-t pt-4">
              <p v-if="readVisit?.sourceHistoryId" class="text-sm">
                {{ t("service_log.reconciled_notice") }}
              </p>
              <div class="flex flex-wrap gap-2">
                <Button
                  v-if="readVisit?.sourceHistoryId"
                  size="sm"
                  variant="outline"
                  :disabled="busy"
                  @click="showHistoricalSource"
                >
                  {{ t("service_log.history_evidence") }}
                </Button>
                <Button
                  v-if="readVisit?.sourceHistoryId && canWrite"
                  v-write-guard
                  size="sm"
                  variant="outline"
                  :disabled="busy"
                  @click="undoReconciliation"
                >
                  {{ t("service_log.undo_reconciliation") }}
                </Button>
                <Button v-if="readParent" size="sm" variant="outline" @click="backToVisit">
                  {{ t("service_log.back_to_visit") }}
                </Button>
              </div>
            </div>
          </div>
        </template>
      </DialogContent>
    </DialogRoot>
    <form
      v-if="reconcile && history && canWrite"
      class="flex flex-wrap items-end gap-3 rounded border p-3"
      @submit.prevent="saveExactDate()"
    >
      <label class="grid gap-1"
        >{{ t("service_log.exact_date") }}
        <input
          ref="exactDateInput"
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
    <slot />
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
              {{ record.day }}
              <span v-if="record.visit?.providerName">· {{ record.visit.providerName }}</span>
            </p>
          </div>
          <div v-if="itemId" class="flex flex-wrap gap-2">
            <Button size="sm" variant="outline" @click="openDetails(record.id, !!record.visit, $event)">
              {{ t("service_log.details") }}
            </Button>
            <Button
              v-if="canWrite && record.source"
              v-write-guard
              size="sm"
              variant="outline"
              @click="openReconciliation(record.id)"
            >
              {{ t("service_log.reconcile") }}
            </Button>
          </div>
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
