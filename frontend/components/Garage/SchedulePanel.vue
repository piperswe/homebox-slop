<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { useI18n } from "vue-i18n";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import { Button } from "~/components/ui/button";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Input } from "~/components/ui/input";
  import CatalogPanel from "~/components/Garage/CatalogPanel.vue";
  import ScheduleStatusList from "~/components/Garage/ScheduleStatusList.vue";
  import ServiceStatusOverview from "~/components/Garage/ServiceStatusOverview.vue";
  import AppointmentsPanel from "~/components/Garage/AppointmentsPanel.vue";
  import ScheduleRuleForm from "~/components/Garage/ScheduleRuleForm.vue";
  import ScheduleContextForm from "~/components/Garage/ScheduleContextForm.vue";
  import ScheduleConditionForm from "~/components/Garage/ScheduleConditionForm.vue";
  import {
    GarageServiceDecisionKind,
    GarageServicePlanBasis,
    type GarageServiceOccurrenceKey,
    type GarageServicePlanProgress,
    type MaintenanceEntryWithDetails,
    type MeterList,
    type ScheduleConditionView,
    type ScheduleContextView,
    type ScheduleDecisionUpdate,
    type SchedulePlanUpdate,
    type SchedulePlanView,
    type ScheduleRuleUpdate,
    type ScheduleRuleView,
    type ServiceHistoryPage,
    type ServiceOperation,
    type ServiceRole,
    type ServiceScheduleSnapshot,
  } from "~/lib/api/types/data-contracts";
  import {
    initialScheduleLimit,
    validScheduleInteger,
    scheduleConditionDraft,
    scheduleContextDraft,
    schedulePlanDraft,
    scheduleRuleDraft,
    wholeItemRole,
    type ScheduleConditionDraft,
    type ScheduleContextDraft,
  } from "~/lib/garage-schedules";
  import { schedulePlanLabels, serviceStatusKey } from "~/lib/garage-service-status";
  import { withReason } from "~/lib/request-error";

  const emit = defineEmits<{ changed: []; logOutdated: [] }>();
  const props = defineProps<{
    itemId: string;
    /**
     * Lays the vehicle's Service tab out as upcoming work, history and setup. The tab
     * passes its own upcoming tasks and history as slots, and starts new records from its menu.
     */
    vehicle?: boolean;
    log?: { readAt: number; today: string; log: MaintenanceEntryWithDetails[] };
  }>();
  const slots = defineSlots<{
    add?: () => unknown;
    tasks?: () => unknown;
    history?: () => unknown;
    setup?: () => unknown;
  }>();
  const { t, locale } = useI18n();
  const api = useUserApi();
  const readMeters = useDetailMeters();
  const confirm = useConfirm();
  const { tenant, session, readOnly } = useGarageContext();
  const data = shallowRef<ServiceScheduleSnapshot>();
  const dataReadAt = ref(-Infinity);
  const askedAt = ref(-Infinity);
  const meters = shallowRef<MeterList>();
  const operations = shallowRef<ServiceOperation[]>([]);
  const roles = shallowRef<ServiceRole[]>([]);
  const history = shallowRef<ServiceHistoryPage>();
  const historyLoading = ref(false);
  const historyError = ref(false);
  /** Whether older work can be read. A reload leaves it as it was until it has an answer. */
  const moreWork = ref(false);
  watch(history, page => {
    if (page) moreWork.value = !!(page.nextVisit || page.nextHistorical);
  });
  const loading = ref(false);
  const loadError = ref(false);
  const busy = ref(false);
  const error = ref("");
  /** What went wrong with the service that is being edited. It is said in its form. */
  const occurrenceError = ref("");
  const planFilter = ref("");
  const basisOptions = computed(() =>
    Object.values(GarageServicePlanBasis).map(basis => ({
      value: basis,
      label: t(`garage.schedules.basis.${basis}`),
    }))
  );
  const canWrite = computed(() => !!data.value?.canWrite && !readOnly.value);
  const plans = computed(() =>
    (data.value?.plans ?? []).filter(
      plan => data.value?.projectionLimited || !planFilter.value || plan.id === planFilter.value
    )
  );
  const statuses = computed(() =>
    (data.value?.statuses ?? []).filter(
      status =>
        plans.value.some(plan => plan.id === status.planId) ||
        // The filter does not take away an editor and what it says.
        (occurrence.value && serviceStatusKey(status) === serviceStatusKey(occurrence.value))
    )
  );
  // Off the vehicle's tab, the panel also names what a failed load left out.
  const shown = computed(() => !props.vehicle || !!data.value?.enabled);
  /** On a wide screen the services take no height from the tasks, so that the history stays in view. */
  const sideBySide = computed(() => !!props.vehicle && !!statuses.value.length && !data.value?.projectionLimited);
  const catalog = ref<InstanceType<typeof CatalogPanel>>();
  const appointments = ref<InstanceType<typeof AppointmentsPanel>>();
  const setup = ref<HTMLElement>();
  const setupOpen = ref(false);
  const errorInSetup = ref(false);
  /** Setup is closed until one of its commands is used. An error is then shown there too. */
  function openSetup() {
    setupOpen.value = true;
    errorInSetup.value = props.vehicle;
  }
  const catalogProps = computed(
    () =>
      data.value?.enabled &&
      !data.value.projectionLimited && {
        itemId: props.itemId,
        data: data.value,
        meters: meters.value?.meters ?? [],
        roles: roles.value,
        operations: operations.value,
        canWrite: canWrite.value,
        vehicle: props.vehicle,
      }
  );
  const planNames = computed(() =>
    schedulePlanLabels(data.value?.plans ?? [], plan => [...planFacts(plan), ...planExtent(plan)])
  );
  const planOptions = computed(() =>
    (data.value?.plans ?? []).map(plan => ({ value: plan.id, label: planNames.value[plan.id]! }))
  );
  watch(planOptions, options => {
    if (!options.some(option => option.value === planFilter.value)) planFilter.value = "";
  });
  /** A rule is added to a plan of a kind, also when its name is the only one. */
  const rulePlanOptions = computed(() => {
    const labels = schedulePlanLabels(data.value?.plans ?? [], planExtent, plan =>
      [plan.name, ...planFacts(plan)].join(" · ")
    );
    return (data.value?.plans ?? []).map(plan => ({ value: plan.id, label: labels[plan.id]! }));
  });
  const ruleNames = computed(() =>
    Object.fromEntries((data.value?.plans ?? []).flatMap(plan => plan.rules.map(rule => [rule.id, rule.name])))
  );
  const roleNames = computed(() => Object.fromEntries(roles.value.map(role => [role.id, role.name])));
  const contextNames = computed(() =>
    Object.fromEntries((data.value?.contexts ?? []).map(context => [context.id, context.name]))
  );

  /** What tells plans of the same name apart. */
  function planFacts(plan: SchedulePlanView) {
    return [
      t(`garage.schedules.basis.${plan.basis}`),
      t(plan.enabled ? "garage.schedules.enabled" : "garage.schedules.paused"),
    ];
  }

  /** What is left to tell plans apart that are also of the same kind. */
  function planExtent(plan: SchedulePlanView) {
    const { from, through } = plan;
    return [
      from && through
        ? fmtDateRange(from, through)
        : from
          ? t("garage.schedules.plan_from", { date: fmtDate(from) })
          : through
            ? t("garage.schedules.plan_until", { date: fmtDate(through) })
            : "",
      t("garage.schedules.rules_number", plan.rules.length),
    ];
  }

  const planDraft = ref<SchedulePlanUpdate>();
  const planEditId = ref<string>();
  const clone = shallowRef<SchedulePlanView>();
  const cloneName = ref("");
  const ruleDraft = ref<ScheduleRuleUpdate>();
  const rulePlanId = ref("");
  const ruleEditId = ref<string>();
  const rulePreview = shallowRef<GarageServicePlanProgress[]>();
  const previewRuleNames = shallowRef<Record<string, string>>({});
  const previewPlanNames = shallowRef<Record<string, string>>({});
  const previewContextNames = shallowRef<Record<string, string>>({});
  const revisionsLoading = ref(false);
  const previewLoading = ref(false);
  const revisionHistory = shallowRef<{
    rule: ScheduleRuleView;
    rules: ScheduleRuleView[];
    next: number;
  }>();
  const contextDraft = ref<ScheduleContextDraft>();
  const contextEditId = ref<string>();
  const conditionDraft = ref<ScheduleConditionDraft>();
  const conditionEditId = ref<string>();
  const occurrence = shallowRef<GarageServicePlanProgress>();
  const occurrenceDecision = ref<GarageServiceDecisionKind | "complete">(GarageServiceDecisionKind.ServiceSnooze);
  const decisionOptions = computed(() => {
    const status = occurrence.value;
    if (!status) return [];
    const { ServiceSnooze, ServiceSkip, ServiceClear } = GarageServiceDecisionKind;
    return [
      ...(status.state === "completed"
        ? []
        : [ServiceSnooze, ServiceSkip, ServiceClear].map(value => ({
            value,
            label: t(`garage.schedules.decision.${value}`),
          }))),
      ...(contextNames.value[status.occurrence.contextId]
        ? [{ value: "complete" as const, label: t("garage.schedules.link_work") }]
        : []),
    ];
  });
  const untilDate = ref("");
  const snoozeBy = ref<"date" | "reading">("date");
  const untilMeter = ref("");
  const untilQuantity = ref("");
  const snoozeMeter = computed(() => meters.value?.meters.find(meter => meter.id === untilMeter.value));
  const reason = ref("");
  const lineId = ref("");

  const candidateLines = computed(() => {
    const status = occurrence.value;
    if (!status) return [];
    const context = data.value?.contexts.find(row => row.id === status.occurrence.contextId);
    const earliest = status.window?.earliest || context?.date || "";
    const today = status.completionToday ?? data.value?.today;
    if (!today) return [];
    const latest =
      status.occurrence.phase === "preparation" && status.window?.latest && status.window.latest < today
        ? status.window.latest
        : today;
    return [...(history.value?.visits ?? []), ...(history.value?.historical ?? [])].flatMap(visit => {
      const from = "date" in visit ? visit.date : visit.confidence === "verified" ? visit.dateFrom : undefined;
      const through = "date" in visit ? visit.date : visit.dateTo;
      if (!from || !through || from < earliest || (latest && through > latest)) return [];
      return visit.lines
        .filter(
          line =>
            line.operationKey === status.target.operation &&
            line.definition.effect === status.target.effect &&
            (line.roleId || wholeItemRole) === status.target.roleId
        )
        .map(line => ({
          id: line.id,
          label: `${from} · ${visit.title}`,
        }));
    });
  });

  let requests: AbortController | undefined;
  let readRequest: AbortController | undefined;
  let previewRequest: AbortController | undefined;
  let revisionRequest: AbortController | undefined;
  function clearPreview() {
    previewRequest?.abort();
    previewRequest = undefined;
    previewLoading.value = false;
    rulePreview.value = undefined;
  }
  function closeRevisions() {
    revisionRequest?.abort();
    revisionRequest = undefined;
    revisionsLoading.value = false;
    revisionHistory.value = undefined;
  }
  watch([ruleDraft, rulePlanId], clearPreview, { deep: true, flush: "sync" });
  const finishedCursor = "ffffffff-ffff-ffff-ffff-ffffffffffff";
  const editor = ref(0);
  /** The editor whose draft is being saved. Another one can be opened meanwhile. */
  const saving = ref<number>();
  /** The request has the draft as it was sent, so a change would be lost. */
  const savingDraft = computed(() => saving.value === editor.value);
  function closeEditors() {
    editor.value++;
    planDraft.value = undefined;
    clone.value = undefined;
    ruleDraft.value = undefined;
    clearPreview();
    closeRevisions();
    contextDraft.value = undefined;
    conditionDraft.value = undefined;
    occurrence.value = undefined;
    error.value = "";
    occurrenceError.value = "";
  }

  function clearLoadedState() {
    requests?.abort();
    requests = new AbortController();
    data.value = undefined;
    meters.value = undefined;
    operations.value = [];
    roles.value = [];
    history.value = undefined;
    moreWork.value = false;
    historyLoading.value = false;
    historyError.value = false;
    busy.value = false;
    closeEditors();
  }

  function resetScope() {
    clearLoadedState();
    return load();
  }

  async function load() {
    readRequest?.abort();
    const controller = new AbortController();
    readRequest = controller;
    historyLoading.value = false;
    loading.value = false;
    loadError.value = false;
    const groupId = tenant.value;
    const itemId = props.itemId;
    if (!groupId || !session.value || readOnly.value || !itemId) return true;
    loading.value = true;
    const startedAt = performance.now();
    askedAt.value = startedAt;
    try {
      const result = await garageRequest(
        api.garage.serviceSchedules(groupId, itemId, controller.signal),
        controller.signal
      );
      if (!result || readRequest !== controller) return true;
      if (result.error) {
        if (result.status === 404 || result.status === 409) clearLoadedState();
        else loadError.value = true;
        // Keep previously loaded history and the editor together on a
        // transient refresh failure; inaccessible resources are cleared.
        return false;
      }
      if (result.data.groupId !== groupId || result.data.itemId !== itemId) {
        loadError.value = true;
        return false;
      }
      data.value = result.data;
      dataReadAt.value = startedAt;
      clearPreview();
      refreshOccurrence(result.data.statuses);
      history.value = undefined;
      historyError.value = false;
      if (!result.data.enabled || result.data.projectionLimited) {
        // An event can still be shortened to get back within the limit.
        if (!result.data.enabled || !contextDraft.value || !contextEditId.value) closeEditors();
        return true;
      }
      const results = await Promise.all([loadReferences(groupId, itemId, controller.signal), loadHistory(true)]);
      return readRequest !== controller || results.every(Boolean);
    } catch {
      if (readRequest !== controller || controller.signal.aborted) return true;
      loadError.value = true;
      return false;
    } finally {
      if (readRequest === controller) loading.value = false;
    }
  }

  async function loadReferences(groupId: string, itemId: string, signal: AbortSignal) {
    const refs = await garageRequest(
      Promise.all([
        api.garage.serviceOperations(groupId, itemId, signal),
        api.garage.equipmentRoles(groupId, itemId, signal),
        loadMeterChoices(groupId, itemId, signal),
      ]),
      signal
    );
    if (!refs || signal.aborted) return true;
    if (!refs[0].error) operations.value = refs[0].data;
    if (!refs[1].error) roles.value = refs[1].data;
    if (refs[2]) meters.value = refs[2];
    const success = !refs[0].error && !refs[1].error && !!refs[2];
    if (!success) loadError.value = true;
    return success;
  }

  async function loadMeterChoices(groupId: string, itemId: string, signal: AbortSignal) {
    const first = await readMeters(groupId, itemId, null, signal);
    if (signal.aborted || first.error || first.data.groupId !== groupId || first.data.entityId !== itemId) return;
    const choices = [...first.data.meters];
    let cursor = first.data.nextCursor;
    const seen = new Set<string>();
    while (cursor) {
      if (seen.has(cursor)) return;
      seen.add(cursor);
      const page = await readMeters(groupId, itemId, cursor, signal);
      if (signal.aborted || page.error || page.data.groupId !== groupId || page.data.entityId !== itemId) return;
      choices.push(...page.data.meters);
      cursor = page.data.nextCursor;
    }
    return { ...first.data, meters: choices, nextCursor: null };
  }

  function appendRecords<T extends { id: string }>(previous: T[], next: T[]) {
    return [...new Map([...previous, ...next].map(record => [record.id, record])).values()];
  }

  async function loadHistory(freshSnapshot = false) {
    // During a snapshot reload the old page is intentionally retained for
    // coherent error recovery; do not start pagination from that old cursor.
    if (loading.value && !freshSnapshot) return true;
    const controller = readRequest;
    const groupId = tenant.value;
    const itemId = props.itemId;
    const prior = history.value;
    if (
      !controller ||
      !groupId ||
      !itemId ||
      historyLoading.value ||
      (prior && !prior.nextVisit && !prior.nextHistorical)
    )
      return true;
    const params = prior
      ? { cursor: prior.nextVisit || finishedCursor, historicalCursor: prior.nextHistorical || finishedCursor }
      : {};
    historyLoading.value = true;
    historyError.value = false;
    try {
      const result = await garageRequest(
        api.garage.serviceHistory(groupId, itemId, params, controller.signal),
        controller.signal
      );
      if (!result || readRequest !== controller) return true;
      if (result.error || result.data.groupId !== groupId || result.data.itemId !== itemId) {
        historyError.value = true;
        return false;
      }
      const page = result.data;
      history.value = prior
        ? {
            ...page,
            visits: prior.nextVisit ? appendRecords(prior.visits, page.visits) : prior.visits,
            historical: prior.nextHistorical ? appendRecords(prior.historical, page.historical) : prior.historical,
            nextVisit: prior.nextVisit && page.nextVisit !== prior.nextVisit ? page.nextVisit : null,
            nextHistorical:
              prior.nextHistorical && page.nextHistorical !== prior.nextHistorical ? page.nextHistorical : null,
          }
        : page;
      return true;
    } catch {
      if (readRequest !== controller || controller.signal.aborted) return true;
      historyError.value = true;
      return false;
    } finally {
      if (readRequest === controller) historyLoading.value = false;
    }
  }

  function refreshOccurrence(current: GarageServicePlanProgress[]) {
    const previous = occurrence.value;
    if (!previous) return;
    const selected = previous.occurrence;
    const next = current.find(
      ({ occurrence: key }) =>
        key.revisionId === selected.revisionId &&
        key.anchorId === selected.anchorId &&
        key.slot === selected.slot &&
        key.contextId === selected.contextId &&
        key.phase === selected.phase &&
        key.session === selected.session
    );
    if (
      !next ||
      next.applicabilityReview ||
      next.state === "cancelled" ||
      (next.state === "completed" && (!next.checklistLinkId || next.checklistLinkId === wholeItemRole))
    ) {
      occurrence.value = undefined;
      return;
    }
    occurrence.value = next;
    if (next.state === "completed") occurrenceDecision.value = "complete";
    else if (previous.state === "completed") {
      occurrenceDecision.value = GarageServiceDecisionKind.ServiceSnooze;
      lineId.value = "";
    }
  }

  watch([tenant, session, readOnly, () => props.itemId], () => void resetScope(), { immediate: true, flush: "sync" });
  onPageRefresh(async () => {
    if (!(await load())) throw new Error("Schedule refresh failed");
  });
  onScopeDispose(() => {
    requests?.abort();
    readRequest?.abort();
    clearPreview();
    closeRevisions();
  });
  /**
   * Runs a command of the vehicle's menu, and moves the focus to the editor it opens. The
   * same command again returns to the draft, unless that one is being saved.
   */
  async function openInSetup(drafted: boolean, open: () => void) {
    openSetup();
    if (!drafted || savingDraft.value) open();
    await nextTick();
    const field = setup.value?.querySelector<HTMLElement>(
      "[data-setup-editor] :is(input, select, textarea, [role='combobox']):not([aria-hidden])"
    );
    // The user can have closed the list that the editor is in.
    for (let list = field?.closest("details"); list; list = list.parentElement?.closest("details")) list.open = true;
    field?.focus();
  }
  const canAdd = computed(() => !!data.value?.enabled && canWrite.value && !data.value.projectionLimited);
  defineExpose({
    refresh: load,
    canAdd,
    canBrowse: computed(() => !!catalogProps.value),
    enabled: computed(() => !!data.value?.enabled),
    limited: computed(() => !!data.value?.projectionLimited),
    hasPlans: computed(() => !!data.value?.plans.length),
    canBook: computed(() => !!appointments.value?.canBook),
    rescheduling: computed(() => !!appointments.value?.rescheduling),
    shownAppointments: computed(() => appointments.value?.shown),
    openSetup,
    addPlan: () => openInSetup(!!planDraft.value && !planEditId.value, () => editPlan()),
    addRule: () => {
      const list = data.value?.plans ?? [];
      const plan = list.find(row => row.enabled) ?? list[0];
      return plan && openInSetup(!!ruleDraft.value && !ruleEditId.value, () => editRule(plan));
    },
    addEvent: () => openInSetup(!!contextDraft.value && !contextEditId.value, () => editContext()),
    addCondition: () => openInSetup(!!conditionDraft.value && !conditionEditId.value, () => editCondition()),
    async findRecommendations() {
      openSetup();
      await nextTick();
      return catalog.value?.show();
    },
    book: () => appointments.value?.book(),
  });

  async function run<T>(
    action: (tenant: string, item: string, signal: AbortSignal) => Promise<{ error: boolean; data: T }>,
    onSuccess: (data: T) => void | Promise<void>,
    onFailure = (message: string) => {
      error.value = message;
    }
  ) {
    const groupId = tenant.value;
    const scope = requests;
    if (!groupId || data.value?.groupId !== groupId || !scope || busy.value || !canWrite.value) return;
    busy.value = true;
    error.value = "";
    occurrenceError.value = "";
    let response;
    try {
      response = await garageRequest(action(groupId, props.itemId, scope.signal), scope.signal);
    } catch {
      if (!scope.signal.aborted) onFailure(t("garage.schedules.save_error"));
    } finally {
      if (scope === requests) busy.value = false;
    }
    if (scope.signal.aborted) return;
    if (!response) return;
    if (response.error) {
      onFailure(withReason(t("garage.schedules.save_error"), response.data));
      return;
    }
    await onSuccess(response.data);
  }

  function draftName() {
    const service = occurrence.value;
    if (service) return ruleNames.value[service.ruleId] || service.ruleName;
    return (
      planDraft.value?.name || (clone.value && cloneName.value) || ruleDraft.value?.name || contextDraft.value?.name
    );
  }

  function editorIsAbout(id: string) {
    return [
      planDraft.value && planEditId.value,
      clone.value?.id,
      ruleDraft.value && rulePlanId.value,
      contextDraft.value && contextEditId.value,
      conditionDraft.value && conditionEditId.value,
    ].includes(id);
  }

  async function saved<T>(
    action: (tenant: string, item: string, signal: AbortSignal) => Promise<{ error: boolean; data: T }>,
    /** The record that a command outside the editors changes. Only an editor about it is closed. */
    subject?: string
  ) {
    if (busy.value) return;
    const opened = editor.value;
    const name = draftName();
    const service = !subject && !!occurrence.value;
    if (!subject) saving.value = opened;
    try {
      return await run(
        action,
        async () => {
          // Another editor can have been opened while this one was saving.
          if (subject ? editorIsAbout(subject) : opened === editor.value) closeEditors();
          else if (subject) closeRevisions();
          emit("changed");
          await load();
        },
        message => {
          if (subject || opened === editor.value) {
            if (service && occurrence.value) occurrenceError.value = message;
            else error.value = message;
            return;
          }
          // Its form is gone, so the message names it and stands apart from the other form.
          errorInSetup.value = false;
          error.value = name ? `${name}: ${message}` : message;
        }
      );
    } finally {
      if (!subject && saving.value === opened) saving.value = undefined;
    }
  }

  // Retain only unacknowledged one-shot commands for the current request
  // scope. An identical retry must replay a possibly committed mutation;
  // a newly acknowledged command or a different payload gets its own key.
  const oneShotRequests = new WeakMap<AbortController, Map<string, { fingerprint: string; requestKey: string }>>();
  function mutableOccurrenceSlot(operation: string, key: GarageServiceOccurrenceKey) {
    return JSON.stringify([operation, key.revisionId, key.anchorId, key.slot, key.contextId, key.phase, key.session]);
  }
  function saveOneShot<P extends object, T>(
    operation: string,
    payload: P,
    action: (
      groupId: string,
      itemId: string,
      body: P & { requestKey: string },
      signal: AbortSignal
    ) => Promise<{ error: boolean; data: T }>,
    mutableSlot?: string,
    subject?: string
  ) {
    const scope = requests;
    if (!scope || scope.signal.aborted) return;
    const fingerprint = JSON.stringify([operation, payload]);
    const slot = mutableSlot ?? fingerprint;
    return saved(async (groupId, itemId, signal) => {
      let pending = oneShotRequests.get(scope);
      if (!pending) {
        pending = new Map();
        oneShotRequests.set(scope, pending);
      }
      const previous = pending.get(slot);
      const requestKey = previous?.fingerprint === fingerprint ? previous.requestKey : crypto.randomUUID();
      // A changed decision or completion supersedes a previous uncertain
      // intent for that same occurrence. Returning to its old payload later
      // must apply a new command, not replay the superseded result.
      pending.set(slot, { fingerprint, requestKey });
      const response = await action(groupId, itemId, { ...payload, requestKey }, signal);
      if (!response.error) pending.delete(slot);
      return response;
    }, subject);
  }

  function catalogSaved() {
    emit("changed");
    void load();
  }

  function setupToggled(event: Event) {
    // The lists inside are details too, but toggle does not bubble.
    if (props.vehicle) setupOpen.value = (event.target as HTMLDetailsElement).open;
  }

  function editPlan(plan?: SchedulePlanView) {
    openSetup();
    closeEditors();
    planEditId.value = plan?.id;
    planDraft.value = schedulePlanDraft(plan);
  }

  function savePlan() {
    const draft = planDraft.value;
    if (draft)
      return saved((id, item, signal) => api.garage.saveSchedulePlan(id, item, planEditId.value, draft, signal));
  }

  function pausePlan(plan: SchedulePlanView) {
    openSetup();
    const draft = { ...schedulePlanDraft(plan), enabled: false };
    return saved((id, item, signal) => api.garage.saveSchedulePlan(id, item, plan.id, draft, signal), plan.id);
  }

  function editClone(plan: SchedulePlanView) {
    openSetup();
    closeEditors();
    clone.value = plan;
    cloneName.value = t("garage.schedules.copy_name", { name: plan.name });
  }

  function saveClone() {
    const plan = clone.value;
    if (!plan) return;
    return saveOneShot(
      `clone:${plan.id}`,
      { name: cloneName.value, expectedRevision: plan.revision },
      (id, item, body, signal) => api.garage.cloneSchedulePlan(id, item, plan.id, body, signal)
    );
  }

  function editRule(plan: SchedulePlanView, rule?: ScheduleRuleView) {
    openSetup();
    closeEditors();
    rulePlanId.value = plan.id;
    ruleEditId.value = rule?.id;
    ruleDraft.value = scheduleRuleDraft(rule);
  }

  function rulePayload(): ScheduleRuleUpdate | undefined {
    const draft = ruleDraft.value;
    if (!draft) return;
    const isInterval = ["rolling", "fixed", "once"].includes(draft.mode);
    const limits = isInterval
      ? draft.limits.filter(limit => draft.mode !== "once" || !initialScheduleLimit(limit.variant))
      : [];
    if (
      !validScheduleInteger(draft.fixedEarlyDays, 0, 36600) ||
      !validScheduleInteger(draft.taskDays, 0, 36600) ||
      limits.some(
        limit =>
          !validScheduleInteger(limit.months, 0, 1200) ||
          !validScheduleInteger(limit.days, 0, 36600) ||
          !validScheduleInteger(limit.leadDays, 0, 36600) ||
          !validScheduleInteger(limit.sourceMonths, 0, 1200) ||
          !validScheduleInteger(limit.sourceDays, 0, 36600)
      )
    ) {
      error.value = t("garage.schedules.save_error");
      return;
    }
    const amounts = limits.map(limit => Number(inputUsageDecimal(limit.amount, locale.value)));
    if (isInterval && !limits.some((limit, i) => limit.days > 0 || limit.months > 0 || amounts[i]! > 0)) {
      // An amount that is no number is a wrong value, not a missing interval.
      error.value = t(
        amounts.every(amount => amount === 0) ? "garage.schedules.interval_needed" : "garage.schedules.save_error"
      );
      return;
    }
    const baseline = {
      earliest: draft.baseline.earliest || draft.baseline.latest,
      latest: draft.baseline.latest || draft.baseline.earliest,
    };
    return {
      ...draft,
      baseline,
      limits: limits.map(limit => ({
        ...limit,
        amount: inputUsageDecimal(limit.amount, locale.value),
        leadUsage: inputUsageDecimal(limit.leadUsage, locale.value),
        baselineLifetime: inputUsageDecimal(limit.baselineLifetime, locale.value),
        sourceAmount: inputUsageDecimal(limit.sourceAmount, locale.value),
        baselineReadingId: limit.baselineReadingId || undefined,
      })),
      conditionUnit: draft.conditionComparison === "reported_due" ? "" : draft.conditionUnit,
      conditionThreshold:
        draft.conditionComparison === "reported_due" ? "" : inputUsageDecimal(draft.conditionThreshold, locale.value),
      fixedEarlyUsage: inputUsageDecimal(draft.fixedEarlyUsage, locale.value),
    };
  }

  function saveRule() {
    const payload = rulePayload();
    if (payload)
      return saved((id, item, signal) =>
        api.garage.saveScheduleRule(id, item, rulePlanId.value, ruleEditId.value, payload, signal)
      );
  }

  async function previewRule() {
    const draft = rulePayload();
    const group = tenant.value;
    const item = props.itemId;
    const plan = rulePlanId.value;
    const rule = ruleEditId.value;
    if (!draft || !group || !canWrite.value || busy.value || data.value?.groupId !== group) return;
    clearPreview();
    const controller = new AbortController();
    previewRequest = controller;
    previewLoading.value = true;
    error.value = "";
    try {
      const result = await garageRequest(
        api.garage.previewScheduleRule(group, item, plan, rule, draft, controller.signal),
        controller.signal
      );
      if (!result || previewRequest !== controller) return;
      if (result.error || result.data.groupId !== group || result.data.itemId !== item || !result.data.previewRuleId) {
        error.value = t("garage.schedules.save_error");
        return;
      }
      const snapshot = result.data;
      const previewed = snapshot.plans.find(p => p.id === plan)?.rules.find(r => r.id === snapshot.previewRuleId);
      if (!previewed || (rule && previewed.id !== rule)) {
        error.value = t("garage.schedules.save_error");
        return;
      }
      previewRuleNames.value = { [previewed.id]: previewed.name };
      previewPlanNames.value = Object.fromEntries(snapshot.plans.map(p => [p.id, p.name]));
      previewContextNames.value = Object.fromEntries(snapshot.contexts.map(context => [context.id, context.name]));
      rulePreview.value = snapshot.statuses.filter(status => status.ruleId === previewed.id);
    } catch {
      if (previewRequest === controller && !controller.signal.aborted) error.value = t("garage.schedules.save_error");
    } finally {
      if (previewRequest === controller) {
        previewRequest = undefined;
        previewLoading.value = false;
      }
    }
  }

  async function showRevisions(rule: ScheduleRuleView, before?: number) {
    openSetup();
    const group = tenant.value;
    const item = props.itemId;
    if (!group || data.value?.groupId !== group) return;
    if (
      before &&
      (revisionsLoading.value || revisionHistory.value?.rule.id !== rule.id || revisionHistory.value.next !== before)
    )
      return;
    revisionRequest?.abort();
    if (!before) revisionHistory.value = { rule, rules: [], next: 0 };
    const controller = new AbortController();
    revisionRequest = controller;
    revisionsLoading.value = true;
    try {
      const result = await garageRequest(
        api.garage.scheduleRuleRevisions(group, item, rule.planId, rule.id, before, controller.signal),
        controller.signal
      );
      if (!result || revisionRequest !== controller || revisionHistory.value?.rule.id !== rule.id) return;
      if (result.error) {
        error.value = t("garage.load_error");
        return;
      }
      const rows = before ? [...revisionHistory.value.rules, ...result.data.rules] : result.data.rules;
      revisionHistory.value = {
        rule,
        rules: [...new Map(rows.map(row => [row.revisionId, row])).values()],
        next: result.data.nextBefore !== before ? result.data.nextBefore : 0,
      };
    } catch {
      if (revisionRequest === controller && !controller.signal.aborted) error.value = t("garage.load_error");
    } finally {
      if (revisionRequest === controller) {
        revisionRequest = undefined;
        revisionsLoading.value = false;
      }
    }
  }

  function editContext(context?: ScheduleContextView) {
    openSetup();
    closeEditors();
    if (!data.value) return;
    contextEditId.value = context?.id;
    contextDraft.value = scheduleContextDraft(data.value.today, data.value.timeZone, context);
  }

  function saveContext() {
    const draft = contextDraft.value;
    if (!draft) return;
    const generated = !!draft.seriesId && !draft.expectedRevision;
    const name = draft.name.trim();
    if (
      (generated && !validScheduleInteger(draft.occurrence, 2, Number.MAX_SAFE_INTEGER)) ||
      (!generated &&
        (!name ||
          !validScheduleInteger(draft.repeatMonths, 0, 1200) ||
          !validScheduleInteger(draft.repeatDays, 0, 36600) ||
          !validScheduleInteger(draft.sessionCount, 0, draft.kind === "ride" ? 1 : 100) ||
          !validScheduleInteger(draft.sessionsOpened, 0, draft.sessionCount) ||
          !validScheduleInteger(draft.sessionsClosed, 0, draft.sessionsOpened)))
    ) {
      error.value = t("garage.schedules.save_error");
      return;
    }
    const payload = {
      ...draft,
      name,
      distance: inputUsageDecimal(draft.distance, locale.value),
      duration: inputUsageDecimal(draft.duration, locale.value),
    };
    if (generated) {
      Object.assign(payload, {
        finishDate: "",
        repeatMonths: 0,
        repeatDays: 0,
        seriesDate: "",
        sessionCount: 0,
        sessionsOpened: 0,
        sessionsClosed: 0,
        distance: "",
        distanceUnit: "",
        duration: "",
        durationUnit: "",
      });
    }
    return saved((id, item, signal) => api.garage.saveScheduleContext(id, item, contextEditId.value, payload, signal));
  }

  function editCondition(report?: ScheduleConditionView) {
    openSetup();
    closeEditors();
    if (!data.value) return;
    conditionEditId.value = report?.id;
    conditionDraft.value = scheduleConditionDraft(data.value.today, report);
  }

  function saveCondition() {
    const draft = conditionDraft.value;
    if (draft)
      return saved((id, item, signal) =>
        api.garage.saveScheduleCondition(
          id,
          item,
          conditionEditId.value,
          {
            ...draft,
            afterService: !!draft.visitId && draft.afterService,
            value: inputUsageDecimal(draft.value, locale.value),
          },
          signal
        )
      );
  }

  async function remove(resource: "plan" | "events" | "conditions", id: string, revision: number, name: string) {
    openSetup();
    const scope = requests;
    const { isCanceled } = await confirm.open({
      title: t(`confirm.delete_schedule.${resource}`),
      message: t("garage.schedules.confirm_delete", { name }),
      tone: "destructive",
    });
    if (isCanceled || !scope || scope.signal.aborted) return;
    return saveOneShot(
      `delete:${resource}:${id}`,
      { expectedRevision: revision },
      (groupId, itemId, body, signal) => api.garage.deleteScheduleRecord(groupId, itemId, resource, id, body, signal),
      undefined,
      id
    );
  }

  function selectOccurrence(status: GarageServicePlanProgress) {
    errorInSetup.value = false;
    closeEditors();
    occurrence.value = status;
    occurrenceDecision.value = status.state === "completed" ? "complete" : GarageServiceDecisionKind.ServiceSnooze;
    untilDate.value = "";
    snoozeBy.value = "date";
    untilMeter.value = "";
    untilQuantity.value = "";
    reason.value = "";
    lineId.value = "";
  }

  function saveOccurrence() {
    const status = occurrence.value;
    if (!status) return;
    const key = status.occurrence;
    const kind = occurrenceDecision.value;
    if (kind === "complete") {
      if (!candidateLines.value.some(line => line.id === lineId.value)) return;
      return saveOneShot(
        "completion",
        {
          occurrence: key,
          serviceLineId: lineId.value,
          expectedLink:
            status.checklistLinkId && status.checklistLinkId !== wholeItemRole ? status.checklistLinkId : undefined,
        },
        (groupId, itemId, body, signal) => api.garage.linkScheduleCompletion(groupId, itemId, body, signal),
        mutableOccurrenceSlot("completion", key)
      );
    }
    return saveDecision({
      occurrence: key,
      kind,
      reason: kind === "skip" ? reason.value : "",
      untilDate: kind === "snooze" && snoozeBy.value === "date" ? untilDate.value : "",
      untilReading:
        kind === "snooze" && snoozeBy.value === "reading" && snoozeMeter.value
          ? {
              meterId: snoozeMeter.value.id,
              quantity: inputUsageDecimal(untilQuantity.value, locale.value),
              unit: snoozeMeter.value.displayUnit,
            }
          : undefined,
    });
  }

  function saveDecision(payload: Omit<ScheduleDecisionUpdate, "requestKey">, subject?: string) {
    return saveOneShot(
      "decision",
      payload,
      (groupId, itemId, body, signal) => api.garage.applyScheduleDecision(groupId, itemId, body, signal),
      mutableOccurrenceSlot("decision", payload.occurrence),
      subject
    );
  }

  function undoSkip(key: GarageServiceOccurrenceKey) {
    errorInSetup.value = false;
    return saveDecision(
      { occurrence: key, kind: GarageServiceDecisionKind.ServiceClear, reason: "", untilDate: "" },
      key.revisionId
    );
  }
