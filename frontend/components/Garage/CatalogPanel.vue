<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Button } from "~/components/ui/button";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Input } from "~/components/ui/input";
  import CatalogRuleEditor from "~/components/Garage/CatalogRuleEditor.vue";
  import ScheduleStatusList from "~/components/Garage/ScheduleStatusList.vue";
  import {
    appendCatalogIdentities,
    catalogLimitLabel,
    catalogSelection,
    normalizedCatalogLabel,
  } from "~/lib/garage-catalog";
  import { wholeItemRole, validScheduleInteger } from "~/lib/garage-schedules";
  import {
    GarageServicePlanBasis,
    type CatalogAdoptionInput,
    type CatalogAdoptionPreview,
    type CatalogIdentityPage,
    type CatalogMatchResult,
    type CatalogObservationUpdate,
    type CatalogMatch,
    type CatalogSelection,
    type MeterSummary,
    type ScheduleRuleView,
    type ServiceOperation,
    type ServiceRole,
    type ServiceScheduleSnapshot,
  } from "~/lib/api/types/data-contracts";
  import { useI18n } from "vue-i18n";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import { withReason } from "~/lib/request-error";

  interface PositionedMatch extends CatalogMatch {
    key: string;
    position?: ServiceRole;
    saved?: ScheduleRuleView;
    reconfirm: boolean;
    applied: boolean;
  }

  const props = defineProps<{
    itemId: string;
    data: ServiceScheduleSnapshot;
    meters: MeterSummary[];
    roles: ServiceRole[];
    operations: ServiceOperation[];
    canWrite: boolean;
    /** Opened from the vehicle's menu, so it is hidden until then. */
    vehicle?: boolean;
  }>();
  const emit = defineEmits<{ saved: [] }>();
  const { t, locale } = useI18n();
  const { operationLabel } = useServiceOperationLabels();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const open = ref(false);
  const region = ref<HTMLElement>();
  const busy = ref(false);
  const error = ref("");
  const notice = ref("");
  const duty = ref("normal");
  const answers = ref<Record<string, string>>({});
  const planId = ref("");
  const newPlanName = ref(t("garage.catalog.default_plan"));
  const result = shallowRef<CatalogMatchResult>();
  const submitted = ref("");
  const drafts = ref<Record<string, CatalogSelection>>({});
  const reviewed = shallowRef<{
    input: CatalogAdoptionInput;
    result: CatalogAdoptionPreview;
  }>();
  const observationRole = ref("");
  const observed = ref<CatalogObservationUpdate>();
  const identitySearch = ref("");
  const identityPage = shallowRef<CatalogIdentityPage>();
  let scope = new AbortController();
  let evidenceRevision = 0;
  let identityGeneration = 0;

  const plans = computed(() =>
    props.data.plans.filter(
      plan =>
        plan.basis === GarageServicePlanBasis.ServicePlanManufacturer && plan.severeDuty === (duty.value === "severe")
    )
  );
  const plan = computed(() => plans.value.find(plan => plan.id === planId.value));
  const selected = computed(() => Object.values(drafts.value));
  const matchInput = computed(() => ({
    duty: duty.value,
    answers: Object.fromEntries(Object.entries(answers.value).filter(([, value]) => value)),
  }));
  const matchIsCurrent = computed(() => submitted.value === JSON.stringify(matchInput.value));
  const previousRules = computed(() => plan.value?.rules ?? []);
  const operationByKey = computed(() =>
    Object.fromEntries(props.operations.map(operation => [operation.key, operation]))
  );
  const confirmationChoices = ref(new Map<string, Set<string>>());
  const confirmations = computed(() => {
    const options = new Map(confirmationChoices.value);
    for (const [key, value] of Object.entries(answers.value)) {
      if (value && !options.has(key)) options.set(key, new Set([value]));
    }
    return [...options.entries()];
  });
  const applicableAssemblies = computed(() => {
    const components = (result.value?.matches ?? []).map(match => match.rule.applies.component).filter(Boolean);
    return props.roles.filter(
      role =>
        !role.retired &&
        components.some(
          component => component.assembly === role.component && component.positions.includes(role.position ?? "")
        )
    );
  });
  const input = computed<CatalogAdoptionInput>(() => ({
    ...matchInput.value,
    catalogHash: result.value?.catalogHash ?? "",
    expectedPlanRevision: plan.value?.revision ?? 0,
    planId: plan.value?.id,
    newPlanName: plan.value ? "" : newPlanName.value,
    selections: selected.value.map(selection => ({
      ...selection,
      limits: selection.limits.map(limit => ({
        ...limit,
        baselineLifetime: inputUsageDecimal(limit.baselineLifetime, locale.value),
        override: limit.override
          ? { ...limit.override, amount: inputUsageDecimal(limit.override.amount, locale.value) }
          : limit.override,
      })),
    })),
    previewToken: "",
    requestKey: "",
  }));
  const previewIsCurrent = computed(() => {
    if (!reviewed.value || !matchIsCurrent.value) return false;
    return JSON.stringify({ ...reviewed.value.input, requestKey: "" }) === JSON.stringify(input.value);
  });

  watch(
    [tenant, session, readOnly, () => props.itemId],
    () => {
      scope.abort();
      scope = new AbortController();
      open.value = false;
      busy.value = false;
      error.value = "";
      notice.value = "";
      result.value = undefined;
      confirmationChoices.value = new Map();
      identityPage.value = undefined;
      answers.value = {};
      drafts.value = {};
      planId.value = "";
      observed.value = undefined;
      observationRole.value = "";
      reviewed.value = undefined;
    },
    { flush: "sync" }
  );
  watch(
    [planId, duty, answers],
    () => {
      drafts.value = {};
      reviewed.value = undefined;
    },
    { deep: true, flush: "sync" }
  );
  watch(
    [() => props.data, () => props.meters, () => props.roles],
    () => {
      evidenceRevision++;
      reviewed.value = undefined;
    },
    { flush: "sync" }
  );
  watch(
    identitySearch,
    () => {
      identityGeneration++;
      identityPage.value = undefined;
    },
    { flush: "sync" }
  );
  onScopeDispose(() => scope.abort());

  async function run<T>(action: (groupId: string, signal: AbortSignal) => Promise<{ error: boolean; data: T }>) {
    const groupId = tenant.value;
    const current = scope;
    if (!groupId || props.data.groupId !== groupId || readOnly.value || busy.value) return;
    busy.value = true;
    error.value = "";
    try {
      const response = await garageRequest(action(groupId, current.signal), current.signal);
      if (scope !== current || !response) return;
      if (response.error) {
        error.value = withReason(t("garage.catalog.request_failed"), response.data);
        return;
      }
      return response.data;
    } catch {
      if (!current.signal.aborted) error.value = t("garage.catalog.request_failed");
    } finally {
      if (scope === current) busy.value = false;
    }
  }

  async function find(preserveDrafts = false) {
    const request = matchInput.value;
    const value = await run((groupId, signal) => api.garage.catalogMatches(groupId, props.itemId, request, signal));
    if (!value) return;
    const key = JSON.stringify(request);
    if (key !== JSON.stringify(matchInput.value)) return;
    if (value.vehicle.make !== result.value?.vehicle.make || value.vehicle.model !== result.value?.vehicle.model) {
      confirmationChoices.value = new Map();
    }
    for (const match of value.matches) {
      for (const [name, choice] of Object.entries(match.rule.applies.confirm ?? {})) {
        const options = confirmationChoices.value.get(name) ?? new Set<string>();
        options.add(choice);
        confirmationChoices.value.set(name, options);
      }
    }
    result.value = value;
    submitted.value = key;
    identitySearch.value = [value.vehicle.make, value.vehicle.model].filter(Boolean).join(" ");
    if (!preserveDrafts) drafts.value = {};
    reviewed.value = undefined;
  }

  function needsReview(ruleId: string) {
    return props.data.statuses.some(status => status.ruleId === ruleId && status.applicabilityReview);
  }
  const positionedMatches = computed((): PositionedMatch[] =>
    (result.value?.matches ?? []).flatMap(match => {
      const operation = operationByKey.value[match.rule.operation];
      const component = match.rule.applies.component;
      const roles = props.roles.filter(
        role =>
          !role.retired &&
          role.component === operation?.component &&
          (!role.position || !operation?.positions?.length || operation.positions.includes(role.position)) &&
          (!component || component.positions.includes(role.position ?? ""))
      );
      const targets = component && roles.length ? roles : [undefined, ...roles];
      return targets.map(position => {
        const targetId = position?.id ?? wholeItemRole;
        const saved = previousRules.value.find(
          rule => rule.catalogSource?.rule.key === match.rule.key && rule.target.roleId === targetId
        );
        const reconfirm = !!saved && needsReview(saved.id);
        const missing = [...match.missing];
        if (component && !position) missing.push("taskPosition");
        if (component && position && !missing.includes("installedComponent")) {
          const choices = result.value?.observations ?? [];
          const applicable = choices.some(
            observation =>
              observation.current &&
              normalizedCatalogLabel(observation.make) === normalizedCatalogLabel(component.make) &&
              normalizedCatalogLabel(observation.model) === normalizedCatalogLabel(component.model) &&
              props.roles.some(
                role =>
                  role.id === observation.roleId &&
                  role.component === component.assembly &&
                  role.position === position.position
              )
          );
          if (!applicable) missing.push("installedComponent");
        }
        return {
          ...match,
          missing,
          position,
          saved,
          reconfirm,
          key: `${match.rule.key}/${targetId}`,
          applied:
            !!saved && !saved.retired && !reconfirm && (saved.catalogSource?.rule.revision ?? 0) >= match.rule.revision,
        };
      });
    })
  );
  function toggleCatalog() {
    open.value = !open.value;
    if (!open.value) return;
    const review = props.data.statuses.find(status => status.applicabilityReview);
    const relevant = props.data.plans.find(candidate => candidate.id === review?.planId);
    if (relevant?.basis === GarageServicePlanBasis.ServicePlanManufacturer) {
      duty.value = relevant.severeDuty ? "severe" : "normal";
      planId.value = relevant.id;
    }
    void find();
  }
  async function show() {
    if (!open.value && !busy.value) toggleCatalog();
    await nextTick();
    region.value?.focus();
  }
  defineExpose({ show });
  function choose(match: PositionedMatch, checked: boolean) {
    if (checked) drafts.value[match.key] = { ...catalogSelection(match.rule, match.saved), roleId: match.position?.id };
    else drafts.value = Object.fromEntries(Object.entries(drafts.value).filter(([key]) => key !== match.key));
    reviewed.value = undefined;
  }

  async function preview() {
    if (!props.canWrite || !matchIsCurrent.value) return;
    const payload: CatalogAdoptionInput = JSON.parse(JSON.stringify(input.value));
    if (
      payload.selections.some(selection =>
        selection.limits?.some(
          ({ override }) =>
            override &&
            (!validScheduleInteger(override.months, 0, 1200) || !validScheduleInteger(override.days, 0, 36600))
        )
      )
    ) {
      error.value = t("garage.catalog.request_failed");
      return;
    }
    const revision = evidenceRevision;
    const value = await run((groupId, signal) => api.garage.previewCatalog(groupId, props.itemId, payload, signal));
    if (value && evidenceRevision === revision)
      reviewed.value = {
        input: { ...payload, requestKey: crypto.randomUUID() },
        result: value,
      };
  }

  async function apply() {
    if (!props.canWrite || !previewIsCurrent.value || !reviewed.value) return;
    const request = {
      ...reviewed.value.input,
      previewToken: reviewed.value.result.token,
    };
    const value = await run((groupId, signal) => api.garage.adoptCatalog(groupId, props.itemId, request, signal));
    if (!value) return;
    drafts.value = {};
    reviewed.value = undefined;
    notice.value = t("garage.catalog.applied");
    open.value = false;
    emit("saved");
  }

  const currentObservation = computed(() =>
    result.value?.observations.find(row => row.roleId === observationRole.value)
  );
  const observationLines = computed(() => {
    const previous = currentObservation.value;
    const day = observed.value?.observedOn;
    if (!previous || !day) return [];
    if (previous.confirmableLines) {
      return [...new Set(previous.confirmableLines.filter(line => line.latestDate <= day).map(line => line.lineId))];
    }
    const review = [...(previous.reconfirmLineIds ?? [])];
    if (previous.reconfirmLineId) review.push(previous.reconfirmLineId);
    if (previous.current && day >= previous.observedOn) {
      review.push(...(previous.accountedLineIds ?? []));
      if (previous.accountedLineId) review.push(previous.accountedLineId);
    }
    return [...new Set(review)];
  });

  function selectObservation() {
    const current = currentObservation.value;
    observed.value = observationRole.value
      ? {
          make: current?.make ?? "",
          model: current?.model ?? "",
          observedOn: props.data.today,
          confidence: "observed",
          evidence: "",
          expectedRevision: current?.revision ?? 0,
          requestKey: crypto.randomUUID(),
        }
      : undefined;
  }

  async function saveObservation() {
    if (!props.canWrite || !observed.value || !observationRole.value) return;
    const roleId = observationRole.value;
    const request = { ...observed.value, accountedLineIds: observationLines.value };
    const value = await run((groupId, signal) =>
      api.garage.saveCatalogObservation(groupId, props.itemId, roleId, request, signal)
    );
    if (!value) return;
    observed.value = undefined;
    observationRole.value = "";
    emit("saved");
    await find(true);
  }

  async function searchIdentities(offset = 0) {
    const query = identitySearch.value;
    const generation = identityGeneration;
    if (offset && identityPage.value?.nextOffset !== offset) return;
    const page = await run((groupId, signal) =>
      api.garage.catalogIdentities(groupId, { search: query, offset }, signal)
    );
    // Never mix results from a prior search with a new query.
    if (page && generation === identityGeneration) {
      identityPage.value = appendCatalogIdentities(identityPage.value, page, offset);
    }
  }

  function selectorLabel(key: string) {
    return key.replace(/([a-z])([A-Z])/g, "$1 $2").replace(/^./, letter => letter.toUpperCase());
  }
