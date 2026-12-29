<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import BuyerHistoryPanel from "~/components/Garage/BuyerHistoryPanel.vue";
  import OwnershipAmounts from "~/components/Garage/OwnershipAmounts.vue";
  import OwnershipProjects from "~/components/Garage/OwnershipProjects.vue";
  import OwnershipExpenseForm from "~/components/Garage/OwnershipExpenseForm.vue";
  import OwnershipTransactionForm from "~/components/Garage/OwnershipTransactionForm.vue";
  import { formattedServiceAmount } from "~/lib/garage-service";
  import { downloadBlob } from "~/lib/share";
  import {
    GarageCostCategory,
    GarageCostSource,
    type GarageCostAmount,
    type GarageExpenseView,
    type OwnershipReport,
    type OwnershipValuation,
  } from "~/lib/api/types/data-contracts";
  import type { QueryValue } from "~/lib/api/base/urls";

  const props = withDefaults(
    defineProps<{
      itemId?: string;
      /** When the item shown around this panel was last changed. */
      itemRevision?: string;
      /** The page still has to load the item again, so its figures may be old. */
      itemPending?: boolean;
      /** Open the costs because a link asked for them. */
      requested?: boolean;
    }>(),
    { itemId: undefined, itemRevision: undefined }
  );
  const emit = defineEmits<{ itemChanged: []; expenseChanged: []; closed: [] }>();
  const panel = useTemplateRef("panel");
  const route = useRoute();
  const { t } = useI18n();
  const { garage } = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const open = ref(false);
  const active = ref<"expense" | "valuation" | "disposition" | "buyer">();
  const expense = ref<GarageExpenseView>();
  const valuation = ref<OwnershipValuation>();
  const report = ref<OwnershipReport>();
  const from = ref("");
  const to = ref("");
  const year = ref<number | string>("");
  const category = ref<GarageCostCategory | "">("");
  const filters = shallowRef<Record<string, QueryValue>>({});
  const loading = ref(false);
  const failure = ref("");
  // What the latest request asked for, so a repeated one asks for the same.
  let wanted: Record<string, QueryValue> = {};
  let controller: AbortController | undefined;
  let detailController: AbortController | undefined;

  function current(gid: string, uid: string, id: string | undefined) {
    return tenant.value === gid && session.value === uid && props.itemId === id && !readOnly.value && open.value;
  }

  function clearEditor() {
    detailController?.abort();
    active.value = undefined;
    expense.value = undefined;
    valuation.value = undefined;
  }

  watch(
    [tenant, session, readOnly, () => props.itemId],
    () => {
      controller?.abort();
      clearEditor();
      loading.value = false;
      failure.value = "";
      report.value = undefined;
      if (open.value) void load();
    },
    { flush: "sync" }
  );
  onBeforeUnmount(() => {
    controller?.abort();
    detailController?.abort();
  });

  // Sale and valuation start from the item as this report read it.
  const outdated = computed(() => {
    const read = report.value?.itemUpdatedAt;
    return !!read && !!props.itemRevision && new Date(props.itemRevision) > new Date(read);
  });
  const waiting = computed(() => loading.value || outdated.value || !!props.itemPending);
  // An answer to a request older than the item is no use, so ask again at once.
  watch([outdated, active, () => props.itemRevision], ([old, editor]) => {
    if (old && !editor && open.value) void load();
  });
  watch(
    () => props.requested,
    requested => {
      if (requested && !open.value) toggle();
    },
    { immediate: true }
  );
  // The figures give the panel its height, so a link can only lead to it then.
  watch(
    () => !!props.requested && !!report.value,
    (ready, _, onCleanup) => {
      if (!ready) return;
      const frame = requestAnimationFrame(() => panel.value?.scrollIntoView({ block: "start" }));
      onCleanup(() => cancelAnimationFrame(frame));
    },
    { flush: "post" }
  );

  function toggle() {
    open.value = !open.value;
    if (open.value) void load();
    else {
      controller?.abort();
      clearEditor();
      report.value = undefined;
      // The address must stop asking for it, or the same link could not open it again.
      if (props.requested) emit("closed");
    }
  }

  function filter() {
    const nextFilters = {
      from: from.value || undefined,
      to: to.value || undefined,
      year: year.value || undefined,
      category: category.value || undefined,
    };
    clearEditor();
    void load(undefined, nextFilters);
  }

  async function load(offset?: number, selectedFilters = wanted) {
    controller?.abort();
    wanted = selectedFilters;
    const request = new AbortController();
    controller = request;
    const gid = tenant.value;
    const uid = session.value;
    const item = props.itemId;
    if (!gid || !uid || !current(gid, uid, item)) return;
    loading.value = true;
    failure.value = "";
    try {
      const result = await garage.ownershipCosts(gid, item, { ...selectedFilters, offset }, request.signal);
      if (request.signal.aborted || !current(gid, uid, item)) return;
      if (result.error || result.data.groupId !== gid || (result.data.itemId ?? undefined) !== item) {
        failure.value = t("ownership.load_error");
        wanted = filters.value;
        return;
      }
      filters.value = selectedFilters;
      report.value =
        offset && report.value
          ? {
              ...result.data,
              events: [...report.value.events, ...result.data.events],
            }
          : result.data;
    } catch {
      if (!request.signal.aborted) {
        failure.value = t("ownership.load_error");
        wanted = filters.value;
      }
    } finally {
      if (!request.signal.aborted) loading.value = false;
    }
  }

  async function csv() {
    failure.value = "";
    const gid = tenant.value;
    const uid = session.value;
    const item = props.itemId;
    if (!gid || !uid || !current(gid, uid, item)) return;
    detailController?.abort();
    const request = new AbortController();
    detailController = request;
    try {
      const data = await garage.ownershipCSV(gid, item, filters.value, request.signal);
      if (request.signal.aborted || !current(gid, uid, item)) return;
      if (data) downloadBlob(data, "ownership-costs.csv");
      else failure.value = t("ownership.load_error");
    } catch {
      if (!request.signal.aborted) failure.value = t("ownership.load_error");
    }
  }

  async function editExpense(id: string) {
    failure.value = "";
    const gid = tenant.value;
    const uid = session.value;
    const item = props.itemId;
    if (!gid || !uid || !item || !current(gid, uid, item)) return;
    clearEditor();
    const request = new AbortController();
    detailController = request;
    try {
      const result = await garage.expense(gid, item, id, request.signal);
      if (request.signal.aborted || !current(gid, uid, item)) return;
      if (result.error || result.data.itemId !== item) failure.value = t("ownership.load_error");
      else {
        expense.value = result.data;
        active.value = "expense";
      }
    } catch {
      if (!request.signal.aborted) failure.value = t("ownership.load_error");
    }
  }

  function choose(editor: NonNullable<typeof active.value>, existing?: OwnershipValuation) {
    clearEditor();
    active.value = editor;
    valuation.value = existing;
  }

  function saved() {
    const changedItem = active.value === "disposition" || active.value === "valuation";
    const changedExpense = active.value === "expense";
    clearEditor();
    // The page loads the item again and this panel with it.
    if (changedItem) emit("itemChanged");
    else void load();
    if (changedExpense) emit("expenseChanged");
  }

  function money(amount?: GarageCostAmount | null, credit = false) {
    return amount
      ? formattedServiceAmount(
          credit ? -amount.amountMinor : amount.amountMinor,
          amount.currencyExponent,
          amount.currency,
          getLocaleCode()
        )
      : t("ownership.missing_amount");
  }

  onPageRefresh(() => load());
  defineExpose({ refresh: load });
