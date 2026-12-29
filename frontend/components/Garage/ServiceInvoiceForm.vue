<script setup lang="ts">
  import { validateServiceForm } from "~/lib/service-form";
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
    GarageReceiptDetail,
    InvoiceReceiptInput,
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
  const { t, locale } = useI18n();
  const api = useUserApi();
  const confirm = useConfirm();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const disposed = ref(false);
  const current = computed(
    () => !disposed.value && !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  let scope = new AbortController();
  watch(
    current,
    allowed => {
      scope.abort();
      if (allowed) scope = new AbortController();
    },
    { immediate: true, flush: "sync" }
  );
  onBeforeUnmount(() => {
    disposed.value = true;
    scope.abort();
  });
  const isCurrent = (signal: AbortSignal) => current.value && !signal.aborted;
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
  const detailTypes = ref<GarageReceiptDetail[]>([]);
  const details = ref<(InvoiceReceiptInput & { id: string })[]>(
    (props.invoice?.details ?? []).map(line => ({
      id: crypto.randomUUID(),
      key: line.key,
      answers: { ...line.answers },
      notes: line.notes,
    }))
  );
  const detailsReady = ref(false);
  const detailsLoadFailed = ref(false);
  const detailsEdited = ref(false);
  watch(
    current,
    async (allowed, _, onCleanup) => {
      if (!allowed) return;
      const controller = new AbortController();
      onCleanup(() => controller.abort());
      const signal = controller.signal;
      detailsLoadFailed.value = false;
      try {
        const result = await garageRequest(api.garage.serviceReceiptDetails(props.groupId, signal), signal);
        if (!isCurrent(signal) || !result) return;
        detailsLoadFailed.value = result.error;
        if (!result.error) {
          detailTypes.value = result.data.filter(detail => detail.invoiceWide);
          detailsReady.value = true;
        }
      } catch {
        if (isCurrent(signal)) detailsLoadFailed.value = true;
      }
    },
    { immediate: true, flush: "sync" }
  );
  function addInvoiceDetail() {
    const first = detailTypes.value[0];
    if (first && details.value.length < 100) {
      details.value.push({
        id: crypto.randomUUID(),
        key: first.key,
        answers: {},
        notes: "",
      });
    }
  }
  const search = ref("");
  const items = ref<EntitySummary[]>([]);
  const itemNames = ref<Record<string, string>>({});
  const key = ref(crypto.randomUUID());
  const error = ref("");
  const busy = ref(false);
  defineExpose({ busy });
  const form = ref<HTMLFormElement>();

  type Allocation = {
    key: string;
    item: string;
    title: string;
    notes: string;
    day: string;
    payer: string;
    amount: string;
    lines: ServiceLineDraft[];
    converted: string;
    conversionSource: string;
    preserveReading: boolean;
    visit?: ServiceVisit;
  };
  const blank = (item = ""): Allocation => ({
    key: crypto.randomUUID(),
    item,
    title: "",
    notes: "",
    day: props.today,
    payer: "current_owner",
    amount: "",
    lines: [],
    converted: "",
    conversionSource: "",
    preserveReading: false,
  });
  const allocations = ref<Allocation[]>(
    props.invoice?.visits.map(visit => ({
      key: visit.id,
      item: visit.itemId,
      lines: serviceLineDrafts(visit.lines, visit.currencyExponent),
      title: visit.title,
      notes: visit.notes,
      day: String(visit.date),
      payer: visit.payer,
      amount: decimalAmount(visit.totalMinor, visit.currencyExponent),
      converted: decimalAmount(visit.converted?.amountMinor, visit.converted?.currencyExponent ?? props.exponent),
      conversionSource: visit.conversionSource ?? "",
      preserveReading: !!visit.reading,
      visit,
    })) ?? [blank(props.itemId), blank()]
  );

  watch(
    [search, current],
    async ([query, allowed], _, onCleanup) => {
      if (!allowed) return;
      const controller = new AbortController();
      const signal = controller.signal;
      onCleanup(() => controller.abort());
      try {
        const response = await garageRequest(
          api.items.getAll(
            {
              ...(query ? { q: query } : {}),
              pageSize: 40,
              isLocation: false,
              live: 1,
            },
            props.groupId,
            signal
          ),
          signal
        );
        if (!isCurrent(signal) || search.value !== query || !response || response.error) return;
        items.value = response.data.items.filter(item => item.quantity === 1 && !item.archived);
        for (const item of items.value) itemNames.value[item.id] = item.name;
      } catch {
        // Existing choices and item IDs remain available if search fails.
      }
    },
    { immediate: true, flush: "sync" }
  );

  onMounted(async () => {
    const signal = scope.signal;
    if (!isCurrent(signal)) return;
    const ids = [...new Set(allocations.value.map(row => row.item).filter(Boolean))];
    try {
      const result = await garageRequest(
        Promise.all(ids.map(async id => [id, await api.items.garageInventory(id, props.groupId, signal)] as const)),
        signal
      );
      if (!isCurrent(signal) || !result) return;
      for (const [id, response] of result) if (!response.error) itemNames.value[id] = response.data.name;
    } catch {
      // The original item IDs remain selectable even when names are unavailable.
    }
  });

  const remainder = computed(() => {
    try {
      const paid = minorUnits(total.value, priceExponent.value, locale.value);
      if (paid == null) return "";
      const allocated = allocations.value.reduce(
        (sum, row) => sum + (minorUnits(row.amount, priceExponent.value, locale.value) ?? 0),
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
    const signal = scope.signal;
    select.value = previous;
    if (!isCurrent(signal) || busy.value || previous === item) return;
    if (row.lines.length) {
      const answer = await confirm.open({
        title: t("confirm.change_item"),
        message: t("service_log.change_allocation_item"),
        tone: "destructive",
      });
      if (
        answer.isCanceled ||
        !isCurrent(signal) ||
        busy.value ||
        row.item !== previous ||
        !allocations.value.includes(row)
      )
        return;
    }
    row.lines = [];
    row.item = item;
  }

  const referenceAmounts = reactive<Record<string, string>>({});
  function setReferenceAmount(detail: InvoiceReceiptInput & { id: string }, value: string) {
    referenceAmounts[detail.id] = value;
  }

  async function save() {
    const signal = scope.signal;
    if (!isCurrent(signal) || busy.value) return;
    error.value = "";
    if (!(await validateServiceForm(form.value)) || !isCurrent(signal) || busy.value) return;
    busy.value = true;
    try {
      const amount = minorUnits(total.value, priceExponent.value, locale.value);
      if (amount == null) throw new Error(t("service_log.invoice_total_required"));
      const rows = allocations.value.map(row => {
        const reveal = () => {
          const section = document.getElementById("service-allocation-" + row.key);
          if (section instanceof HTMLDetailsElement) section.open = true;
        };
        const invalid = row.lines.find(line => line.partSelectionInvalid || !line.definition || line.packagePending);
        if (invalid) {
          reveal();
          const line = document.getElementById("service-line-" + invalid.id);
          if (line instanceof HTMLDetailsElement) line.open = true;
          throw new Error(
            t(
              invalid.partSelectionInvalid
                ? "garage_parts.choose_valid_part"
                : invalid.packagePending
                  ? "service_log.package_pending"
                  : "service_log.operation_required"
            )
          );
        }
        if (row.preserveReading && row.visit?.reading && row.day !== String(row.visit.date)) {
          reveal();
          throw new Error(t("service_log.unlink_reading_for_date"));
        }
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
              row.visit?.costKind === "no_charge" && minorUnits(row.amount, priceExponent.value, locale.value) === 0
                ? "no_charge"
                : "actual",
            currency: transactionCurrency.value,
            ...(foreign.value && row.converted !== ""
              ? {
                  converted: {
                    amountMinor: minorUnits(row.converted, convertedExponent, locale.value) ?? 0,
                    currency: props.currency,
                    currencyExponent: convertedExponent,
                  },
                  conversionSource: row.conversionSource,
                }
              : {}),
            totalMinor: minorUnits(row.amount, priceExponent.value, locale.value),
            requestKey: key.value,
            expectedRevision: row.visit?.revision ?? 0,
            notes: row.notes,
            lines: serviceLinePayloads(
              row.lines,
              priceExponent.value,
              t("service_log.operation_required"),
              t("service_log.package_pending"),
              locale.value
            ),
            replaceReceiptLines: true,
            evidence: row.visit?.evidence ?? [],
            invoiceNumber: number.value,
            confirmLegacyDate: false,
            reading:
              row.preserveReading && row.visit?.reading
                ? { readingId: row.visit.reading.id, confirmSameDay: false }
                : undefined,
          },
        };
      });
      const result = await garageRequest(
        api.garage.saveServiceInvoice(
          props.groupId,
          props.invoice?.id,
          {
            requestKey: key.value,
            expectedRevision: props.invoice?.revision ?? 0,
            currency: transactionCurrency.value,
            totalMinor: amount,
            number: number.value,
            providerId: providerId.value || undefined,
            items: rows,
            evidence: evidence.value,
            // Catalog availability alone is not an edit. Omitting unchanged
            // details preserves them on the server and keeps an ambiguous-save
            // retry's body and request key identical when the catalog loads.
            details: detailsEdited.value
              ? details.value.map(({ id, key, answers, notes }) => {
                  const stated = referenceAmounts[id];
                  const reference =
                    stated === undefined
                      ? answers.stated_amount?.value
                      : minorUnits(stated, priceExponent.value, locale.value)?.toString();
                  const savedAnswers = Object.fromEntries(
                    Object.entries(answers).filter(([field, value]) => field !== "stated_amount" && value.value !== "")
                  );
                  if (reference !== undefined) savedAnswers.stated_amount = { value: reference };
                  return { key, notes, answers: savedAnswers };
                })
              : undefined,
          },
          signal
        ),
        signal
      );
      if (!isCurrent(signal) || !result) return;
      if (result.error) error.value = (result.data as { error?: string })?.error || t("service_log.save_error");
      else emit("saved");
    } catch (err) {
      if (isCurrent(signal)) error.value = err instanceof Error ? err.message : t("service_log.save_error");
    } finally {
      busy.value = false;
    }
  }

  async function unlink(index: number) {
    const signal = scope.signal;
    const link = evidence.value[index];
    if (!link || !isCurrent(signal) || busy.value) return;
    const answer = await confirm.open({
      title: t("confirm.remove_evidence_link"),
      message: t("service_log.unlink_confirm"),
      tone: "default",
    });
    if (answer.isCanceled || !isCurrent(signal) || busy.value) return;
    const found = evidence.value.findIndex(candidate => candidate.attachmentId === link.attachmentId);
    if (found >= 0) evidence.value.splice(found, 1);
  }

  async function remove() {
    const signal = scope.signal;
    const invoice = props.invoice;
    if (!isCurrent(signal) || busy.value || !invoice) return;
    const answer = await confirm.open({
      title: t("service_log.delete_invoice"),
      message: t("service_log.delete_invoice_confirm"),
      tone: "destructive",
    });
    if (answer.isCanceled || !isCurrent(signal) || busy.value) return;
    busy.value = true;
    try {
      const result = await garageRequest(
        api.garage.deleteServiceInvoice(
          props.groupId,
          invoice.id,
          {
            requestKey: crypto.randomUUID(),
            expectedRevision: invoice.revision,
          },
          signal
        ),
        signal
      );
      if (!isCurrent(signal) || !result) return;
      if (result.error) error.value = t("service_log.save_error");
      else emit("saved");
    } catch {
      if (isCurrent(signal)) error.value = t("service_log.save_error");
    } finally {
      busy.value = false;
    }
  }

  watch(
    [total, transactionCurrency, number, providerId, evidence, allocations],
    () => {
      key.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );
  watch(
    [details, referenceAmounts],
    () => {
      detailsEdited.value = true;
      key.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );
</script>

<template>
  <form ref="form" novalidate class="space-y-4 rounded border p-4" @submit.prevent="save">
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
      <p v-if="remainder" class="rounded-md bg-muted p-3 text-sm" aria-live="polite">
        {{ t("service_log.unallocated", { amount: remainder }) }}
      </p>
      <details
        v-for="(row, i) in allocations"
        :id="'service-allocation-' + row.key"
        :key="row.key"
        :open="!invoice || row.item === itemId"
        class="min-w-0 rounded-md border"
      >
        <summary class="cursor-pointer break-words px-3 py-2 text-sm font-medium">
          {{
            itemNames[row.item] ||
            items.find(item => item.id === row.item)?.name ||
            row.title ||
            t("service_log.allocation", { number: i + 1 })
          }}
          <span v-if="row.amount" class="text-muted-foreground">
            · {{ row.amount }} {{ transactionCurrency.toUpperCase() }}</span
          >
        </summary>
        <fieldset
          class="grid min-w-0 gap-3 border-t p-3 sm:grid-cols-2"
          :aria-label="t('service_log.allocation', { number: i + 1 })"
        >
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
          <div v-if="row.visit?.reading" class="space-y-1 sm:col-span-2">
            <label class="flex items-center gap-2">
              <input v-model="row.preserveReading" type="checkbox" />{{ t("service_log.keep_reading") }}
            </label>
            <p v-if="row.preserveReading && row.day !== String(row.visit.date)" class="text-sm text-destructive">
              {{ t("service_log.unlink_reading_for_date") }}
            </p>
          </div>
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
            <select
              v-model="row.payer"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            >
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
          <label class="grid gap-1 sm:col-span-2">
            {{ t("service_log.notes") }}
            <textarea
              v-model="row.notes"
              maxlength="2500"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm"
            />
          </label>
          <ServiceOperationEditor
            v-if="row.item"
            :key="row.item"
            v-model="row.lines"
            compact
            :item-id="row.item"
            :day="row.day"
            :group-id="groupId"
            price-lines
            :price-exponent="priceExponent"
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
      </details>
      <Button
        v-if="!invoice && allocations.length < 25"
        type="button"
        variant="outline"
        @click="allocations.push(blank())"
        >{{ t("service_log.add_allocation") }}</Button
      >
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
      <p v-if="detailsLoadFailed" role="alert" class="text-sm text-destructive">
        {{ t("service_log.load_error") }}
      </p>
      <section v-if="detailsReady" class="space-y-2">
        <h4 class="font-medium">{{ t("service_log.invoice_details") }}</h4>
        <fieldset
          v-for="(detail, index) in details"
          :key="detail.id"
          class="grid gap-2 rounded border p-2 sm:grid-cols-2"
        >
          <label class="grid gap-1">
            {{ t("service_log.receipt_detail") }}
            <select
              v-model="detail.key"
              class="min-w-0 rounded border bg-background p-2"
              @change="
                detail.answers = {};
                delete referenceAmounts[detail.id];
              "
            >
              <option v-for="option in detailTypes" :key="option.key" :value="option.key">
                {{ option.label }}
              </option>
            </select>
          </label>
          <label
            v-for="field in detailTypes.find(option => option.key === detail.key)?.fields"
            :key="field.id"
            class="grid gap-1"
          >
            {{ field.label }}
            <input
              v-if="field.id === 'stated_amount'"
              :value="
                referenceAmounts[detail.id] ??
                decimalAmount(
                  detail.answers[field.id]?.value ? Number(detail.answers[field.id]?.value) : undefined,
                  priceExponent
                )
              "
              inputmode="decimal"
              class="min-w-0 rounded border bg-background p-2"
              @input="setReferenceAmount(detail, ($event.target as HTMLInputElement).value)"
            />
            <select
              v-else-if="field.type === 'enum'"
              :value="detail.answers[field.id]?.value ?? ''"
              class="min-w-0 rounded border bg-background p-2"
              @change="
                detail.answers[field.id] = {
                  value: ($event.target as HTMLSelectElement).value,
                }
              "
            >
              <option value="">{{ t("service_log.unknown") }}</option>
              <option v-for="choice in field.choices ?? []" :key="choice">
                {{ choice }}
              </option>
            </select>
            <input
              v-else
              :value="detail.answers[field.id]?.value ?? ''"
              maxlength="1500"
              class="min-w-0 rounded border bg-background p-2"
              @input="
                detail.answers[field.id] = {
                  value: ($event.target as HTMLInputElement).value,
                }
              "
            />
          </label>
          <label class="grid gap-1">
            {{ t("service_log.line_notes") }}
            <input v-model="detail.notes" maxlength="1500" class="min-w-0 rounded border bg-background p-2" />
          </label>
          <Button type="button" variant="outline" size="sm" @click="details.splice(index, 1)">{{
            t("service_log.remove_line")
          }}</Button>
        </fieldset>
        <Button type="button" variant="outline" size="sm" :disabled="details.length >= 100" @click="addInvoiceDetail">
          {{ t("service_log.add_receipt_detail") }}
        </Button>
      </section>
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
