<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import ItemSelector from "~/components/Item/Selector.vue";
  import {
    FINISHED_SERVICE_HISTORY_CURSOR,
    convertedPriceExponent,
    decimalAmount,
    minorUnits,
  } from "~/lib/garage-service";
  import { GarageCostCategory, type GarageExpenseView, type OwnershipReport } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    report: OwnershipReport;
    itemId: string;
    expense?: GarageExpenseView;
  }>();
  const emit = defineEmits<{ close: []; saved: [] }>();
  const { t, locale } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const groupId = props.report.groupId;
  const itemId = props.itemId;
  const current = () =>
    owner === session.value &&
    groupId === tenant.value &&
    groupId === props.report.groupId &&
    itemId === props.itemId &&
    !readOnly.value;
  const kind = ref(props.expense?.kind ?? "expense");
  const category = ref(props.expense?.category ?? GarageCostCategory.CostMaintenance);
  const date = ref(String(props.expense?.date ?? props.report.today));
  const title = ref(props.expense?.title ?? "");
  const notes = ref(props.expense?.notes ?? "");
  const amount = ref(
    decimalAmount(props.expense?.amountMinor, props.expense?.currencyExponent ?? props.report.currencyExponent)
  );
  const currency = ref(props.expense?.currency.toLowerCase() ?? props.report.currency.toLowerCase());
  const converted = ref(
    decimalAmount(
      props.expense?.converted?.amountMinor,
      props.expense?.converted?.currencyExponent ?? props.report.currencyExponent
    )
  );
  const conversionSource = ref(props.expense?.conversionSource ?? "");
  const attachmentId = ref(props.expense?.attachmentId ?? "");
  const creditVisit = ref(props.expense?.creditVisitId ?? "");
  const savedStock = props.expense?.purchaseItemId;
  const stockItem = ref<{ id: string; name: string } | null>(
    savedStock ? { id: savedStock, name: t("ownership.current_link") } : null
  );
  const renewalTerm = ref(props.expense?.renewalTermId ?? "");
  const coverageTerm = ref(props.expense?.coverageTermId ?? "");
  const projectId = ref(props.expense?.projectId ?? "");
  const projects = computed(() => props.report.projects);
  const renewals = ref<{ id: string; jurisdiction: string; expiresOn: string }[]>([]);
  const warranties = ref<{ id: string; name: string }[]>([]);
  const error = ref("");
  const saving = ref(false);
  const currencyChoices = ref<{ code: string; decimals: number }[]>([]);
  const attachments = ref<{ id: string; title: string }[]>([]);
  const visits = ref<{ id: string; title: string }[]>([]);
  const nextVisit = ref<string | null>();
  const visitsLoading = ref(false);
  const visitsError = ref(false);
  const initialLoadError = ref(false);
  const termOwnerSearch = ref("");
  const termOwners = ref<{ id: string; name: string }[]>([]);
  const currentTermOwner = ref({ id: itemId, name: "" });
  const termOwnerError = ref(false);
  let termOwnerRequest: AbortController | undefined;
  let termSearchRequest: AbortController | undefined;
  let initialization = 0;
  const request = new AbortController();
  const stockSearch = useItemSearch(api, { liveScope: { tenant: groupId, signal: request.signal, current } });
  const stockResults = computed(() =>
    stockSearch.results.value
      .filter(item => item.id !== itemId && !item.entityType?.isLocation)
      .map(({ id, name }) => ({ id, name }))
  );
  const savedCurrency = props.expense?.currency.toLowerCase();
  let deleteIntent: { id: string; revision: number; key: string } | undefined;
  const key = crypto.randomUUID();
  const categories = Object.values(GarageCostCategory).filter(value => value !== GarageCostCategory.CostLegacy);
  const foreign = computed(() => currency.value !== props.report.currency.toLowerCase());
  const exponent = computed(() => {
    if (props.expense?.currency.toLowerCase() === currency.value && props.expense.amountMinor != null)
      return props.expense.currencyExponent;
    if (!foreign.value) return props.report.currencyExponent;
    return currencyChoices.value.find(candidate => candidate.code.toLowerCase() === currency.value)?.decimals ?? -1;
  });

  async function initialize() {
    if (!current() || request.signal.aborted) return;
    const attempt = ++initialization;
    const olderOwnerRequest = termOwnerRequest;
    const existingStock = stockItem.value;
    const active = () => current() && !request.signal.aborted && initialization === attempt;
    initialLoadError.value = false;
    const [registry, item, ownership, stock] = await Promise.allSettled([
      api.group.currencies(),
      api.items.garageInventory(itemId, groupId, request.signal),
      api.garage.ownership(groupId, itemId, request.signal),
      savedStock && existingStock?.id === savedStock
        ? api.items.garageInventory(savedStock, groupId, request.signal)
        : undefined,
    ]);
    if (!active()) return;
    if (registry.status === "fulfilled" && !registry.value.error) currencyChoices.value = registry.value.data;
    else initialLoadError.value = true;
    if (item.status === "fulfilled" && !item.value.error && item.value.data.id === itemId) {
      attachments.value = item.value.data.attachments ?? [];
    } else initialLoadError.value = true;
    if (currentTermOwner.value.id === itemId && termOwnerRequest === olderOwnerRequest) {
      if (
        ownership.status === "fulfilled" &&
        !ownership.value.error &&
        ownership.value.data.groupId === groupId &&
        ownership.value.data.itemId === itemId
      ) {
        renewals.value = ownership.value.data.terms;
        warranties.value = ownership.value.data.warranties;
      } else initialLoadError.value = true;
    }
    if (
      stock.status === "fulfilled" &&
      stock.value &&
      !stock.value.error &&
      stock.value.data.id === savedStock &&
      stockItem.value === existingStock
    ) {
      stockItem.value = { id: stock.value.data.id, name: stock.value.data.name };
    }
  }

  onMounted(initialize);
  onBeforeUnmount(() => {
    request.abort();
    termOwnerRequest?.abort();
    termSearchRequest?.abort();
  });

  async function loadVisits() {
    if (!current() || request.signal.aborted || visitsLoading.value || nextVisit.value === null) return;
    const cursor = nextVisit.value;
    visitsLoading.value = true;
    visitsError.value = false;
    try {
      const result = await garageRequest(
        api.garage.serviceHistory(
          groupId,
          itemId,
          { ...(cursor ? { cursor } : {}), historicalCursor: FINISHED_SERVICE_HISTORY_CURSOR },
          request.signal
        ),
        request.signal
      );
      if (!result || !current()) return;
      if (result.error || result.data.groupId !== groupId || result.data.itemId !== itemId) {
        visitsError.value = true;
        return;
      }
      const byId = new Map(visits.value.map(visit => [visit.id, visit]));
      for (const { id, title } of result.data.visits) byId.set(id, { id, title });
      visits.value = [...byId.values()];
      nextVisit.value = result.data.nextVisit !== cursor ? (result.data.nextVisit ?? null) : null;
    } catch {
      if (current() && !request.signal.aborted) visitsError.value = true;
    } finally {
      visitsLoading.value = false;
    }
  }

  watch(
    kind,
    value => {
      if (value === "credit" && nextVisit.value === undefined) void loadVisits();
    },
    { immediate: true }
  );

  async function findTermOwners() {
    termSearchRequest?.abort();
    const lookup = new AbortController();
    termSearchRequest = lookup;
    const query = termOwnerSearch.value;
    const active = () =>
      current() && !request.signal.aborted && termSearchRequest === lookup && termOwnerSearch.value === query;
    termOwnerError.value = false;
    try {
      const result = await api.items.getAll({ q: query, pageSize: 25, live: 1 }, groupId, lookup.signal);
      if (!active()) return;
      termOwnerError.value = result.error;
      termOwners.value = result.error
        ? []
        : result.data.items.filter(item => item.id !== itemId).map(item => ({ id: item.id, name: item.name }));
    } catch {
      if (active()) termOwnerError.value = true;
    }
  }

  async function chooseTermOwner(owner: { id: string; name: string }) {
    termSearchRequest?.abort();
    termSearchRequest = undefined;
    termOwnerRequest?.abort();
    const select = new AbortController();
    termOwnerRequest = select;
    const active = () => current() && !request.signal.aborted && termOwnerRequest === select && !select.signal.aborted;
    termOwnerError.value = false;
    try {
      const result = await api.garage.ownership(groupId, owner.id, select.signal);
      if (!active()) return;
      termOwnerError.value = result.error || result.data.groupId !== groupId || result.data.itemId !== owner.id;
      if (!result.error && !termOwnerError.value) {
        currentTermOwner.value = owner;
        termOwners.value = [];
        renewals.value = result.data.terms;
        warranties.value = result.data.warranties;
      }
    } catch {
      if (active()) termOwnerError.value = true;
    }
  }

  async function save() {
    if (!current() || saving.value) return;
    saving.value = true;
    error.value = "";
    try {
      const convertedMinor = foreign.value
        ? minorUnits(
            converted.value,
            convertedPriceExponent(currency.value, props.report.currency, props.report.currencyExponent, props.expense),
            locale.value
          )
        : null;
      const result = await api.garage.saveExpense(
        groupId,
        itemId,
        props.expense?.id,
        {
          kind: kind.value,
          category: category.value,
          date: date.value,
          title: title.value,
          notes: notes.value,
          amountMinor: minorUnits(amount.value, exponent.value, locale.value),
          currency: currency.value,
          convertedMinor,
          conversionSource: convertedMinor == null ? "" : conversionSource.value,
          attachmentId: attachmentId.value || null,
          creditVisitId: kind.value === "credit" ? creditVisit.value || null : null,
          purchaseItemId: kind.value === "expense" ? (stockItem.value?.id ?? null) : null,
          renewalTermId: category.value === GarageCostCategory.CostRegistration ? renewalTerm.value || null : null,
          coverageTermId: coverageTerm.value || null,
          projectId: projectId.value || null,
          expectedRevision: props.expense?.revision ?? 0,
          requestKey: key,
        },
        request.signal
      );
      if (!current() || request.signal.aborted) return;
      if (result.error) {
        error.value = result.status === 409 ? t("ownership.reload") : t("ownership.save_error");
        return;
      }
      emit("saved");
    } catch {
      if (!request.signal.aborted) error.value = t("ownership.save_error");
    } finally {
      saving.value = false;
    }
  }

  async function remove() {
    const target = props.expense;
    if (!target || !current() || saving.value) return;
    const { id, revision } = target;
    const active = () =>
      current() && !request.signal.aborted && props.expense?.id === id && props.expense.revision === revision;
    const { isCanceled } = await confirm.open({
      title: t("confirm.delete_expense"),
      message: t("ownership.delete_expense"),
      tone: "destructive",
    });
    if (isCanceled || !active() || saving.value) return;
    if (deleteIntent?.id !== id || deleteIntent.revision !== revision) {
      deleteIntent = { id, revision, key: crypto.randomUUID() };
    }
    saving.value = true;
    error.value = "";
    try {
      const result = await api.garage.deleteExpense(
        groupId,
        itemId,
        id,
        { expectedRevision: revision, requestKey: deleteIntent.key },
        request.signal
      );
      if (!active()) return;
      if (result.error) error.value = result.status === 409 ? t("ownership.reload") : t("ownership.save_error");
      else emit("saved");
    } catch {
      if (active()) error.value = t("ownership.save_error");
    } finally {
      saving.value = false;
    }
  }