</script>

<template>
  <section
    ref="panel"
    class="scroll-mt-24 space-y-4 rounded-lg border bg-card p-4 sm:p-5"
    aria-labelledby="garage-ownership-title"
  >
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 id="garage-ownership-title" class="text-lg font-semibold">
        {{ t("ownership.title") }}
      </h2>
      <Button variant="outline" :aria-expanded="open" @click="toggle">{{
        t(open ? "ownership.hide" : "ownership.show")
      }}</Button>
    </div>
    <template v-if="open">
      <p v-if="readOnly" role="status">{{ t("garage.offline") }}</p>
      <template v-else>
        <form class="grid items-end gap-3 sm:grid-cols-3 xl:grid-cols-5" @submit.prevent="filter">
          <label class="grid gap-1 text-sm"
            >{{ t("ownership.year")
            }}<Input v-model="year" type="number" min="100" max="9999" :disabled="!!from || !!to"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ t("ownership.from") }}<Input v-model="from" type="date" :disabled="!!year"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ t("ownership.to") }}<Input v-model="to" type="date" :disabled="!!year"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ t("ownership.category") }}
            <FormSelect
              v-model="category"
              :options="[
                { value: '', label: t('ownership.all_categories') },
                ...Object.values(GarageCostCategory).map(value => ({
                  value: value,
                  label: t(`ownership.categories.${value}`),
                })),
              ]"
            />
          </label>
          <Button type="submit" variant="secondary" :disabled="loading">{{ t("ownership.apply") }}</Button>
        </form>
        <p v-if="loading" role="status" class="text-sm">
          {{ t("ownership.loading") }}
        </p>
        <p v-if="failure" role="alert" class="text-sm text-destructive">
          {{ failure }}
        </p>
        <template v-if="report">
          <dl class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <div>
              <dt class="text-sm text-muted-foreground">
                {{ t("ownership.period_net") }}
              </dt>
              <dd class="font-semibold">
                <OwnershipAmounts :amounts="report.totals.amounts" />
              </dd>
            </div>
            <div>
              <dt class="text-sm text-muted-foreground">
                {{ t("ownership.maintenance_ytd") }}
              </dt>
              <dd class="font-semibold">
                <OwnershipAmounts :amounts="report.maintenanceYtd.amounts" />
              </dd>
            </div>
            <div v-if="report.projects.length">
              <dt class="text-sm text-muted-foreground">{{ t("ownership.projects.projected") }}</dt>
              <dd class="font-semibold"><OwnershipAmounts :amounts="report.projected" /></dd>
            </div>
            <div v-if="report.lifecycle">
              <dt class="text-sm text-muted-foreground">
                {{ t(`ownership.${report.lifecycle.basis}_cost`) }}
              </dt>
              <dd class="font-semibold">
                <OwnershipAmounts :amounts="report.lifecycle.ownership" />
              </dd>
            </div>
            <div v-if="itemId">
              <dt class="text-sm text-muted-foreground">
                {{ t("ownership.purchase") }}
              </dt>
              <dd>
                {{ money(report.purchase) }}
                <NuxtLink
                  v-write-guard
                  class="ml-2 text-sm underline underline-offset-4"
                  :to="{
                    path: `/item/${itemId}/edit`,
                    hash: '#purchase',
                    state: { itemReturn: route.fullPath },
                  }"
                  >{{ t("ownership.edit_purchase") }}</NuxtLink
                >
              </dd>
            </div>
            <div v-if="report.disposition && !report.saleDate">
              <dt class="text-sm text-muted-foreground">
                {{ t(`ownership.disposition.kinds.${report.disposition.kind}`) }} ·
                {{ fmtDate(report.disposition.date) || t("ownership.disposition.dates.unknown") }}
              </dt>
              <dd>{{ money(report.disposition.proceeds) }}</dd>
              <dd v-if="report.disposition.notes" class="whitespace-pre-wrap break-words text-sm">
                {{ report.disposition.notes }}
              </dd>
            </div>
            <div
              v-if="
                report.dispositionProceeds &&
                (report.dispositionProceeds.amounts.length ||
                  report.dispositionProceeds.missingAmounts ||
                  report.dispositionProceeds.excludedByDate)
              "
            >
              <dt class="text-sm text-muted-foreground">{{ t("ownership.disposition.period_proceeds") }}</dt>
              <dd><OwnershipAmounts :amounts="report.dispositionProceeds.amounts" /></dd>
              <dd v-if="report.dispositionProceeds.missingAmounts" class="text-sm">
                {{ t("ownership.disposition.missing_count", { count: report.dispositionProceeds.missingAmounts }) }}
              </dd>
              <dd v-if="report.dispositionProceeds.excludedByDate" class="text-sm">
                {{ t("ownership.disposition.date_gap", { count: report.dispositionProceeds.excludedByDate }) }}
              </dd>
            </div>
            <div v-if="report.saleDate">
              <dt class="text-sm text-muted-foreground">{{ t("ownership.sale") }} · {{ fmtDate(report.saleDate) }}</dt>
              <dd>{{ money(report.sale) }}</dd>
              <dd v-if="report.disposition?.notes" class="whitespace-pre-wrap break-words text-sm">
                {{ report.disposition.notes }}
              </dd>
            </div>
            <div v-if="itemId">
              <dt class="text-sm text-muted-foreground">
                {{ t("ownership.valuation") }}
              </dt>
              <dd>
                {{ money(report.valuation?.price) }}
                <span v-if="report.valuation" class="text-sm text-muted-foreground">
                  · {{ fmtDate(report.valuation.date) }}</span
                >
              </dd>
            </div>
            <div v-if="report.lifecycle?.depreciation">
              <dt class="text-sm text-muted-foreground">
                {{ t("ownership.depreciation") }}
              </dt>
              <dd>
                <OwnershipAmounts :amounts="[report.lifecycle.depreciation]" />
              </dd>
            </div>
            <div v-if="report.measurement">
              <dt class="text-sm text-muted-foreground">
                {{ t("ownership.per_unit", { unit: report.measurement.unit }) }}
              </dt>
              <dd><OwnershipAmounts :amounts="report.measurement.rate" /></dd>
            </div>
          </dl>
          <section v-if="report.portfolio?.vehicles" class="space-y-2 rounded-lg border p-3">
            <h3 class="font-medium">{{ t("ownership.portfolio.title") }}</h3>
            <dl class="grid gap-2 text-sm sm:grid-cols-2 lg:grid-cols-4">
              <div>
                <dt class="text-muted-foreground">{{ t("ownership.valuation") }}</dt>
                <dd><OwnershipAmounts :amounts="report.portfolio.marketValue" /></dd>
              </div>
              <div>
                <dt class="text-muted-foreground">{{ t("ownership.depreciation") }}</dt>
                <dd><OwnershipAmounts :amounts="report.portfolio.depreciation" /></dd>
              </div>
              <div>
                <dt class="text-muted-foreground">{{ t("ownership.estimated_cost") }}</dt>
                <dd><OwnershipAmounts :amounts="report.portfolio.estimated" /></dd>
              </div>
              <div>
                <dt class="text-muted-foreground">{{ t("ownership.realized_cost") }}</dt>
                <dd><OwnershipAmounts :amounts="report.portfolio.realized" /></dd>
              </div>
              <div v-for="rate in report.portfolio.rates" :key="rate.unit">
                <dt class="text-muted-foreground">{{ t("ownership.per_unit", { unit: rate.unit }) }}</dt>
                <dd><OwnershipAmounts :amounts="rate.rates" /></dd>
                <p class="text-muted-foreground">{{ t("ownership.portfolio.measured", { count: rate.vehicles }) }}</p>
              </div>
            </dl>
            <p class="text-sm text-muted-foreground">
              {{ t("ownership.portfolio.values", { valued: report.portfolio.valued }) }}
              <template v-if="report.portfolio.staleValues">
                {{ t("ownership.portfolio.stale", { count: report.portfolio.staleValues }) }}
              </template>
            </p>
            <p v-if="report.portfolio.incomplete" class="text-sm text-muted-foreground">
              {{ t("ownership.portfolio.incomplete", { count: report.portfolio.incomplete }) }}
            </p>
          </section>
          <ul
            v-if="
              report.warnings.length ||
              report.lifecycle?.partial ||
              report.totals.missingAmounts ||
              report.totals.dateGaps ||
              report.totals.legacyOmissions ||
              report.valuationStale
            "
            class="space-y-1 text-sm text-muted-foreground"
          >
            <li v-for="warning in report.warnings" :key="warning">
              {{ t(`ownership.warnings.${warning}`) }}
            </li>
            <li v-if="report.lifecycle?.partial">
              {{ t("ownership.warnings.partial_lifecycle") }}
            </li>
            <li v-if="report.totals.missingAmounts">
              {{
                t("ownership.warnings.missing_amounts", {
                  count: report.totals.missingAmounts,
                })
              }}
            </li>
            <li v-if="report.totals.dateGaps">
              {{
                t("ownership.warnings.date_gaps", {
                  count: report.totals.dateGaps,
                })
              }}
            </li>
            <li v-if="report.totals.legacyOmissions">
              {{
                t("ownership.warnings.legacy_omissions", {
                  count: report.totals.legacyOmissions,
                })
              }}
            </li>
            <li v-if="report.valuationStale">
              {{ t("ownership.warnings.stale_valuation") }}
            </li>
          </ul>
          <OwnershipProjects :report="report" />
          <div class="flex flex-wrap gap-2">
            <Button variant="outline" @click="csv">{{ t("ownership.csv") }}</Button>
            <template v-if="itemId">
              <template v-if="report.canWrite">
                <Button :disabled="waiting" @click="choose('expense')">{{ t("ownership.add_expense") }}</Button>
                <Button variant="outline" :disabled="waiting" @click="choose('valuation')">{{
                  t("ownership.record_valuation")
                }}</Button>
                <Button variant="outline" :disabled="waiting" @click="choose('disposition')">{{
                  t(report.disposition ? "ownership.disposition.edit" : "ownership.record_disposition")
                }}</Button>
              </template>
              <Button variant="outline" @click="active === 'buyer' ? clearEditor() : choose('buyer')">{{
                t("ownership.buyer.title")
              }}</Button>
            </template>
          </div>
          <BuyerHistoryPanel v-if="itemId && active === 'buyer'" :item-id="itemId" :group-id="report.groupId" />
          <OwnershipExpenseForm
            v-if="itemId && active === 'expense'"
            :key="expense?.id ?? 'new-expense'"
            :item-id="itemId"
            :report="report"
            :expense="expense"
            @close="clearEditor"
            @saved="saved"
          />
          <OwnershipTransactionForm
            v-if="itemId && (active === 'valuation' || active === 'disposition')"
            :key="valuation?.id ?? active"
            :item-id="itemId"
            :report="report"
            :kind="active"
            :valuation="valuation"
            @close="clearEditor"
            @saved="saved"
          />
          <details v-if="report.annual.length" class="rounded border p-3">
            <summary class="cursor-pointer font-medium">
              {{ t("ownership.annual") }}
            </summary>
            <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 pt-3 text-sm">
              <template v-for="record in report.annual" :key="record.year"
                ><dt>{{ record.year }}</dt>
                <dd><OwnershipAmounts :amounts="record.totals.amounts" /></dd
              ></template>
            </dl>
          </details>
          <details v-if="report.valuations.length" class="rounded border p-3">
            <summary class="cursor-pointer font-medium">
              {{ t("ownership.valuation_history") }}
            </summary>
            <ul class="divide-y pt-2 text-sm">
              <li
                v-for="record in report.valuations"
                :key="record.id ?? record.date.toString()"
                class="flex flex-wrap items-center justify-between gap-2 py-2"
              >
                <span>{{ fmtDate(record.date) }} · {{ money(record.price) }} · {{ record.source }}</span>
                <Button
                  v-if="record.id && report.canWrite"
                  :disabled="waiting"
                  variant="outline"
                  size="sm"
                  @click="choose('valuation', record)"
                  >{{ t("global.edit") }}</Button
                >
              </li>
            </ul>
          </details>
          <h3 class="font-semibold">{{ t("ownership.events") }}</h3>
          <p v-if="!report.events.length" class="text-sm text-muted-foreground">
            {{ t("ownership.empty") }}
          </p>
          <ul class="divide-y">
            <li
              v-for="event in report.events"
              :key="`${event.source}:${event.sourceId}`"
              class="flex flex-wrap items-center justify-between gap-2 py-3 text-sm"
            >
              <div>
                <NuxtLink v-if="!itemId" :to="`/garage/${event.itemId}`" class="font-medium underline">{{
                  event.title
                }}</NuxtLink>
                <p v-else class="font-medium">{{ event.title }}</p>
                <p class="text-muted-foreground">
                  {{ event.date ? fmtDate(event.date) : t("ownership.unknown_date") }}
                  <template v-if="event.dateTo && event.dateTo !== event.date"> – {{ fmtDate(event.dateTo) }}</template>
                  · {{ t(`ownership.sources.${event.source}`)
                  }}<template v-if="event.credit"> · {{ t("ownership.credit") }}</template>
                </p>
                <ul>
                  <li
                    v-for="(portion, index) in event.portions"
                    v-show="!filters.category || filters.category === portion.category"
                    :key="index"
                  >
                    {{ t(`ownership.categories.${portion.category}`) }} ·
                    {{ money(portion.amount, event.credit) }}
                    <span v-if="event.converted?.[index]?.amount" class="text-muted-foreground">
                      ·
                      {{ money(event.converted[index]?.amount, event.credit) }}</span
                    >
                  </li>
                </ul>
              </div>
              <Button
                v-if="itemId && report.canWrite && event.source === GarageCostSource.CostExpenseSource"
                variant="outline"
                size="sm"
                :disabled="waiting"
                @click="editExpense(event.sourceId)"
                >{{ t("global.edit") }}</Button
              >
            </li>
          </ul>
          <Button
            v-if="report.nextOffset != null"
            variant="outline"
            :disabled="loading"
            @click="load(report.nextOffset, filters)"
            >{{ t("ownership.more") }}</Button
          >
          <p class="text-sm text-muted-foreground">
            {{ t("ownership.excludes") }}
            {{ report.exclusions.map(key => t(`ownership.exclusions.${key}`)).join(", ") }}.
          </p>
        </template>
      </template>
    </template>
  </section>
</template>
