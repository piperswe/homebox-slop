<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import type {
    EntityOut,
    GarageOperationDefinition,
    GarageServiceAnswer,
    HistoricalService,
    ServiceInvoiceView,
    ServiceLineView,
    ServiceVisit,
  } from "~/lib/api/types/data-contracts";
  import { formattedServiceAmount } from "~/lib/garage-service";
  import { usageDate, usageDecimal } from "~/lib/garage-usage";

  const props = defineProps<{
    record: ServiceVisit | HistoricalService;
    groupId: string;
    currency: string;
    exponent: number;
  }>();
  const api = useUserApi();
  const { t } = useI18n();
  const { operationLabel, operationFieldLabel } = useServiceOperationLabels();
  const visit = computed(() => ("date" in props.record ? props.record : undefined));
  const history = computed(() => ("precision" in props.record ? props.record : undefined));
  const invoice = shallowRef<ServiceInvoiceView>();
  const invoiceFailed = ref(false);
  const loadingInvoice = ref(false);
  const invoiceRetry = ref(0);
  const items = shallowRef<Record<string, EntityOut>>({});
  const roleNames = shallowRef<Record<string, string>>({});
  const work = computed(() => props.record.lines.filter(line => line.lineKind !== "receipt"));
  const receipt = computed(() => props.record.lines.filter(line => line.lineKind === "receipt"));
  const hasTransactionAmount = computed(() => props.record.totalMinor != null && !!props.record.currency);
  const currency = computed(() => (hasTransactionAmount.value ? props.record.currency! : props.currency));
  const exponent = computed(() => (hasTransactionAmount.value ? props.record.currencyExponent : props.exponent));
  const { tenant, session, readOnly } = useGarageContext();

  watch(
    [() => props.record, () => props.groupId, tenant, session, readOnly, invoiceRetry],
    async ([record, group, activeTenant, user, offline], _, cleanup) => {
      invoice.value = undefined;
      invoiceFailed.value = false;
      loadingInvoice.value = false;
      if (!("date" in record) || !record.invoiceId || activeTenant !== group || !user || offline) return;
      const id = record.invoiceId;
      const ctl = new AbortController();
      cleanup(() => ctl.abort());
      loadingInvoice.value = true;
      try {
        const result = await api.garage.serviceInvoice(group, id, ctl.signal);
        if (ctl.signal.aborted) return;
        if (
          result.error ||
          result.data.id !== id ||
          !result.data.visits.some(row => row.id === record.id && row.itemId === record.itemId)
        ) {
          invoiceFailed.value = true;
        } else invoice.value = result.data;
      } catch {
        if (!ctl.signal.aborted) invoiceFailed.value = true;
      } finally {
        if (!ctl.signal.aborted) loadingInvoice.value = false;
      }
    },
    { immediate: true, flush: "sync" }
  );

  watch(
    [() => props.record, () => props.groupId, tenant, session, readOnly],
    async ([record, group, activeTenant, user, offline], _, cleanup) => {
      roleNames.value = {};
      if (!record.lines.some(line => line.roleId) || activeTenant !== group || !user || offline) return;
      const ctl = new AbortController();
      cleanup(() => ctl.abort());
      try {
        const result = await api.garage.equipmentRoles(group, record.itemId, ctl.signal);
        if (!ctl.signal.aborted && !result.error) {
          roleNames.value = Object.fromEntries(result.data.map(role => [role.id, role.name]));
        }
      } catch {
        // The operation is still readable with a generic component label.
      }
    },
    { immediate: true, flush: "sync" }
  );

  watch(
    [() => props.record, () => props.groupId, invoice, tenant, session, readOnly],
    async ([record, group, sharedInvoice, activeTenant, user, offline], previous, cleanup) => {
      if (
        previous?.[0] !== record ||
        previous?.[1] !== group ||
        previous?.[3] !== activeTenant ||
        previous?.[4] !== user ||
        offline
      )
        items.value = {};
      if (activeTenant !== group || !user || offline) return;
      const ctl = new AbortController();
      cleanup(() => ctl.abort());
      const ids = new Set<string>();
      for (const link of [...record.evidence, ...(sharedInvoice?.evidence ?? [])]) {
        ids.add(link.itemId ?? record.itemId);
      }
      for (const line of record.lines) {
        if (line.physicalTarget) ids.add(line.physicalTarget.partId);
        for (const supply of line.stock ?? []) ids.add(supply.itemId);
        for (const action of line.partActions ?? []) {
          if (action.partId) ids.add(action.partId);
          if (action.adapterId) ids.add(action.adapterId);
        }
      }
      for (const allocation of sharedInvoice?.visits ?? []) ids.add(allocation.itemId);
      const pending = [...ids].filter(id => !items.value[id]).slice(0, 32);
      for (let offset = 0; offset < pending.length; offset += 6) {
        const results = await Promise.allSettled(
          pending.slice(offset, offset + 6).map(id => api.items.garageInventory(id, group, ctl.signal))
        );
        if (ctl.signal.aborted) return;
        const next = { ...items.value };
        for (const result of results) {
          if (result.status === "fulfilled" && !result.value.error) {
            next[result.value.data.id] = result.value.data;
          }
        }
        items.value = next;
      }
    },
    { immediate: true, flush: "sync" }
  );

  function day(value: string | Date) {
    return usageDate(value, getLocaleCode());
  }

  const reportedDate = computed(() => {
    const entry = history.value;
    if (!entry?.dateFrom) return t("service_log.precisions.unknown");
    if (entry.precision === "year" || entry.precision === "month") {
      return new Intl.DateTimeFormat(getLocaleCode(), {
        year: "numeric",
        month: entry.precision === "month" ? "long" : undefined,
        timeZone: "UTC",
      }).format(new Date(entry.dateFrom + "T00:00:00Z"));
    }
    const first = day(entry.dateFrom);
    return entry.dateTo && entry.dateTo !== entry.dateFrom ? `${first} – ${day(entry.dateTo)}` : first;
  });

  function amount(value: number, digits = exponent.value, code = currency.value) {
    return formattedServiceAmount(value, digits, code, getLocaleCode());
  }

  function decimal(value: string) {
    return /^-?\d+(\.\d+)?$/.test(value) ? usageDecimal(value, getLocaleCode()) : value;
  }

  function answers(
    definition: GarageOperationDefinition,
    entries: Record<string, GarageServiceAnswer>,
    digits = exponent.value,
    code = currency.value
  ) {
    return Object.entries(entries ?? {})
      .filter(([, answer]) => answer.value !== "")
      .map(([id, answer]) => {
        const field = definition.fields?.find(candidate => candidate.id === id);
        const label = operationFieldLabel(definition.key, field ?? { id, label: id.replaceAll("_", " ") });
        const minor = id === "stated_amount" && /^-?\d+$/.test(answer.value) ? Number(answer.value) : NaN;
        const value = Number.isSafeInteger(minor)
          ? amount(minor, digits, code)
          : ["number", "integer"].includes(field?.type ?? "")
            ? decimal(answer.value)
            : field?.type === "boolean" && ["true", "false"].includes(answer.value)
              ? t(answer.value === "true" ? "service_log.answer_yes" : "service_log.answer_no")
              : answer.value;
        return { id, label, value, unit: answer.unit };
      });
  }

  function relatedLine(line: ServiceLineView) {
    const related = props.record.lines.find(candidate => candidate.id === line.relatedLineId);
    return related && operationLabel(related.definition, related);
  }

  const summary = computed(() =>
    [
      visit.value && {
        label: t("service_log.date"),
        value: day(visit.value.date),
      },
      history.value && {
        label: t("service_log.reported_date"),
        value: reportedDate.value,
      },
      history.value?.dateFrom && {
        label: t("service_log.precision"),
        value: t(`service_log.precisions.${history.value.precision}`),
      },
      props.record.providerName && {
        label: t("service_log.provider"),
        value: props.record.providerName,
      },
      visit.value?.invoiceNumber && {
        label: t("service_log.invoice"),
        value: visit.value.invoiceNumber,
      },
      visit.value?.reading && {
        label: t("service_log.confirmed_reading"),
        value: [decimal(visit.value.reading.value), visit.value.reading.unit].join(" "),
      },
      history.value?.reportedReading && {
        label: t("service_log.reported_reading"),
        value: [decimal(history.value.reportedReading), history.value.readingUnit].filter(Boolean).join(" "),
      },
      history.value && {
        label: t("service_log.provenance"),
        value: t(`service_log.sources.${history.value.provenance}`),
      },
      history.value && {
        label: t("service_log.confidence"),
        value: t(`service_log.confidences.${history.value.confidence}`),
      },
    ].filter(row => !!row)
  );

  const evidence = computed(() => {
    const found = new Set<string>();
    return [...props.record.evidence, ...(invoice.value?.evidence ?? [])].flatMap(link => {
      const item = link.itemId ?? props.record.itemId;
      const key = `${item}/${link.attachmentId}`;
      if (found.has(key)) return [];
      found.add(key);
      return [
        {
          key,
          title: items.value[item]?.attachments?.find(attachment => attachment.id === link.attachmentId)?.title,
          kind: t(link.kind === "receipt" ? "service_log.receipt" : "service_log.history_evidence"),
          href: api.garage.serviceEvidenceURL(props.groupId, item, link.attachmentId),
        },
      ];
    });
  });

  const partActionLabels = {
    fit: "garage_parts.fit_existing",
    remove: "garage_parts.remove_part",
    transfer: "garage_parts.transfer_part",
    correct: "garage_parts.correct_fitment",
  };