</script>

<template>
  <form class="space-y-4 rounded-lg border p-4" @submit.prevent="save">
    <h3 class="font-semibold">
      {{ t(expense ? "ownership.edit_expense" : "ownership.add_expense") }}
    </h3>
    <p v-if="initialLoadError" role="alert" class="text-sm text-destructive">
      {{ t("ownership.load_error") }}
      <Button type="button" variant="ghost" size="sm" @click="initialize">{{ t("components.overview.retry") }}</Button>
    </p>
    <fieldset :disabled="saving" class="grid gap-3 sm:grid-cols-2">
      <label class="grid gap-1 text-sm"
        >{{ t("ownership.expense_kind") }}
        <select v-model="kind" class="min-h-10 rounded border bg-background px-2">
          <option value="expense">{{ t("ownership.expense") }}</option>
          <option value="credit">{{ t("ownership.credit") }}</option>
        </select>
      </label>
      <label class="grid gap-1 text-sm"
        >{{ t("ownership.category") }}
        <select v-model="category" class="min-h-10 rounded border bg-background px-2">
          <option v-for="option in categories" :key="option" :value="option">
            {{ t(`ownership.categories.${option}`) }}
          </option>
        </select>
      </label>
      <label class="grid gap-1 text-sm"
        >{{ t("ownership.description") }}<Input v-model="title" required maxlength="255"
      /></label>
      <label class="grid gap-1 text-sm"
        >{{ t("ownership.date") }}<Input v-model="date" type="date" required :max="report.today"
      /></label>
      <label class="grid gap-1 text-sm"
        >{{ t("ownership.amount")
        }}<Input v-model="amount" inputmode="decimal" :placeholder="t('ownership.missing_amount')"
      /></label>
      <label class="grid gap-1 text-sm"
        >{{ t("ownership.currency") }}
        <select v-model="currency" class="min-h-10 rounded border bg-background px-2">
          <option :value="report.currency.toLowerCase()">
            {{ report.currency.toUpperCase() }}
          </option>
          <option
            v-if="
              savedCurrency &&
              savedCurrency !== report.currency.toLowerCase() &&
              !currencyChoices.some(item => item.code.toLowerCase() === savedCurrency)
            "
            :value="savedCurrency"
          >
            {{ savedCurrency.toUpperCase() }}
          </option>
          <option
            v-for="choice in currencyChoices.filter(item => item.code.toLowerCase() !== report.currency.toLowerCase())"
            :key="choice.code"
            :value="choice.code.toLowerCase()"
          >
            {{ choice.code.toUpperCase() }}
          </option>
        </select>
      </label>
      <p v-if="exponent > 8" class="text-sm text-muted-foreground sm:col-span-2">
        {{ t("ownership.warnings.unsupported_currency_precision") }}
      </p>
      <template v-if="foreign">
        <label class="grid gap-1 text-sm"
          >{{
            t("ownership.converted", {
              currency: report.currency.toUpperCase(),
            })
          }}
          <Input v-model="converted" inputmode="decimal" />
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("ownership.conversion_source")
          }}<Input v-model="conversionSource" maxlength="255" :required="converted !== ''"
        /></label>
      </template>
      <label class="grid gap-1 text-sm sm:col-span-2"
        >{{ t("ownership.notes") }}
        <textarea v-model="notes" class="min-h-20 rounded border bg-background p-2" maxlength="2500" />
      </label>
      <details class="space-y-2 sm:col-span-2">
        <summary class="cursor-pointer text-sm font-medium">
          {{ t("ownership.expense_links") }}
        </summary>
        <label class="grid gap-1 text-sm"
          >{{ t("ownership.receipt") }}
          <select v-model="attachmentId" class="min-h-10 rounded border bg-background px-2">
            <option value="">{{ t("ownership.none") }}</option>
            <option v-for="file in attachments" :key="file.id" :value="file.id">
              {{ file.title }}
            </option>
          </select>
        </label>
        <label v-if="category === GarageCostCategory.CostRegistration" class="grid gap-1 text-sm">
          {{ t("ownership.renewal_term") }}
          <select v-model="renewalTerm" class="min-h-10 rounded border bg-background px-2">
            <option value="">{{ t("ownership.none") }}</option>
            <option v-if="renewalTerm && !renewals.some(term => term.id === renewalTerm)" :value="renewalTerm">
              {{ t("ownership.current_link") }}
            </option>
            <option v-for="term in renewals" :key="term.id" :value="term.id">
              {{ [term.jurisdiction, term.expiresOn].filter(Boolean).join(" · ") }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm">
          {{ t("ownership.coverage_term") }}
          <select v-model="coverageTerm" class="min-h-10 rounded border bg-background px-2">
            <option value="">{{ t("ownership.none") }}</option>
            <option v-if="coverageTerm && !warranties.some(term => term.id === coverageTerm)" :value="coverageTerm">
              {{ t("ownership.current_link") }}
            </option>
            <option v-for="term in warranties" :key="term.id" :value="term.id">{{ term.name }}</option>
          </select>
        </label>
        <details class="space-y-2">
          <summary class="cursor-pointer text-sm">{{ t("ownership.term_owners.title") }}</summary>
          <p v-if="currentTermOwner.name" class="text-sm">
            {{ currentTermOwner.name }}
            <Button type="button" variant="ghost" size="sm" @click="chooseTermOwner({ id: itemId, name: '' })">
              {{ t("ownership.term_owners.reset") }}
            </Button>
          </p>
          <div class="flex flex-wrap gap-2">
            <Input v-model="termOwnerSearch" :aria-label="t('ownership.term_owners.search')" class="max-w-64" />
            <Button type="button" variant="outline" @click="findTermOwners">
              {{ t("ownership.term_owners.search") }}
            </Button>
          </div>
          <p v-if="termOwnerError" role="alert" class="text-sm text-destructive">
            {{ t("ownership.term_owners.error") }}
          </p>
          <ul v-if="termOwners.length">
            <li v-for="result in termOwners" :key="result.id">
              <Button type="button" variant="ghost" size="sm" @click="chooseTermOwner(result)">{{
                result.name
              }}</Button>
            </li>
          </ul>
        </details>
        <label v-if="projects.length || projectId" class="grid gap-1 text-sm">
          {{ t("ownership.projects.related_project") }}
          <select v-model="projectId" class="min-h-10 rounded border bg-background px-2">
            <option value="">{{ t("ownership.none") }}</option>
            <option v-if="projectId && !projects.some(project => project.id === projectId)" :value="projectId">
              {{ t("ownership.current_link") }}
            </option>
            <option v-for="project in projects" :key="project.id" :value="project.id">{{ project.name }}</option>
          </select>
        </label>
        <div v-if="kind === 'credit'" class="grid justify-items-start gap-1 text-sm" :aria-busy="visitsLoading">
          <label class="grid w-full gap-1">
            {{ t("ownership.credit_visit") }}
            <select v-model="creditVisit" class="min-h-10 rounded border bg-background px-2">
              <option value="">{{ t("ownership.none") }}</option>
              <option
                v-if="expense?.creditVisitId && !visits.some(visit => visit.id === expense?.creditVisitId)"
                :value="expense.creditVisitId"
              >
                {{ t("ownership.current_link") }}
              </option>
              <option v-for="visit in visits" :key="visit.id" :value="visit.id">{{ visit.title }}</option>
            </select>
          </label>
          <p v-if="visitsError" role="alert" class="text-destructive">{{ t("service_log.load_error") }}</p>
          <Button
            v-if="visitsError || nextVisit"
            type="button"
            variant="outline"
            size="sm"
            :disabled="visitsLoading"
            @click="loadVisits"
          >
            {{ t(visitsError ? "garage.retry" : "garage.schedules.load_more_work") }}
          </Button>
        </div>
        <ItemSelector
          v-else
          v-model:search="stockSearch.query.value"
          v-model="stockItem"
          :label="t('ownership.stock_purchase')"
          :items="stockResults"
          item-text="name"
          item-value="id"
          :is-loading="stockSearch.isLoading.value"
          :search-outcome="stockSearch.searchOutcome.value"
          :trigger-search="stockSearch.triggerSearch"
        />
      </details>
    </fieldset>
    <p v-if="error" role="alert" class="text-sm text-destructive">
      {{ error }}
    </p>
    <div class="flex flex-wrap gap-2">
      <Button type="submit" :disabled="saving">{{ t("global.save") }}</Button>
      <Button type="button" variant="outline" @click="emit('close')">{{ t("global.cancel") }}</Button>
      <Button v-if="expense" type="button" variant="destructive" :disabled="saving" @click="remove">{{
        t("global.delete")
      }}</Button>
    </div>
  </form>
</template>
