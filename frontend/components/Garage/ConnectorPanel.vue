<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import {
    GarageConnectorSource,
    type ConnectorGrantView,
    type ConnectorView,
    type MeterSummary,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{ itemId: string; canConnect: boolean }>();
  const { t, locale } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const view = ref<ConnectorView>();
  const primary = ref<MeterSummary>();
  const source = ref(GarageConnectorSource.ConnectorBMW);
  const rotation = ref<ConnectorGrantView>();
  const secret = ref("");
  const consent = ref(false);
  const allowReadings = ref(true);
  const allowSummary = ref(false);
  const days = ref(7);
  const busy = ref(false);
  const error = ref(false);
  const configuring = ref(false);
  let scope = new AbortController();

  const sourceName = (key: GarageConnectorSource) => t(`garage.connectors.sources.${key}`);
  const bmwGrant = computed(() =>
    view.value?.grants.find(grant => grant.source === GarageConnectorSource.ConnectorBMW)
  );
  const requiresMeter = computed(() => source.value === GarageConnectorSource.ConnectorBMW);
  const canIssue = computed(
    () => props.canConnect && consent.value && (!requiresMeter.value || (!!primary.value && (allowReadings.value || allowSummary.value)))
  );

  function localTime(value: string | Date) {
    return new Intl.DateTimeFormat(locale.value, { dateStyle: "medium", timeStyle: "short" }).format(new Date(value));
  }

  function isActive(grant: ConnectorGrantView) {
    return !grant.revokedAt && new Date(grant.expiresAt).valueOf() > Date.now();
  }

  async function refresh(groupId: string, itemId: string, signal: AbortSignal) {
    const result = await garageRequest(api.garage.connectors(groupId, itemId, signal), signal);
    if (!result) return;
    if (result.error) {
      error.value = result.status !== 403;
      return;
    }
    view.value = result.data;
  }

  watch(
    [tenant, session, readOnly, () => props.itemId],
    () => {
      scope.abort();
      scope = new AbortController();
      view.value = undefined;
      primary.value = undefined;
      rotation.value = undefined;
      secret.value = "";
      configuring.value = false;
      busy.value = false;
      error.value = false;
      if (tenant.value && session.value && !readOnly.value) {
        void refresh(tenant.value, props.itemId, scope.signal);
      }
    },
    { immediate: true, flush: "sync" }
  );
  onScopeDispose(() => scope.abort());

  async function configure(nextSource: GarageConnectorSource, grant?: ConnectorGrantView) {
    if (!tenant.value || !props.canConnect || busy.value) return;
    const groupId = tenant.value;
    const itemId = props.itemId;
    const signal = scope.signal;
    rotation.value = grant;
    primary.value = undefined;
    secret.value = "";
    consent.value = false;
    source.value = nextSource;
    allowReadings.value = requiresMeter.value && (grant?.allowReadings ?? true);
    allowSummary.value = requiresMeter.value && (grant?.allowSummary ?? false);
    configuring.value = true;
    error.value = false;
    if (!requiresMeter.value) return;
    busy.value = true;
    let cursor: string | null | undefined;
    do {
      const result = await garageRequest(api.garage.meters(groupId, itemId, cursor, signal), signal);
      if (!result) return;
      if (result.error) {
        error.value = true;
        break;
      }
      primary.value = result.data.meters.find(meter => meter.primary && (!grant || meter.id === grant.meterId));
      cursor = result.data.nextCursor;
    } while (!primary.value && cursor);
    busy.value = false;
  }

  async function issue() {
    if (!tenant.value || !canIssue.value || busy.value) return;
    const groupId = tenant.value;
    const itemId = props.itemId;
    const signal = scope.signal;
    busy.value = true;
    error.value = false;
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
    );
    if (!result) return;
    error.value = result.error;
    if (!result.error) {
      secret.value = result.data.secret;
      configuring.value = false;
      await refresh(groupId, itemId, signal);
    }
    if (!signal.aborted) busy.value = false;
  }

  async function remove(id: string, draft: boolean) {
    if (!tenant.value || busy.value) return;
    const groupId = tenant.value;
    const itemId = props.itemId;
    const signal = scope.signal;
    busy.value = true;
    error.value = false;
    secret.value = "";
    const result = await garageRequest(
      draft
        ? api.garage.dismissConnectorDraft(groupId, itemId, id, signal)
        : api.garage.disconnectConnector(groupId, itemId, id, signal),
      signal
    );
    if (!result) return;
    error.value = result.error;
    if (!result.error) await refresh(groupId, itemId, signal);
    if (!signal.aborted) busy.value = false;
  }
