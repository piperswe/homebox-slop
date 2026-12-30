<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { isConnectorGrantActive as isActive, sameActiveConnectorIssuance } from "~/lib/garage-connector-state";
  import { issueChoices, readIssuePages } from "~/lib/garage-refresh-pages";
  import {
    GarageConnectorSource,
    type ConnectorGrantView,
    type ConnectorView,
    type IssuePage,
    type MeterSummary,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{ itemId: string; timeZone: string; canConnect: boolean }>();
  const emit = defineEmits<{ observationConfirmed: [issueId: string] }>();
  const { t } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const readMeters = useDetailMeters();
  const view = ref<ConnectorView>();
  const primary = ref<MeterSummary>();
  const source = ref(GarageConnectorSource.ConnectorBMW);
  const rotation = ref<ConnectorGrantView>();
  const secret = shallowRef<{ text: string; grant: ConnectorGrantView }>();
  let secretTimer: ReturnType<typeof setTimeout> | undefined;
  const consent = ref(false);
  const allowReadings = ref(true);
  const allowSummary = ref(false);
  const days = ref(7);
  const busy = ref(false);
  const error = ref(false);
  const loadFailed = ref(false);
  const meterLookupFailed = ref(false);
  const configuring = ref(false);
  const review = ref<{ draftId: string; issueId: string; requestKey: string; confirmed: boolean }>();
  const issues = shallowRef<IssuePage>();
  const observationSaved = ref(false);
  let scope = new AbortController();
  let viewRequest = 0;
  let actionRevision = 0;

  const sourceName = (key: GarageConnectorSource) => t(`garage.connectors.sources.${key}`);
  const bmwGrant = computed(() =>
    view.value?.grants.find(grant => grant.source === GarageConnectorSource.ConnectorBMW)
  );
  const obdGrant = computed(() =>
    view.value?.grants.find(grant => grant.source === GarageConnectorSource.ConnectorOBD)
  );
  const requiresMeter = computed(() => source.value === GarageConnectorSource.ConnectorBMW);
  const canIssue = computed(
    () =>
      props.canConnect &&
      !!tenant.value &&
      !!session.value &&
      !readOnly.value &&
      consent.value &&
      (!requiresMeter.value || (!!primary.value && (allowReadings.value || allowSummary.value)))
  );

  function localTime(value: string | Date) {
    return fmtDate(value, "human", "datetime", props.timeZone);
  }

  function clearSecret() {
    clearTimeout(secretTimer);
    secretTimer = undefined;
    secret.value = undefined;
  }

  function rememberSecret(text: string, grant: ConnectorGrantView) {
    clearSecret();
    if (!props.canConnect || !isActive(grant)) return;
    secret.value = { text, grant };
    function expire() {
      const remaining = new Date(grant.expiresAt).valueOf() - Date.now();
      if (remaining <= 0) clearSecret();
      else secretTimer = setTimeout(expire, Math.min(remaining, 2_147_483_647));
    }
    expire();
  }

  function clearConfigure() {
    configuring.value = false;
    primary.value = undefined;
    rotation.value = undefined;
    consent.value = false;
    meterLookupFailed.value = false;
  }

  function clearReview() {
    review.value = undefined;
    issues.value = undefined;
  }

  function clearPrivateState() {
    clearSecret();
    clearConfigure();
    clearReview();
    observationSaved.value = false;
    source.value = GarageConnectorSource.ConnectorBMW;
    allowReadings.value = true;
    allowSummary.value = false;
    days.value = 7;
  }

  function resetScope() {
    scope.abort();
    scope = new AbortController();
    ++viewRequest;
    ++actionRevision;
    view.value = undefined;
    clearPrivateState();
    busy.value = false;
    error.value = false;
    loadFailed.value = false;
  }

  function cancelConfigure() {
    ++actionRevision;
    clearConfigure();
    error.value = false;
  }

  function cancelReview() {
    ++actionRevision;
    clearReview();
    error.value = false;
  }

  function beginAction() {
    ++actionRevision;
    busy.value = true;
    error.value = false;
  }

  // An aborted request belonged to an old scope, so it must not update any
  // state. Authorization errors also discard transient private material even
  // if the current read-only view is still visible.
  function failedAction(result: { error: boolean; status: number } | undefined, signal: AbortSignal) {
    if (signal.aborted) return true;
    if (result && !result.error) return false;
    if (result?.status === 401 || result?.status === 403) clearPrivateState();
    error.value = true;
    busy.value = false;
    return true;
  }

  async function refresh(groupId: string, itemId: string, signal: AbortSignal) {
    const request = ++viewRequest;
    const observedAction = actionRevision;
    const result = await garageRequest(api.garage.connectors(groupId, itemId, signal), signal).catch(() => undefined);
    if (signal.aborted || viewRequest !== request) return true;
    if (result?.status === 403) {
      // This panel is intentionally not available. Abort any other old-scope
      // action; a later successful refresh must not resurrect its secret/editor.
      resetScope();
      return true;
    }
    if (!result || result.error) {
      if (result?.status === 401) resetScope();
      loadFailed.value = true;
      return false;
    }
    loadFailed.value = false;
    if (actionRevision === observedAction) error.value = false;
    view.value = result.data;
    const issued = secret.value?.grant;
    if (issued && !result.data.grants.some(grant => sameActiveConnectorIssuance(grant, issued))) clearSecret();
    if (review.value && !result.data.drafts.some(draft => draft.id === review.value?.draftId)) clearReview();
    return true;
  }

  async function refreshCurrentView() {
    if (!tenant.value || !session.value || readOnly.value) return true;
    return refresh(tenant.value, props.itemId, scope.signal);
  }

  watch(
    [tenant, session, readOnly, () => props.itemId, () => props.canConnect],
    () => {
      resetScope();
      void refreshCurrentView();
    },
    { immediate: true, flush: "sync" }
  );
  onScopeDispose(() => {
    scope.abort();
    clearPrivateState();
  });
  onPageRefresh(async () => {
    if (!(await refreshCurrentView())) throw new Error(t("garage.connectors.error"));
  });

  async function configure(nextSource: GarageConnectorSource, grant?: ConnectorGrantView) {
    if (!tenant.value || !session.value || readOnly.value || !props.canConnect || busy.value) return;
    const groupId = tenant.value;
    const itemId = props.itemId;
    const signal = scope.signal;
    rotation.value = grant;
    primary.value = undefined;
    clearSecret();
    meterLookupFailed.value = false;
    consent.value = false;
    source.value = nextSource;
    allowReadings.value = requiresMeter.value && (grant?.allowReadings ?? true);
    allowSummary.value = requiresMeter.value && (grant?.allowSummary ?? false);
    configuring.value = true;
    clearReview();
    observationSaved.value = false;
    ++actionRevision;
    error.value = false;
    if (!requiresMeter.value) return;
    busy.value = true;
    let cursor: string | null | undefined;
    do {
      const result = await garageRequest(readMeters(groupId, itemId, cursor, signal), signal).catch(() => undefined);
      if (signal.aborted) return;
      if (!result || result.error) {
        meterLookupFailed.value = true;
        break;
      }
      primary.value = result.data.meters.find(meter => meter.primary && (!grant || meter.id === grant.meterId));
      cursor = result.data.nextCursor;
    } while (!primary.value && cursor);
    busy.value = false;
  }

  async function submitGrant() {
    if (!tenant.value || !canIssue.value || busy.value) return;
    const groupId = tenant.value;
    const itemId = props.itemId;
    const signal = scope.signal;
    beginAction();
    const result = await garageRequest(
      api.garage.issueConnector(
        groupId,
        itemId,
        {
          source: source.value,
          meterId: primary.value?.id,
          allowReadings: allowReadings.value,
          allowSummary: allowSummary.value,
          consent: consent.value,
          expiresAt: new Date(Date.now() + days.value * 86400_000).toISOString(),
        },
        rotation.value?.id,
        signal
      ),
      signal
    ).catch(() => undefined);
    if (failedAction(result, signal) || !result) return;
    rememberSecret(result.data.secret, result.data.grant);
    clearConfigure();
    await refresh(groupId, itemId, signal);
    if (!signal.aborted) busy.value = false;
  }

  async function remove(id: string, draft: boolean) {
    if (!tenant.value || !session.value || readOnly.value || busy.value) return;
    const groupId = tenant.value;
    const itemId = props.itemId;
    const signal = scope.signal;
    beginAction();
    const result = await garageRequest(
      draft
        ? api.garage.dismissConnectorDraft(groupId, itemId, id, signal)
        : api.garage.disconnectConnector(groupId, itemId, id, signal),
      signal
    ).catch(() => undefined);
    if (failedAction(result, signal)) return;
    if (!draft && secret.value?.grant.id === id) clearSecret();
    if (draft && review.value?.draftId === id) clearReview();
    await refresh(groupId, itemId, signal);
    if (!signal.aborted) busy.value = false;
  }

  async function reviewCodes(draftId: string) {
    if (!tenant.value || !session.value || readOnly.value || !props.canConnect || busy.value) return;
    clearConfigure();
    observationSaved.value = false;
    review.value = {
      draftId,
      issueId: "",
      requestKey: crypto.randomUUID(),
      confirmed: false,
    };
    issues.value = undefined;
    await loadIssues();
  }

  async function loadIssues(depth?: number) {
    if (!tenant.value || !session.value || readOnly.value || !review.value || busy.value) return;
    const groupId = tenant.value;
    const signal = scope.signal;
    beginAction();
    const page = await readIssuePages(async (cursor, limit) => {
      const result = await garageRequest(
        api.garage.issues(groupId, props.itemId, { cursor, limit }, signal),
        signal
      ).catch(() => undefined);
      if (failedAction(result, signal) || !result) return;
      if (result.data.groupId === groupId) return result.data;
      busy.value = false;
      error.value = true;
    }, depth);
    if (!page || signal.aborted) return;
    busy.value = false;
    issues.value = { ...page, issues: issueChoices(issues.value?.issues ?? [], page, review.value?.issueId) };
  }

  function resetApproval() {
    if (!review.value) return;
    review.value.confirmed = false;
    review.value.requestKey = crypto.randomUUID();
  }

  async function confirmCodes() {
    if (
      !tenant.value ||
      !session.value ||
      readOnly.value ||
      !props.canConnect ||
      !review.value?.confirmed ||
      !review.value.issueId ||
      busy.value
    )
      return;
    const groupId = tenant.value;
    const itemId = props.itemId;
    const signal = scope.signal;
    const { draftId, ...approval } = review.value;
    beginAction();
    const result = await garageRequest(
      api.garage.confirmConnectorDraft(groupId, itemId, draftId, approval, signal),
      signal
    ).catch(() => undefined);
    if (failedAction(result, signal)) return;
    clearReview();
    observationSaved.value = true;
    emit("observationConfirmed", approval.issueId);
    await refresh(groupId, itemId, signal);
    if (!signal.aborted) busy.value = false;
  }
</script>

<template>
  <section
    v-if="view || loadFailed"
    class="space-y-4 rounded-lg border bg-card p-4 sm:p-5"
    :aria-label="t('garage.connectors.title')"
  >
    <h2 class="text-lg font-semibold">{{ t("garage.connectors.title") }}</h2>
    <p v-if="error || loadFailed || meterLookupFailed" role="alert" class="text-sm text-destructive">
      {{ t("garage.connectors.error") }}
    </p>
    <Button v-if="loadFailed" variant="outline" @click="refreshCurrentView">{{ t("garage.retry") }}</Button>
    <ul v-if="view?.grants.length" class="space-y-3">
      <li v-for="grant in view.grants" :key="grant.id" class="space-y-2 rounded-md border p-3">
        <div class="flex flex-wrap items-baseline justify-between gap-2">
          <h3 class="font-medium">{{ sourceName(grant.source) }}</h3>
          <span class="text-sm text-muted-foreground">{{
            t(
              grant.revokedAt
                ? "garage.connectors.disconnected"
                : isActive(grant)
                  ? "garage.connectors.active"
                  : "garage.connectors.expired"
            )
          }}</span>
        </div>
        <dl class="grid grid-cols-2 gap-2 text-sm">
          <dt>{{ t("garage.connectors.expires") }}</dt>
          <dd>{{ localTime(grant.expiresAt) }}</dd>
          <dt>{{ t("garage.connectors.last_sync") }}</dt>
          <dd>{{ grant.lastSyncAt ? localTime(grant.lastSyncAt) : t("garage.connectors.never") }}</dd>
          <dt v-if="grant.sourceClock">{{ t("garage.connectors.source_time") }}</dt>
          <dd v-if="grant.sourceClock">{{ localTime(grant.sourceClock) }}</dd>
        </dl>
        <div v-if="isActive(grant)" class="flex flex-wrap gap-2">
          <Button v-if="canConnect" variant="outline" :disabled="busy" @click="configure(grant.source, grant)">{{
            t("garage.connectors.rotate")
          }}</Button>
          <Button variant="destructive-outline" :disabled="busy" @click="remove(grant.id, false)">{{
            t("garage.connectors.disconnect")
          }}</Button>
        </div>
      </li>
    </ul>
    <div v-if="view && canConnect && !configuring" class="flex flex-wrap gap-2">
      <Button
        v-if="!bmwGrant || !isActive(bmwGrant)"
        variant="outline"
        :disabled="busy"
        @click="configure(GarageConnectorSource.ConnectorBMW)"
        >{{ t("garage.connectors.configure_bmw") }}</Button
      >
      <Button
        v-if="!obdGrant || !isActive(obdGrant)"
        variant="outline"
        :disabled="busy"
        @click="configure(GarageConnectorSource.ConnectorOBD)"
        >{{ t("garage.connectors.configure_obd") }}</Button
      >
    </div>

    <form v-if="view && configuring" class="space-y-3 rounded-md border p-3" @submit.prevent="submitGrant">
      <h3 class="font-medium">{{ sourceName(source) }}</h3>
      <p class="text-sm">
        {{ t(requiresMeter ? "garage.connectors.bmw_requirements" : "garage.connectors.obd_requirements") }}
      </p>
      <p v-if="requiresMeter && busy && !primary" role="status">{{ t("global.loading") }}</p>
      <p v-else-if="requiresMeter && !primary && !meterLookupFailed" role="status">
        {{ t("garage.connectors.meter_required") }}
      </p>
      <template v-if="requiresMeter && primary">
        <p class="text-sm">{{ t("garage.connectors.meter_target", { name: primary.name }) }}</p>
        <label class="flex items-start gap-2 text-sm">
          <Checkbox v-model="allowReadings" class="mt-0.5" :disabled="!!rotation || busy" />
          {{ t("garage.connectors.scope_readings") }}
        </label>
        <label class="flex items-start gap-2 text-sm">
          <Checkbox v-model="allowSummary" class="mt-0.5" :disabled="!!rotation || busy" />
          {{ t("garage.connectors.scope_summary") }}
        </label>
      </template>
      <template v-if="!requiresMeter || primary">
        <label class="flex flex-wrap items-center gap-2 text-sm">
          {{ t("garage.connectors.valid_for") }}
          <FormSelect
            v-model="days"
            :disabled="busy"
            :options="[1, 7, 28].map(length => ({ value: length, label: t('garage.connectors.days', length) }))"
          />
        </label>
        <label class="flex items-start gap-2 text-sm">
          <Checkbox v-model="consent" class="mt-0.5" :disabled="busy" />
          {{ t("garage.connectors.consent") }}
        </label>
      </template>
      <div class="flex flex-wrap gap-2">
        <Button type="submit" :disabled="!canIssue || busy">{{ t("garage.connectors.issue") }}</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="cancelConfigure">{{
          t("global.cancel")
        }}</Button>
      </div>
    </form>
    <div v-if="view && secret" class="space-y-2 rounded-md border p-3">
      <label class="block text-sm font-medium">
        {{ t("garage.connectors.one_time_secret") }}
        <input :value="secret.text" readonly spellcheck="false" class="form-field mt-1 font-mono" />
      </label>
      <Button variant="outline" @click="clearSecret">{{ t("garage.connectors.hide_secret") }}</Button>
    </div>

    <p v-if="view && observationSaved" role="status" class="text-sm">{{ t("garage.connectors.observation_saved") }}</p>
    <div v-if="view?.drafts.length" class="space-y-2">
      <h3 class="font-medium">{{ t("garage.connectors.drafts") }}</h3>
      <ul class="space-y-2">
        <li v-for="draft in view.drafts" :key="draft.id" class="space-y-2 rounded-md border p-3">
          <p class="text-sm">{{ sourceName(draft.source) }} · {{ localTime(draft.observedAt) }}</p>
          <p class="text-sm">{{ draft.codes?.length ? draft.codes.join(", ") : `${draft.value} ${draft.unit}` }}</p>
          <p class="text-sm">{{ t(`garage.connectors.draft_reason.${draft.reason}`) }}</p>
          <div class="flex flex-wrap gap-2">
            <Button
              v-if="canConnect && draft.reason === 'diagnostics' && review?.draftId !== draft.id"
              variant="outline"
              :disabled="busy"
              @click="reviewCodes(draft.id)"
              >{{ t("garage.connectors.review_codes") }}</Button
            >
            <Button variant="outline" :disabled="busy" @click="remove(draft.id, true)">{{
              t("garage.connectors.dismiss")
            }}</Button>
          </div>
          <form v-if="review?.draftId === draft.id" class="space-y-3" @submit.prevent="confirmCodes">
            <p v-if="busy && !issues" role="status">{{ t("global.loading") }}</p>
            <p v-if="issues && !issues.issues.length" class="text-sm">{{ t("garage.connectors.issue_required") }}</p>
            <label v-if="issues?.issues.length" class="block text-sm font-medium">
              {{ t("garage.connectors.target_issue") }}
              <FormSelect
                v-model="review.issueId"
                class="mt-1"
                :disabled="busy"
                :options="[
                  { value: '', label: t('garage.connectors.select_issue'), disabled: true },
                  ...issues.issues.map(issue => ({ value: issue.id, label: issue.title })),
                ]"
                @change="resetApproval()"
              />
            </label>
            <Button
              v-if="issues?.nextCursor"
              variant="outline"
              type="button"
              :disabled="busy"
              @click="loadIssues(issues.issues.length + 1)"
              >{{ t("garage.connectors.more_issues") }}</Button
            >
            <label v-if="review.issueId" class="flex items-start gap-2 text-sm">
              <Checkbox v-model="review.confirmed" class="mt-0.5" :disabled="busy" />
              {{ t("garage.connectors.approve_codes") }}
            </label>
            <div class="flex flex-wrap gap-2">
              <Button type="submit" :disabled="busy || !review.issueId || !review.confirmed">{{
                t("garage.connectors.confirm_codes")
              }}</Button>
              <Button type="button" variant="outline" :disabled="busy" @click="cancelReview">{{
                t("global.cancel")
              }}</Button>
            </div>
          </form>
        </li>
      </ul>
    </div>
  </section>
</template>