</script>

<template>
  <div
    v-if="vehicle || data?.enabled || loadError || error"
    :class="vehicle ? 'space-y-4' : 'space-y-4 rounded-lg border bg-card p-4'"
    data-testid="service-schedules"
  >
    <section
      class="space-y-4"
      :class="{ 'rounded-lg border bg-card p-4 sm:p-5': vehicle }"
      :data-testid="vehicle ? 'service-upcoming' : undefined"
    >
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2 class="text-lg font-semibold">{{ t(vehicle ? "service_log.upcoming" : "garage.schedules.title") }}</h2>
        <label
          v-if="!vehicle && !data?.projectionLimited && planOptions.length > 1"
          class="flex items-center gap-2 text-sm"
          >{{ t("garage.schedules.filter_plans") }}
          <FormSelect
            v-model="planFilter"
            :options="[{ value: '', label: t('garage.schedules.all_plans') }, ...planOptions]"
          />
        </label>
        <slot name="add" />
      </div>
      <p v-if="error && !errorInSetup" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <div v-if="loadError" class="flex flex-wrap items-center gap-2">
        <p role="alert" class="text-sm text-destructive">{{ t("garage.load_error") }}</p>
        <Button type="button" variant="outline" size="sm" @click="load">{{ t("garage.retry") }}</Button>
      </div>
      <!-- On a reload it takes no room, or the page would move under a pointer that is pressing a button. -->
      <p v-if="loading" role="status" :class="{ 'sr-only': data }">{{ t("global.loading") }}</p>
      <p v-if="data?.projectionLimited" role="alert" class="text-sm text-destructive">
        {{ t("garage.schedules.projection_limited") }}
      </p>
      <CatalogPanel v-if="!vehicle && catalogProps" v-bind="catalogProps" @saved="catalogSaved" />
      <div :class="sideBySide ? 'grid gap-4 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)] xl:gap-6' : 'space-y-4'">
        <template v-if="shown && !data?.projectionLimited">
          <ServiceStatusOverview
            v-if="statuses.length"
            data-testid="service-status"
            :statuses="statuses"
            :upcoming="data?.upcoming ?? []"
            :plan-options="vehicle ? planOptions : undefined"
            :item-id="itemId"
            :plan-names="planNames"
            :rule-names="ruleNames"
            :role-names="roleNames"
            :context-names="contextNames"
            :can-write="canWrite"
            open-single
            :selected="occurrence && serviceStatusKey(occurrence)"
            :saving="!!occurrence && savingDraft"
            @select="selectOccurrence"
            @undo="undoSkip"
          >
            <template #editor>
              <form
                v-if="occurrence"
                :inert="savingDraft"
                class="grid gap-2 rounded border p-3"
                :aria-label="ruleNames[occurrence.ruleId]"
                @submit.prevent="saveOccurrence"
              >
                <p v-if="occurrenceError" role="alert" class="text-sm text-destructive">{{ occurrenceError }}</p>
                <label class="grid gap-1"
                  >{{ t("garage.schedules.action") }}
                  <FormSelect v-model="occurrenceDecision" :options="decisionOptions" />
                </label>
                <template v-if="occurrenceDecision === 'snooze'">
                  <label v-if="meters?.meters.length" class="grid gap-1">
                    {{ t("garage.appointments.snooze_until") }}
                    <FormSelect
                      v-model="snoozeBy"
                      :options="[
                        { value: 'date', label: t('garage.appointments.snooze_day') },
                        { value: 'reading', label: t('garage.appointments.snooze_reading') },
                      ]"
                    />
                  </label>
                  <label v-if="snoozeBy === 'date'" class="grid gap-1">
                    {{ t("garage.schedules.until") }}<Input v-model="untilDate" type="date" required />
                  </label>
                  <template v-else>
                    <label class="grid gap-1">
                      {{ t("service_log.meter") }}
                      <FormSelect
                        v-model="untilMeter"
                        required
                        :options="[
                          { value: '', label: t('garage.appointments.select_meter'), disabled: true },
                          ...(meters?.meters ?? []).map(meter => ({ value: meter.id, label: meter.name })),
                        ]"
                      />
                    </label>
                    <label v-if="snoozeMeter" class="grid gap-1">
                      {{ t("garage.appointments.snooze_total", { unit: snoozeMeter.displayUnit }) }}
                      <Input v-model="untilQuantity" type="text" inputmode="decimal" required />
                    </label>
                  </template>
                </template>
                <label v-if="occurrenceDecision === 'skip'" class="grid gap-1"
                  >{{ t("garage.schedules.reason_label") }}<Input v-model="reason" required maxlength="800"
                /></label>
                <label v-if="occurrenceDecision === 'complete'" class="grid gap-1"
                  >{{ t("garage.schedules.qualifying_work") }}
                  <FormSelect
                    v-model="lineId"
                    required
                    :options="[
                      {
                        value: '',
                        label: t(historyLoading && !history ? 'service_log.loading' : 'garage.schedules.select_work'),
                        disabled: true,
                      },
                      ...candidateLines.map(line => ({ value: line.id, label: line.label })),
                    ]"
                  />
                </label>
                <template v-if="occurrenceDecision === 'complete'">
                  <!-- Out of sight: a line that comes and goes would move the form under the pointer. -->
                  <p v-if="historyLoading" role="status" class="sr-only">
                    {{ t("service_log.loading") }}
                  </p>
                  <p v-if="historyError" role="alert" class="text-sm text-destructive">
                    {{ t("service_log.load_error") }}
                  </p>
                  <Button
                    v-if="historyError || moreWork"
                    type="button"
                    variant="outline"
                    class="w-fit"
                    :disabled="loading || historyLoading"
                    @click="loadHistory()"
                  >
                    {{
                      t(
                        historyLoading
                          ? "service_log.loading"
                          : historyError
                            ? "garage.retry"
                            : "garage.schedules.load_more_work"
                      )
                    }}
                  </Button>
                </template>
                <div class="flex gap-2">
                  <Button
                    type="submit"
                    :disabled="
                      busy || (occurrenceDecision === 'complete' && !candidateLines.some(line => line.id === lineId))
                    "
                    >{{ t("global.save") }}</Button><Button type="button" variant="ghost" @click="closeEditors">{{
                    t("global.cancel")
                  }}</Button>
                </div>
              </form>
            </template>
          </ServiceStatusOverview>
          <div v-else>
            <h3 class="font-semibold">{{ t("garage.schedules.component_status") }}</h3>
            <p class="mt-1 text-sm text-muted-foreground">
              {{ t(vehicle && data?.plans.length ? "garage.schedules.no_plan_status" : "garage.schedules.no_status") }}
            </p>
          </div>
        </template>
        <div
          class="min-w-0 space-y-4"
          :class="{ 'border-t pt-4 xl:border-l xl:border-t-0 xl:pl-6 xl:pt-0': sideBySide }"
        >
          <slot name="tasks" />
          <AppointmentsPanel
            v-if="data?.enabled && session"
            ref="appointments"
            :key="`${session}:${data.groupId}:${itemId}`"
            :item-id="itemId"
            :group-id="data.groupId"
            :today="data.today"
            :statuses="data.statuses"
            :statuses-read-at="dataReadAt"
            :statuses-asked-at="askedAt"
            :statuses-loading="loading"
            :projection-limited="!!data.projectionLimited"
            :role-names="roleNames"
            :can-write="canWrite"
            :vehicle="vehicle"
            :log="log"
            @outdated="what => (what === 'log' ? emit('logOutdated') : void load())"
          />
        </div>
      </div>
    </section>
    <slot name="history" />
    <component
      :is="vehicle ? 'details' : 'div'"
      v-if="shown || slots.setup"
      ref="setup"
      class="space-y-4"
      :class="{ 'rounded-lg border bg-card p-4 sm:p-5': vehicle }"
      :open="vehicle ? setupOpen || !!data?.projectionLimited : undefined"
      :data-testid="vehicle ? 'service-setup' : undefined"
      @toggle="setupToggled"
    >
      <summary v-if="vehicle" class="cursor-pointer">
        <h2 class="inline text-lg font-semibold">{{ t("service_log.setup") }}</h2>
        <span class="mt-1 block text-sm text-muted-foreground">{{ t("service_log.setup_help") }}</span>
      </summary>
      <p v-if="error && errorInSetup" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <template v-if="shown">
        <CatalogPanel v-if="vehicle && catalogProps" ref="catalog" v-bind="catalogProps" @saved="catalogSaved" />
        <details open class="space-y-2">
          <summary class="cursor-pointer font-medium">{{ t("garage.schedules.plans") }}</summary>
          <p v-if="vehicle && !data?.plans.length" class="text-sm text-muted-foreground">
            {{ t("garage.schedules.no_plans") }}
          </p>
          <article v-for="plan in vehicle ? data?.plans : plans" :key="plan.id" class="space-y-2 rounded border p-3">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 class="font-semibold">{{ plan.name }}</h3>
                <p class="text-sm text-muted-foreground">
                  {{ planFacts(plan).join(" · ") }}
                </p>
              </div>
              <div v-if="canWrite" class="flex flex-wrap gap-1">
                <template v-if="!data?.projectionLimited">
                  <Button v-if="!vehicle" size="sm" variant="outline" @click="editRule(plan)">{{
                    t("garage.schedules.add_rule")
                  }}</Button>
                  <Button size="sm" variant="ghost" @click="editPlan(plan)">{{ t("global.edit") }}</Button>
                  <Button size="sm" variant="ghost" @click="editClone(plan)">{{ t("garage.schedules.clone") }}</Button>
                </template>
                <Button v-else-if="plan.enabled" size="sm" variant="outline" @click="pausePlan(plan)">{{
                  t("garage.schedules.pause_plan")
                }}</Button>
                <Button
                  size="sm"
                  variant="destructive-outline"
                  @click="remove('plan', plan.id, plan.revision, plan.name)"
                  >{{ t("global.delete") }}</Button
                >
              </div>
            </div>
            <ul class="divide-y text-sm">
              <li
                v-for="rule in plan.rules"
                :key="rule.id"
                class="flex flex-wrap items-center justify-between gap-2 py-1"
              >
                <div>
                  <span>{{ rule.name }}</span><span class="ml-2 text-muted-foreground"
                    >{{ t(`garage.schedules.mode.${rule.mode}`)
                    }}{{ rule.sourceName ? ` · ${rule.sourceName}` : "" }}</span
                  >
                </div>
                <div class="flex gap-1">
                  <Button v-if="canWrite" size="sm" variant="ghost" @click="editRule(plan, rule)">{{
                    t("global.edit")
                  }}</Button>
                  <Button size="sm" variant="ghost" @click="showRevisions(rule)">{{
                    t("garage.schedules.revisions")
                  }}</Button>
                </div>
              </li>
            </ul>
          </article>
          <Button v-if="canWrite && !vehicle && !data?.projectionLimited" variant="outline" @click="editPlan()">{{
            t("garage.schedules.add_plan")
          }}</Button>
        </details>
        <form
          v-if="planDraft && canWrite"
          data-setup-editor
          :inert="savingDraft"
          class="space-y-2 rounded border p-3"
          @submit.prevent="savePlan"
        >
          <div class="grid gap-2 sm:grid-cols-2">
            <label class="grid gap-1"
              >{{ t("garage.schedules.name") }}<Input v-model="planDraft.name" required maxlength="200"
            /></label>
            <label class="grid gap-1"
              >{{ t("garage.schedules.plan_basis") }}<FormSelect v-model="planDraft.basis" :options="basisOptions"
            /></label>
            <label class="grid gap-1"
              >{{ t("garage.schedules.start_date") }}<Input v-model="planDraft.from" type="date"
            /></label>
            <label class="grid gap-1"
              >{{ t("garage.schedules.end_date") }}<Input v-model="planDraft.through" type="date"
            /></label>
          </div>
          <label class="flex items-center gap-2"
            ><Checkbox v-model="planDraft.enabled" />{{ t("garage.schedules.enabled") }}</label
          >
          <label class="flex items-center gap-2"
            ><Checkbox v-model="planDraft.severeDuty" />{{ t("garage.schedules.severe_duty") }}</label
          >
          <div class="flex gap-2">
            <Button type="submit" :disabled="busy">{{ t("global.save") }}</Button><Button
              type="button"
              variant="ghost"
              @click="closeEditors"
              >{{ t("global.cancel") }}</Button
            >
          </div>
        </form>
        <form
          v-if="clone && canWrite"
          data-setup-editor
          :inert="savingDraft"
          class="space-y-2 rounded border p-3"
          @submit.prevent="saveClone"
        >
          <label class="grid gap-1"
            >{{ t("garage.schedules.clone_name") }}<Input v-model="cloneName" required maxlength="200"
          /></label>
          <div class="flex gap-2">
            <Button type="submit" :disabled="busy">{{ t("garage.schedules.clone") }}</Button><Button
              type="button"
              variant="ghost"
              @click="closeEditors"
              >{{ t("global.cancel") }}</Button
            >
          </div>
        </form>
        <div v-if="ruleDraft && canWrite" data-setup-editor :inert="savingDraft" class="space-y-3">
          <label v-if="vehicle && !ruleEditId && data" class="grid gap-1">
            {{ t("garage.schedules.rule_plan") }}
            <FormSelect v-model="rulePlanId" :options="rulePlanOptions" />
          </label>
          <ScheduleRuleForm
            v-model="ruleDraft"
            :operations="operations"
            :roles="roles"
            :meters="meters"
            :busy="busy || previewLoading"
            @save="saveRule"
            @preview="previewRule"
            @cancel="closeEditors"
          />
        </div>
        <section v-if="rulePreview" class="rounded border p-3" aria-live="polite">
          <h3 class="font-medium">{{ t("garage.schedules.preview_rule") }}</h3>
          <ScheduleStatusList
            :item-id="itemId"
            :statuses="rulePreview"
            :rule-names="previewRuleNames"
            :plan-names="previewPlanNames"
            :role-names="roleNames"
            :context-names="previewContextNames"
            open
          />
        </section>
        <section v-if="revisionHistory" class="space-y-2 rounded border p-3">
          <h3 class="font-medium">{{ revisionHistory.rule.name }} · {{ t("garage.schedules.revisions") }}</h3>
          <ul class="divide-y text-sm">
            <li v-for="rule in revisionHistory.rules" :key="rule.revisionId" class="py-2">
              <p>
                {{ t("garage.schedules.revision", { number: rule.revision }) }} · {{ rule.sourceName }}
                {{ rule.sourceReference }}
              </p>
              <p v-for="limit in rule.limits" :key="limit.variant" class="text-muted-foreground">
                {{ t(`garage.schedules.variant.${limit.variant}`) }} ·
                {{
                  [
                    limit.months ? t("garage.schedules.count_months", { count: limit.months }) : "",
                    limit.days ? t("garage.schedules.count_days", { count: limit.days }) : "",
                    limit.amount ? `${limit.amount} ${limit.unit}` : "",
                  ]
                    .filter(Boolean)
                    .join(" / ")
                }}
                <span v-if="limit.sourceMonths || limit.sourceDays || limit.sourceAmount">
                  · {{ t("garage.schedules.original_guidance") }}
                  {{
                    [
                      limit.sourceMonths ? t("garage.schedules.count_months", { count: limit.sourceMonths }) : "",
                      limit.sourceDays ? t("garage.schedules.count_days", { count: limit.sourceDays }) : "",
                      limit.sourceAmount ? `${limit.sourceAmount} ${limit.sourceUnit}` : "",
                    ]
                      .filter(Boolean)
                      .join(" / ")
                  }}</span
                >
              </p>
            </li>
          </ul>
          <Button
            v-if="revisionHistory.next"
            :disabled="revisionsLoading"
            size="sm"
            variant="outline"
            @click="showRevisions(revisionHistory.rule, revisionHistory.next)"
            >{{ t("garage.schedules.load_more") }}</Button
          >
          <Button size="sm" variant="ghost" @click="closeRevisions">{{ t("global.close") }}</Button>
        </section>
        <details class="space-y-2" :open="!!contextDraft || !!data?.projectionLimited">
          <summary class="cursor-pointer font-medium">{{ t("garage.schedules.events_storage") }}</summary>
          <ul class="divide-y text-sm">
            <li
              v-for="event in data?.contexts"
              :key="event.id"
              class="flex flex-wrap items-center justify-between gap-2 py-2"
            >
              <p>
                {{ event.name }} · {{ t(`garage.schedules.context.${event.kind}`) }} · {{ fmtDate(event.date)
                }}<span v-if="event.cancelled"> · {{ t("garage.schedules.state.cancelled") }}</span>
              </p>
              <div v-if="canWrite" class="flex gap-1">
                <Button variant="ghost" size="sm" @click="editContext(event)">{{ t("global.edit") }}</Button><Button
                  variant="destructive-outline"
                  size="sm"
                  @click="remove('events', event.id, event.revision, event.name)"
                  >{{ t("global.delete") }}</Button
                >
              </div>
            </li>
          </ul>
          <Button v-if="canWrite && !vehicle && !data?.projectionLimited" variant="outline" @click="editContext()">{{
            t("garage.schedules.add_event")
          }}</Button>
          <ScheduleContextForm
            v-if="contextDraft && canWrite"
            v-model="contextDraft"
            data-setup-editor
            :inert="savingDraft"
            :contexts="data?.contexts ?? []"
            :busy="busy"
            @save="saveContext"
            @cancel="closeEditors"
          />
        </details>
        <details
          v-if="!data?.projectionLimited || data.conditions.length"
          class="space-y-2"
          :open="!!conditionDraft || !!data?.projectionLimited"
        >
          <summary class="cursor-pointer font-medium">{{ t("garage.schedules.conditions") }}</summary>
          <ul class="divide-y text-sm">
            <li
              v-for="report in data?.conditions"
              :key="report.id"
              class="flex flex-wrap items-center justify-between gap-2 py-2"
            >
              <p>{{ report.signal }} · {{ fmtDate(report.date) }} · {{ report.value }} {{ report.unit }}</p>
              <div v-if="canWrite" class="flex gap-1">
                <Button v-if="!data?.projectionLimited" variant="ghost" size="sm" @click="editCondition(report)">{{
                  t("global.edit")
                }}</Button><Button
                  variant="destructive-outline"
                  size="sm"
                  @click="remove('conditions', report.id, report.revision, report.signal)"
                  >{{ t("global.delete") }}</Button
                >
              </div>
            </li>
          </ul>
          <Button v-if="canWrite && !vehicle && !data?.projectionLimited" variant="outline" @click="editCondition()">{{
            t("garage.schedules.add_condition")
          }}</Button>
          <ScheduleConditionForm
            v-if="conditionDraft && canWrite"
            v-model="conditionDraft"
            data-setup-editor
            :inert="savingDraft"
            :roles="roles"
            :visits="history?.visits ?? []"
            :busy="busy"
            @save="saveCondition"
            @cancel="closeEditors"
          />
          <template v-if="conditionDraft && canWrite">
            <p v-if="historyLoading" role="status" class="text-sm text-muted-foreground">
              {{ t("service_log.loading") }}
            </p>
            <p v-if="historyError" role="alert" class="text-sm text-destructive">{{ t("service_log.load_error") }}</p>
            <Button
              v-if="historyError || history?.nextVisit"
              type="button"
              variant="outline"
              class="w-fit"
              :disabled="loading || historyLoading"
              @click="loadHistory()"
            >
              {{ t(historyError ? "garage.retry" : "garage.schedules.load_more_work") }}
            </Button>
          </template>
        </details>
      </template>
      <slot name="setup" />
    </component>
  </div>
</template>