</script>

<template>
  <section
    v-if="view"
    class="space-y-4 rounded-lg border bg-card p-4 sm:p-5"
    :aria-label="t('garage.connectors.title')"
  >
    <h2 class="text-lg font-semibold">{{ t("garage.connectors.title") }}</h2>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ t("garage.connectors.error") }}</p>
    <ul v-if="view.grants.length" class="space-y-3">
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
          <Button variant="outline" :disabled="busy" @click="remove(grant.id, false)">{{
            t("garage.connectors.disconnect")
          }}</Button>
        </div>
      </li>
    </ul>
    <Button
      v-if="canConnect && !configuring && (!bmwGrant || !isActive(bmwGrant))"
      variant="outline"
      :disabled="busy"
      @click="configure(GarageConnectorSource.ConnectorBMW)"
      >{{ t("garage.connectors.configure_bmw") }}</Button
    >

    <form v-if="configuring" class="space-y-3 rounded-md border p-3" @submit.prevent="issue">
      <h3 class="font-medium">{{ sourceName(source) }}</h3>
      <p class="text-sm">{{ t(requiresMeter ? "garage.connectors.bmw_requirements" : "garage.connectors.obd_requirements") }}</p>
      <p v-if="requiresMeter && busy && !primary" role="status">{{ t("global.loading") }}</p>
      <p v-else-if="requiresMeter && !primary" role="status">{{ t("garage.connectors.meter_required") }}</p>
      <template v-if="requiresMeter && primary">
        <p class="text-sm">{{ t("garage.connectors.meter_target", { name: primary.name }) }}</p>
        <label class="flex items-start gap-2 text-sm">
          <input v-model="allowReadings" type="checkbox" :disabled="!!rotation || busy" />
          {{ t("garage.connectors.scope_readings") }}
        </label>
        <label class="flex items-start gap-2 text-sm">
          <input v-model="allowSummary" type="checkbox" :disabled="!!rotation || busy" />
          {{ t("garage.connectors.scope_summary") }}
        </label>
      </template>
      <template v-if="!requiresMeter || primary">
        <label class="flex flex-wrap items-center gap-2 text-sm">
          {{ t("garage.connectors.valid_for") }}
          <select v-model.number="days" class="rounded border bg-background px-2 py-1" :disabled="busy">
            <option v-for="length in [1, 7, 28]" :key="length" :value="length">
              {{ t("garage.connectors.days", length) }}
            </option>
          </select>
        </label>
        <label class="flex items-start gap-2 text-sm">
          <input v-model="consent" type="checkbox" :disabled="busy" />
          {{ t("garage.connectors.consent") }}
        </label>
      </template>
      <div class="flex flex-wrap gap-2">
        <Button type="submit" :disabled="!canIssue || busy">{{ t("garage.connectors.issue") }}</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="configuring = false">{{
          t("global.cancel")
        }}</Button>
      </div>
    </form>
    <div v-if="secret" class="space-y-2 rounded-md border p-3">
      <label class="block text-sm font-medium">
        {{ t("garage.connectors.one_time_secret") }}
        <input
          :value="secret"
          readonly
          spellcheck="false"
          class="mt-1 block w-full rounded border bg-background p-2 font-mono"
        />
      </label>
      <Button variant="outline" @click="secret = ''">{{ t("garage.connectors.hide_secret") }}</Button>
    </div>

    <div v-if="view.drafts.length" class="space-y-2">
      <h3 class="font-medium">{{ t("garage.connectors.drafts") }}</h3>
      <ul class="space-y-2">
        <li v-for="draft in view.drafts" :key="draft.id" class="space-y-2 rounded-md border p-3">
          <p class="text-sm">{{ sourceName(draft.source) }} · {{ localTime(draft.observedAt) }}</p>
          <p class="text-sm">{{ draft.codes?.length ? draft.codes.join(", ") : `${draft.value} ${draft.unit}` }}</p>
          <p class="text-sm">{{ t(`garage.connectors.draft_reason.${draft.reason}`) }}</p>
          <Button variant="outline" :disabled="busy" @click="remove(draft.id, true)">{{
            t("garage.connectors.dismiss")
          }}</Button>
        </li>
      </ul>
    </div>
  </section>
</template>
