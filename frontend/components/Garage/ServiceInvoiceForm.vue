<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import ServiceOperationEditor from "~/components/Garage/ServiceOperationEditor.vue";
  import { Button } from "~/components/ui/button";
  import {
    convertedPriceExponent,
    decimalAmount,
    minorUnits,
    serviceLineDrafts,
    serviceLinePayloads,
    type ServiceLineDraft,
  } from "~/lib/garage-service";
  import type {
    EntitySummary,
    EvidenceLink,
    ItemAttachment,
    ServiceInvoiceView,
    ServiceProvider,
    ServiceVisit,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    groupId: string;
    itemId: string;
    currency: string;
    exponent: number;
    today: string;
    providers: ServiceProvider[];
    attachments: ItemAttachment[];
    invoice?: ServiceInvoiceView;
  }>();
  const emit = defineEmits<{ close: []; saved: [] }>();
  const { t } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  const {
    currency: transactionCurrency,
    foreign,
    choices: currencyChoices,
    priceExponent,
  } = useGaragePriceCurrency(props.currency, props.exponent, props.invoice, () => current.value);
  const total = ref(decimalAmount(props.invoice?.totalMinor, priceExponent.value));
  const number = ref(props.invoice?.number ?? "");
  const providerId = ref(props.invoice?.providerId ?? "");
  const evidence = ref<EvidenceLink[]>(props.invoice?.evidence?.map(link => ({ ...link })) ?? []);
  const receipt = ref("");
  const search = ref("");
  const items = ref<EntitySummary[]>([]);
  const itemNames = ref<Record<string, string>>({});
  const key = ref(crypto.randomUUID());
  const error = ref("");
  const busy = ref(false);

  type Allocation = {
    key: string;
    item: string;
    title: string;
    day: string;
    payer: string;
    amount: string;
    lines: ServiceLineDraft[];
    converted: string;
    conversionSource: string;
    visit?: ServiceVisit;
  };
  const blank = (item = ""): Allocation => ({
    key: crypto.randomUUID(),
    item,
    title: "",
    day: props.today,
    payer: "current_owner",
    amount: "",
    lines: [],
    converted: "",
    conversionSource: "",
  });
  const allocations = ref<Allocation[]>(
    props.invoice?.visits.map(visit => ({
      key: visit.id,
      item: visit.itemId,
      lines: serviceLineDrafts(visit.lines, visit.currencyExponent),
      title: visit.title,
      day: String(visit.date),
      payer: visit.payer,
      amount: decimalAmount(visit.totalMinor, visit.currencyExponent),
      converted: decimalAmount(visit.converted?.amountMinor, visit.converted?.currencyExponent ?? props.exponent),
      conversionSource: visit.conversionSource ?? "",
      visit,
    })) ?? [blank(props.itemId), blank()]
  );

  watch(search, () => void searchItems(), { immediate: true });
  async function searchItems() {
    const query = search.value;
    const response = await api.items.getAll(
      {
        ...(query ? { q: query } : {}),
        pageSize: 40,
        isLocation: false,
        live: 1,
      },
      props.groupId
    );
    if (!current.value || search.value !== query || response.error) return;
    items.value = response.data.items.filter(item => item.quantity === 1 && !item.archived);
    for (const item of items.value) itemNames.value[item.id] = item.name;
  }

  onMounted(async () => {
    const ids = [...new Set(allocations.value.map(row => row.item).filter(Boolean))];
    const result = await Promise.all(ids.map(async id => [id, await api.items.getLive(id, props.groupId)] as const));
    if (!current.value) return;
    for (const [id, response] of result) if (!response.error) itemNames.value[id] = response.data.name;
  });

  const remainder = computed(() => {
    try {
      const paid = minorUnits(total.value, priceExponent.value);
      if (paid == null) return "";
      const allocated = allocations.value.reduce(
        (sum, row) => sum + (minorUnits(row.amount, priceExponent.value) ?? 0),
        0
      );
      return decimalAmount(paid - allocated, priceExponent.value);
    } catch {
      return "";
    }
  });

  async function changeItem(row: Allocation, select: HTMLSelectElement) {
    const item = select.value;
    const previous = row.item;
    select.value = previous;
    if (!current.value || previous === item) return;
    if (row.lines.length) {
      const answer = await confirm.open(t("service_log.change_allocation_item"));
      if (answer.isCanceled || !current.value || row.item !== previous) return;
    }
    row.lines = [];
    row.item = item;
  }

  async function save() {
    if (!current.value || busy.value) return;
    busy.value = true;
    error.value = "";
    try {
      const amount = minorUnits(total.value, priceExponent.value);
      if (amount == null) throw new Error(t("service_log.invoice_total_required"));
      const rows = allocations.value.map(row => {
        const convertedExponent = convertedPriceExponent(
          transactionCurrency.value,
          props.currency,
          props.exponent,
          row.visit
        );
        return {
          itemId: row.item,
          visitId: row.visit?.id,
          visit: {
            title: row.title,
            date: row.day,
            payer: row.payer,
            costKind:
              row.visit?.costKind === "no_charge" && minorUnits(row.amount, priceExponent.value) === 0
                ? "no_charge"
                : "actual",
            currency: transactionCurrency.value,
            ...(foreign.value && row.converted !== ""
              ? {
                  converted: {
                    amountMinor: minorUnits(row.converted, convertedExponent) ?? 0,
                    currency: props.currency,
                    currencyExponent: convertedExponent,
                  },
                  conversionSource: row.conversionSource,
                }
              : {}),
            totalMinor: minorUnits(row.amount, priceExponent.value),
            requestKey: key.value,
            expectedRevision: row.visit?.revision ?? 0,
            notes: row.visit?.notes ?? "",
            lines: serviceLinePayloads(row.lines, priceExponent.value, t("service_log.operation_required")),
            evidence: row.visit?.evidence ?? [],
            invoiceNumber: number.value,
            confirmLegacyDate: false,
            reading: row.visit?.reading ? { readingId: row.visit.reading.id, confirmSameDay: false } : undefined,
          },
        };
      });
      const result = await api.garage.saveServiceInvoice(props.groupId, props.invoice?.id, {
        requestKey: key.value,
        expectedRevision: props.invoice?.revision ?? 0,
        currency: transactionCurrency.value,
        totalMinor: amount,
        number: number.value,
        providerId: providerId.value || undefined,
        items: rows,
        evidence: evidence.value,
      });
      if (!current.value) return;
      if (result.error) error.value = (result.data as { error?: string })?.error || t("service_log.save_error");
      else emit("saved");
    } catch (err) {
      error.value = err instanceof Error ? err.message : t("service_log.save_error");
    } finally {
      busy.value = false;
    }
  }

  async function unlink(index: number) {
    const answer = await confirm.open(t("service_log.unlink_confirm"));
    if (!answer.isCanceled && current.value) evidence.value.splice(index, 1);
  }

  async function remove() {
    if (!current.value || !props.invoice) return;
    const answer = await confirm.open(t("service_log.delete_invoice_confirm"));
    if (answer.isCanceled || !current.value) return;
    const result = await api.garage.deleteServiceInvoice(props.groupId, props.invoice.id, {
      requestKey: crypto.randomUUID(),
      expectedRevision: props.invoice.revision,
    });
    if (!current.value) return;
    if (result.error) error.value = t("service_log.save_error");
    else emit("saved");
  }

  watch(
    [total, transactionCurrency, number, providerId, evidence, allocations],
    () => {
      key.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );
</script>

<template>
  <form class="space-y-4 rounded border p-4" @submit.prevent="save">
    <h3 class="font-semibold">{{ t("service_log.shared_invoice") }}</h3>
    <fieldset :disabled="!current || busy" class="space-y-4">
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="grid gap-1"
          >{{ t("service_log.invoice")
          }}<input
            v-model="number"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            maxlength="200"
        /></label>
        <label class="grid gap-1"
          >{{ t("ownership.currency") }}
          <select v-model="transactionCurrency" class="min-h-10 rounded border bg-background px-2">
            <option v-for="choice in currencyChoices" :key="choice" :value="choice">
              {{ choice.toUpperCase() }}
            </option>
          </select>
        </label>
        <label class="grid gap-1"
          >{{
            t("service_log.total", {
              currency: transactionCurrency.toUpperCase(),
            })
          }}<input
            v-model="total"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            required
            inputmode="decimal"
        /></label>
        <label class="grid gap-1"
          >{{ t("service_log.provider") }}
          <select
            v-model="providerId"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
          >
            <option value="">{{ t("service_log.none") }}</option>
            <option v-for="p in providers.filter(p => !p.retired || p.id === providerId)" :key="p.id" :value="p.id">
              {{ p.name }}
            </option>
          </select>
        </label>
        <label v-if="!invoice" class="grid gap-1"
          >{{ t("service_log.find_item")
          }}<input
            v-model="search"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            type="search"
        /></label>
      </div>
      <fieldset
        v-for="(row, i) in allocations"
        :key="row.key"
        class="grid min-w-0 gap-3 rounded border p-3 sm:grid-cols-2"
      >
        <legend class="px-1">
          {{ t("service_log.allocation", { number: i + 1 }) }}
        </legend>
        <label class="grid min-w-0 gap-1"
          >{{ t("service_log.item") }}
          <select
            :value="row.item"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            required
            :disabled="!!invoice"
            @change="changeItem(row, $event.target as HTMLSelectElement)"
          >
            <option value="">{{ t("service_log.choose") }}</option>
            <option v-if="row.item && !items.some(item => item.id === row.item)" :value="row.item">
              {{ itemNames[row.item] ?? row.item }}
            </option>
            <option v-for="item in items" :key="item.id" :value="item.id">
              {{ item.name }}
            </option>
          </select>
        </label>
        <label class="grid gap-1"
          >{{ t("service_log.title")
          }}<input
            v-model="row.title"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            required
            maxlength="255"
        /></label>
        <label class="grid gap-1"
          >{{ t("service_log.date")
          }}<input
            v-model="row.day"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            type="date"
            required
            :max="today"
        /></label>
        <label class="grid gap-1"
          >{{ t("service_log.amount")
          }}<input
            v-model="row.amount"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            required
            inputmode="decimal"
        /></label>
        <label class="grid gap-1"
          >{{ t("service_log.payer") }}
          <select v-model="row.payer" class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground">
            <option v-for="value in ['current_owner', 'previous_owner', 'unknown']" :key="value" :value="value">
              {{ t(`service_log.payers.${value}`) }}
            </option>
          </select>
        </label>
        <div v-if="foreign" class="grid gap-2 sm:grid-cols-2">
          <label class="grid gap-1"
            >{{ t("ownership.converted", { currency: currency.toUpperCase() }) }}
            <input v-model="row.converted" inputmode="decimal" class="min-h-10 rounded border bg-background px-2" />
          </label>
          <label class="grid gap-1"
            >{{ t("ownership.conversion_source") }}
            <input
              v-model="row.conversionSource"
              :required="row.converted !== ''"
              maxlength="255"
              class="min-h-10 rounded border bg-background px-2"
            />
          </label>
        </div>
        <ServiceOperationEditor
          v-if="row.item"
          :key="row.item"
          v-model="row.lines"
          :item-id="row.item"
          :day="row.day"
          :group-id="groupId"
          price-lines
          class="sm:col-span-2"
        />
        <Button
          v-if="!invoice && allocations.length > 2"
          type="button"
          variant="outline"
          size="sm"
          @click="allocations.splice(i, 1)"
          >{{ t("service_log.remove_line") }}</Button
        >
      </fieldset>
      <Button
        v-if="!invoice && allocations.length < 25"
        type="button"
        variant="outline"
        @click="allocations.push(blank())"
        >{{ t("service_log.add_allocation") }}</Button
      >
      <p v-if="remainder" aria-live="polite">
        {{ t("service_log.unallocated", { amount: remainder }) }}
      </p>
      <ul v-if="evidence.length" class="space-y-2">
        <li v-for="(link, i) in evidence" :key="link.attachmentId" class="flex flex-wrap gap-2">
          {{ attachments.find(a => a.id === link.attachmentId)?.title ?? t("service_log.linked_file") }}
          <Button type="button" variant="outline" size="sm" @click="unlink(i)">{{ t("service_log.unlink") }}</Button>
        </li>
      </ul>
      <div v-if="attachments.length" class="flex flex-wrap items-end gap-2">
        <label class="grid gap-1"
          >{{ t("service_log.receipt") }}
          <select v-model="receipt" class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground">
            <option value="">{{ t("service_log.choose") }}</option>
            <option v-for="a in attachments" :key="a.id" :value="a.id">
              {{ a.title }}
            </option>
          </select>
        </label>
        <Button
          type="button"
          variant="outline"
          :disabled="!receipt || evidence.some(link => link.attachmentId === receipt)"
          @click="evidence.push({ attachmentId: receipt, kind: 'receipt' })"
          >{{ t("service_log.link_file") }}</Button
        >
      </div>
      <p v-if="error" role="alert" class="text-sm text-destructive">
        {{ error }}
      </p>
      <div class="flex flex-wrap gap-2">
        <Button v-write-guard type="submit">{{ t("service_log.save") }}</Button>
        <Button v-if="invoice" v-write-guard type="button" variant="outline" @click="remove">{{
          t("service_log.delete_invoice")
        }}</Button>
        <Button type="button" variant="ghost" @click="emit('close')">{{ t("service_log.cancel") }}</Button>
      </div>
    </fieldset>
  </form>
</template>