</script>

<template>
  <section
    v-show="!vehicle || open || notice"
    ref="region"
    tabindex="-1"
    class="space-y-3 rounded-lg border p-3 outline-none"
    data-testid="garage-catalog"
  >
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="font-medium">{{ t("garage.catalog.title") }}</h3>
      <Button v-if="!vehicle || open" size="sm" variant="outline" :disabled="busy" @click="toggleCatalog">{{
        t(open ? "global.cancel" : "garage.catalog.find")
      }}</Button>
    </div>
    <p v-if="notice" class="text-sm" role="status">{{ notice }}</p>
    <template v-if="open">
      <p v-if="error" role="alert" class="text-sm text-destructive">
        {{ error }}
      </p>
      <form class="flex flex-wrap items-end gap-2" @submit.prevent="find()">
        <label class="grid gap-1 text-sm"
          >{{ t("garage.catalog.duty") }}
          <FormSelect
            v-model="duty"
            :options="[
              { value: 'normal', label: t('garage.catalog.normal_duty') },
              { value: 'severe', label: t('garage.catalog.severe_duty') },
            ]"
          />
        </label>
        <label v-for="[key, options] in confirmations" :key="key" class="grid gap-1 text-sm"
          >{{ selectorLabel(key) }}
          <FormSelect
            v-model="answers[key]"
            class="min-w-44 max-w-72"
            :options="[
              { value: '', label: t('garage.catalog.choose') },
              ...[...options].map(option => ({ value: option, label: option })),
            ]"
          />
        </label>
        <Button type="submit" size="sm" :variant="result ? 'outline' : 'default'" :disabled="busy">{{
          t("garage.catalog.check")
        }}</Button>
      </form>
      <p v-if="result && result.state !== 'matched'" class="text-sm text-muted-foreground">
        {{ t(`garage.catalog.state.${result.state}`) }}
      </p>
      <details v-if="result && !result.matches.length" class="space-y-2 text-sm">
        <summary class="cursor-pointer font-medium">
          {{ t("garage.catalog.identities") }}
        </summary>
        <form class="flex gap-2" @submit.prevent="searchIdentities()">
          <Input v-model="identitySearch" :aria-label="t('garage.catalog.identities')" />
          <Button type="submit" size="sm" variant="outline" :disabled="busy">{{ t("garage.catalog.search") }}</Button>
        </form>
        <ul v-if="identityPage" class="space-y-1">
          <li v-for="(identity, index) in identityPage.identities" :key="index">
            <a :href="identity.sourceUrl" class="underline" target="_blank" rel="noreferrer noopener"
              >{{ identity.make }} {{ identity.model }}</a
            >
            · {{ identity.year || t("garage.catalog.unknown_year") }} ·
            {{ identity.market }}
          </li>
        </ul>
        <Button
          v-if="identityPage?.nextOffset"
          size="sm"
          variant="outline"
          :disabled="busy"
          @click="searchIdentities(identityPage.nextOffset)"
          >{{ t("garage.schedules.load_more") }}</Button
        >
      </details>
      <details v-if="canWrite && applicableAssemblies.length" class="space-y-2 rounded border p-3 text-sm">
        <summary class="cursor-pointer font-medium">
          {{ t("garage.catalog.confirm_assembly") }}
        </summary>
        <label class="grid gap-1"
          >{{ t("garage.catalog.observed_assembly") }}
          <FormSelect
            v-model="observationRole"
            :options="[
              { value: '', label: t('garage.catalog.choose') },
              ...applicableAssemblies.map(role => ({ value: role.id, label: role.name })),
            ]"
            @change="selectObservation()"
          />
        </label>
        <form v-if="observed" class="grid gap-2 sm:grid-cols-2" @submit.prevent="saveObservation">
          <label
            >{{ t("garage.catalog.assembly_make") }}<Input v-model="observed.make" required maxlength="100"
          /></label>
          <label
            >{{ t("garage.catalog.assembly_model") }}<Input v-model="observed.model" required maxlength="160"
          /></label>
          <label
            >{{ t("garage.catalog.observation_day") }}<Input v-model="observed.observedOn" type="date" required
          /></label>
          <label
            >{{ t("garage.catalog.observation_evidence") }}<Input v-model="observed.evidence" maxlength="500"
          /></label>
          <p v-if="observationLines.length" class="sm:col-span-2">
            {{ t("garage.catalog.accounted_replacement", observationLines.length) }}
          </p>
          <Button size="sm" type="submit" variant="outline" :disabled="busy">{{
            t("garage.catalog.confirm_assembly")
          }}</Button>
        </form>
      </details>
      <div v-if="canWrite && result?.matches.length" class="grid gap-2 sm:grid-cols-2">
        <label class="grid gap-1 text-sm"
          >{{ t("garage.catalog.plan") }}
          <FormSelect
            v-model="planId"
            :options="[
              { value: '', label: t('garage.catalog.new_plan') },
              ...plans.map(candidate => ({ value: candidate.id, label: candidate.name })),
            ]"
          />
        </label>
        <label v-if="!plan" class="grid gap-1 text-sm"
          >{{ t("garage.schedules.name") }}<Input v-model="newPlanName" maxlength="200"
        /></label>
      </div>
      <ul v-if="result?.matches.length" class="space-y-2">
        <li v-for="match in positionedMatches" :key="match.key" class="space-y-2 rounded border p-3 text-sm">
          <label class="flex items-center gap-2 font-medium">
            <Checkbox
              v-if="canWrite && !match.applied"
              :disabled="
                busy || !matchIsCurrent || !!match.missing.length || (selected.length >= 20 && !drafts[match.key])
              "
              :model-value="!!drafts[match.key]"
              @update:model-value="choose(match, $event === true)"
            />
            {{
              operationByKey[match.rule.operation]
                ? operationLabel(operationByKey[match.rule.operation]!, operationByKey[match.rule.operation])
                : selectorLabel(match.rule.operation.replaceAll(/[_.]/g, " "))
            }}
            <span v-if="match.position" class="text-xs text-muted-foreground">{{ match.position.name }}</span>
            <span v-if="match.reconfirm" class="text-xs text-muted-foreground">{{
              t("garage.catalog.reconfirm_rule")
            }}</span>
            <span v-if="match.applied" class="text-xs text-muted-foreground">{{
              t("garage.catalog.already_adopted")
            }}</span>
          </label>
          <p class="text-muted-foreground">
            {{
              t(
                match.rule.key.startsWith("local.")
                  ? "garage.catalog.local_source"
                  : "garage.catalog.manufacturer_source"
              )
            }}
            · {{ t(`garage.schedules.mode.${match.rule.mode}`) }}
          </p>
          <p v-if="match.missing.length">
            {{
              t("garage.catalog.missing", {
                fields: match.missing.map(selectorLabel).join(", "),
              })
            }}
          </p>
          <ul class="space-y-1">
            <li v-for="limit in match.rule.limits ?? []" :key="limit.variant">
              {{ t(`garage.schedules.variant.${limit.variant}`) }} ·
              {{ catalogLimitLabel(limit) }}
            </li>
            <li v-if="match.rule.condition">
              {{ match.rule.condition.signal
              }}<span v-if="match.rule.condition.threshold">
                · {{ match.rule.condition.threshold.amount }} {{ match.rule.condition.threshold.unit }}</span
              >
            </li>
          </ul>
          <p v-if="match.rule.partialGroup" class="text-muted-foreground">{{ t("garage.catalog.partial_group") }}</p>
          <p v-for="note in match.rule.notes" :key="note" class="text-muted-foreground">
            {{ note }}
          </p>
          <details class="text-muted-foreground">
            <summary class="cursor-pointer">
              {{ t("garage.catalog.sources") }}
            </summary>
            <ul class="space-y-1 pl-3">
              <li v-for="source in match.rule.sources" :key="source.evidence || source.url + source.locator">
                <a :href="source.url" target="_blank" rel="noreferrer noopener" class="underline"
                  >{{ source.publisher }} · {{ source.document }}</a
                >
                · {{ source.edition }} · {{ source.locator }}
                <ul v-if="source.related?.length" class="space-y-1 pl-3">
                  <li v-for="reference in source.related" :key="reference.url">
                    <a :href="reference.url" target="_blank" rel="noreferrer noopener" class="underline"
                      >{{ reference.publisher }} · {{ reference.document }}</a
                    >
                    · {{ reference.locator }}
                  </li>
                </ul>
              </li>
            </ul>
          </details>
          <CatalogRuleEditor
            v-if="drafts[match.key]"
            :rule="match.rule"
            :previous="match.saved"
            :model-value="drafts[match.key]!"
            :meters="meters"
            :roles="roles"
            :observations="result.observations"
            @update:model-value="drafts[match.key] = $event"
          />
        </li>
      </ul>
      <Button
        v-if="canWrite && selected.length"
        :variant="previewIsCurrent && reviewed ? 'outline' : 'default'"
        :disabled="busy || !matchIsCurrent"
        size="sm"
        @click="preview"
        >{{ t("garage.catalog.preview") }}</Button
      >
      <section v-if="previewIsCurrent && reviewed" class="space-y-3 rounded border p-3" data-testid="catalog-preview">
        <h4 class="font-medium">{{ t("garage.catalog.preview") }}</h4>
        <div v-for="change in reviewed.result.changes" :key="change.new.id" class="space-y-2 border-b pb-2 text-sm">
          <p class="font-medium">{{ change.new.name }}</p>
          <div v-if="change.old" class="space-y-1">
            <p>
              {{ t("garage.catalog.previous") }} ·
              {{ change.old.catalogSource?.version }}
            </p>
            <p v-for="limit in change.old.limits" :key="limit.variant">
              {{ limit.months || 0 }} {{ t("garage.catalog.months") }} · {{ limit.days || 0 }}
              {{ t("garage.catalog.days") }}
              <span v-if="limit.amount">· {{ limit.amount }} {{ limit.unit }}</span>
            </p>
            <ScheduleStatusList :statuses="change.oldStatus" open />
          </div>
          <p>
            {{ t("garage.catalog.effective") }} ·
            {{ change.new.catalogSource?.version }}
          </p>
          <p v-for="limit in change.new.limits" :key="limit.variant">
            {{ limit.months || 0 }} {{ t("garage.catalog.months") }} · {{ limit.days || 0 }}
            {{ t("garage.catalog.days") }}
            <span v-if="limit.amount">· {{ limit.amount }} {{ limit.unit }}</span>
          </p>
          <ScheduleStatusList :statuses="change.newStatus" open />
          <p v-if="change.needsDecisionChoice">
            {{ t("garage.catalog.choose_decisions") }}
          </p>
        </div>
        <Button
          :disabled="busy || !canWrite || reviewed.result.changes.some(change => change.needsDecisionChoice)"
          size="sm"
          @click="apply"
          >{{ t("garage.catalog.apply") }}</Button
        >
      </section>
    </template>
  </section>
</template>