</script>

<template>
  <div class="space-y-5 text-sm">
    <dl class="grid grid-cols-2 gap-3 rounded-lg bg-muted/60 p-3 sm:grid-cols-3 sm:p-4">
      <div v-for="row in summary" :key="row.label" class="min-w-0">
        <dt class="text-muted-foreground">{{ row.label }}</dt>
        <dd class="break-words font-medium">{{ row.value }}</dd>
      </div>
    </dl>

    <section v-if="record.notes" class="space-y-1">
      <h4 class="font-semibold">{{ t("service_log.notes") }}</h4>
      <p class="whitespace-pre-wrap break-words">{{ record.notes }}</p>
    </section>

    <section class="space-y-2">
      <h4 class="font-semibold">{{ t("service_log.cost_summary") }}</h4>
      <dl class="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <div>
          <dt class="text-muted-foreground">
            {{ t("service_log.cost_kind") }}
          </dt>
          <dd>{{ t(`service_log.costs.${record.costKind}`) }}</dd>
        </div>
        <div v-if="record.totalMinor != null && record.currency">
          <dt class="text-muted-foreground">
            {{ t(visit?.invoiceId ? "service_log.allocation_amount" : "service_log.cost_total") }}
          </dt>
          <dd class="font-semibold tabular-nums">
            {{ amount(record.totalMinor) }}
          </dd>
        </div>
        <div>
          <dt class="text-muted-foreground">{{ t("service_log.payer") }}</dt>
          <dd>{{ t(`service_log.payers.${record.payer}`) }}</dd>
        </div>
        <div v-if="record.converted">
          <dt class="text-muted-foreground">
            {{
              t("ownership.converted", {
                currency: record.converted.currency.toUpperCase(),
              })
            }}
          </dt>
          <dd>
            {{ amount(record.converted.amountMinor, record.converted.currencyExponent, record.converted.currency) }}
          </dd>
        </div>
        <div v-if="record.conversionSource">
          <dt class="text-muted-foreground">
            {{ t("ownership.conversion_source") }}
          </dt>
          <dd class="break-words">{{ record.conversionSource }}</dd>
        </div>
        <div v-if="visit?.unallocatedMinor">
          <dt class="text-muted-foreground">
            {{ t("service_log.unallocated_label") }}
          </dt>
          <dd>{{ amount(visit.unallocatedMinor) }}</dd>
        </div>
      </dl>
    </section>

    <section
      v-for="group in [
        { title: 'service_log.work_performed', lines: work },
        { title: 'service_log.invoice_details', lines: receipt },
      ].filter(group => group.lines.length)"
      :key="group.title"
      class="space-y-2"
    >
      <h4 class="font-semibold">{{ t(group.title) }}</h4>
      <ol class="divide-y rounded-lg border">
        <li v-for="line in group.lines" :key="line.id" class="space-y-2 p-3">
          <div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
            <h5 class="min-w-0 break-words font-semibold">
              {{ operationLabel(line.definition, line) }}
            </h5>
            <span v-if="line.amountMinor != null && record.currency" class="font-medium tabular-nums">{{
              amount(line.amountMinor)
            }}</span>
          </div>
          <p v-if="line.roleId || line.followUp" class="text-muted-foreground">
            {{
              [
                line.roleId && (roleNames[line.roleId] || t("garage_parts.part")),
                line.followUp && t("service_log.follow_up"),
              ]
                .filter(Boolean)
                .join(" · ")
            }}
          </p>
          <p v-if="line.notes" class="whitespace-pre-wrap break-words">
            {{ line.notes }}
          </p>
          <dl class="grid grid-cols-2 gap-x-3 gap-y-2 sm:grid-cols-3">
            <div v-for="answer in answers(line.definition, line.answers)" :key="answer.id" class="min-w-0">
              <dt class="break-words text-muted-foreground">
                {{ answer.label }}
              </dt>
              <dd class="whitespace-pre-wrap break-words">
                {{ answer.value }}{{ answer.unit ? " " + answer.unit : "" }}
              </dd>
            </div>
            <template v-if="record.currency">
              <div
                v-for="price in [
                  { key: 'parts', value: line.partsMinor },
                  { key: 'labor', value: line.laborMinor },
                  { key: 'discount', value: line.discountMinor },
                ].filter(price => price.value != null)"
                :key="price.key"
              >
                <dt class="text-muted-foreground">
                  {{ t(`service_log.${price.key}`) }}
                </dt>
                <dd>{{ amount(price.value!) }}</dd>
              </div>
            </template>
            <div v-if="relatedLine(line)" class="min-w-0">
              <dt class="text-muted-foreground">
                {{ t("service_log.related_line") }}
              </dt>
              <dd class="break-words">{{ relatedLine(line) }}</dd>
            </div>
          </dl>
          <ul v-if="line.physicalTarget || line.stock?.length || line.partActions?.length" class="space-y-1">
            <li v-if="line.physicalTarget">
              {{ t("garage_parts.service_target") }}
              <NuxtLink class="break-words underline" :to="`/item/${line.physicalTarget.partId}`">
                {{ items[line.physicalTarget.partId]?.name || t("garage_parts.part") }}
              </NuxtLink>
            </li>
            <li v-for="(stock, index) in line.stock" :key="`${stock.itemId}/${index}`">
              <NuxtLink class="break-words underline" :to="`/item/${stock.itemId}`">
                {{ items[stock.itemId]?.name || t("garage_parts.supply") }}
              </NuxtLink>
              ·
              {{
                t("service_log.supply_used", {
                  quantity: decimal(stock.quantity),
                })
              }}
              <span v-if="stock.existingPurchase"> · {{ t("garage_parts.existing_purchase") }}</span>
            </li>
            <li v-for="(action, index) in line.partActions" :key="index">
              {{ t(action.newPart ? "garage_parts.create_and_fit" : partActionLabels[action.kind]) }}
              <NuxtLink v-if="action.partId" class="break-words underline" :to="`/item/${action.partId}`">
                {{ items[action.partId]?.name || t("garage_parts.part") }}
              </NuxtLink>
              <span v-else-if="action.newPart">{{
                [
                  action.newPart.name,
                  action.newPart.manufacturer,
                  action.newPart.modelNumber,
                  action.newPart.serialNumber,
                ]
                  .filter(Boolean)
                  .join(" · ")
              }}</span>
              <span v-if="action.time"> · {{ action.time }}</span>
              <NuxtLink v-if="action.adapterId" class="ml-2 break-words underline" :to="`/item/${action.adapterId}`">
                {{ items[action.adapterId]?.name || t("garage_parts.adapter") }}
              </NuxtLink>
              <span v-if="action.readings?.length">
                ·
                {{ t("service_log.linked_readings", action.readings.length) }}</span
              >
            </li>
          </ul>
        </li>
      </ol>
    </section>

    <section v-if="visit?.invoiceId" class="space-y-2">
      <h4 class="font-semibold">{{ t("service_log.shared_invoice") }}</h4>
      <p v-if="loadingInvoice" role="status" class="text-muted-foreground">
        {{ t("service_log.loading") }}
      </p>
      <div v-else-if="invoiceFailed" class="flex flex-wrap items-center gap-2">
        <p role="alert" class="text-destructive">
          {{ t("service_log.invoice_load_error") }}
        </p>
        <Button size="sm" variant="outline" @click="invoiceRetry++">{{ t("global.retry") }}</Button>
      </div>
      <template v-else-if="invoice">
        <dl class="grid grid-cols-2 gap-3 sm:grid-cols-3">
          <div v-if="invoice.number">
            <dt class="text-muted-foreground">
              {{ t("service_log.invoice") }}
            </dt>
            <dd class="break-words">{{ invoice.number }}</dd>
          </div>
          <div v-if="invoice.providerName && invoice.providerName !== record.providerName">
            <dt class="text-muted-foreground">
              {{ t("service_log.provider") }}
            </dt>
            <dd class="break-words">{{ invoice.providerName }}</dd>
          </div>
          <div>
            <dt class="text-muted-foreground">
              {{ t("service_log.invoice_total") }}
            </dt>
            <dd class="font-medium tabular-nums">
              {{ amount(invoice.totalMinor, invoice.currencyExponent, invoice.currency) }}
            </dd>
          </div>
        </dl>
        <ul class="divide-y rounded-lg border">
          <li
            v-for="allocation in invoice.visits"
            :key="allocation.id"
            class="flex flex-wrap justify-between gap-2 p-3"
          >
            <div class="min-w-0">
              <span v-if="allocation.id === record.id" class="break-words font-medium">{{ allocation.title }}</span>
              <NuxtLink
                v-else
                :to="{
                  path: `/item/${allocation.itemId}/maintenance`,
                  query: { visit: allocation.id },
                }"
                class="break-words underline"
              >
                {{ allocation.title }}
              </NuxtLink>
              <p v-if="items[allocation.itemId]?.name" class="break-words text-muted-foreground">
                {{ items[allocation.itemId]?.name }}
              </p>
            </div>
            <span v-if="allocation.totalMinor != null">{{
              amount(allocation.totalMinor, invoice.currencyExponent, invoice.currency)
            }}</span>
          </li>
        </ul>
        <ul v-if="invoice.details?.length" class="space-y-2">
          <li v-for="(detail, index) in invoice.details" :key="index" class="space-y-1 rounded-lg border p-3">
            <h5 class="font-medium">{{ operationLabel(detail.definition) }}</h5>
            <p v-if="detail.notes" class="whitespace-pre-wrap break-words">
              {{ detail.notes }}
            </p>
            <dl class="grid grid-cols-2 gap-2 sm:grid-cols-3">
              <div
                v-for="answer in answers(detail.definition, detail.answers, invoice.currencyExponent, invoice.currency)"
                :key="answer.id"
              >
                <dt class="break-words text-muted-foreground">
                  {{ answer.label }}
                </dt>
                <dd class="whitespace-pre-wrap break-words">
                  {{ answer.value }}{{ answer.unit ? " " + answer.unit : "" }}
                </dd>
              </div>
            </dl>
          </li>
        </ul>
      </template>
    </section>

    <section v-if="evidence.length" class="space-y-2">
      <h4 class="font-semibold">{{ t("service_log.evidence") }}</h4>
      <ul class="space-y-1">
        <li v-for="link in evidence" :key="link.key">
          <a class="break-words underline" :href="link.href">{{ link.title || link.kind }}</a>
          <span v-if="link.title" class="ml-2 text-muted-foreground">{{ link.kind }}</span>
        </li>
      </ul>
    </section>
  </div>
</template>
