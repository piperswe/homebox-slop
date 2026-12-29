<script setup lang="ts">
  import type { Component } from "vue";
  import { useI18n } from "vue-i18n";
  import MdiAccountVoice from "~icons/mdi/account-voice";
  import MdiCheck from "~icons/mdi/check";
  import MdiCheckDecagram from "~icons/mdi/check-decagram";
  import MdiFileCheck from "~icons/mdi/file-check";
  import MdiHelpCircle from "~icons/mdi/help-circle";
  import { Badge } from "~/components/ui/badge";
  import { Button } from "~/components/ui/button";
  import CollectionAmount from "~/components/Garage/CollectionAmount.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import type { HistoricalService, MaintenanceEntryWithDetails } from "~/lib/api/types/data-contracts";
  import { formattedServiceAmount } from "~/lib/garage-service";
  import type { ServiceHistoryRecord } from "~/lib/garage-service-history";
  import { usageDecimal } from "~/lib/garage-usage";

  defineProps<{
    records: ServiceHistoryRecord[];
    currency: string;
    exponent: number;
    /** The service panel can open a record. */
    ready: boolean;
    canWrite: boolean;
    canEnrich: boolean;
  }>();
  const emit = defineEmits<{
    details: [record: ServiceHistoryRecord, event: MouseEvent];
    source: [visitId: string, event: MouseEvent];
    reconcile: [id: string];
    enrich: [entry: MaintenanceEntryWithDetails];
    edit: [entry: MaintenanceEntryWithDetails];
    duplicate: [entry: MaintenanceEntryWithDetails];
    delete: [entry: MaintenanceEntryWithDetails];
  }>();
  const { t } = useI18n();
  const { operationLabel } = useServiceOperationLabels();

  function badge(record: ServiceHistoryRecord): { icon: Component; label: string; confirmed?: boolean } {
    if (record.kind === "visit")
      return { icon: MdiCheckDecagram, label: t("service_log.kinds.visit"), confirmed: true };
    if (record.kind === "entry") return { icon: MdiCheck, label: t("service_log.kinds.task") };
    switch (record.evidence.confidence) {
      case "verified":
        return { icon: MdiFileCheck, label: t("service_log.kinds.verified") };
      case "reported":
        return { icon: MdiAccountVoice, label: t("service_log.kinds.reported") };
      default:
        return { icon: MdiHelpCircle, label: t("service_log.kinds.uncertain") };
    }
  }

  /** fmtDate has no text for a date before the year 1000. */
  const dayText = (day: string) => fmtDate(day) || day;

  /** The date as precisely as it is known, and no more. */
  function evidenceDate({ precision, dateFrom, dateTo }: HistoricalService) {
    if (!dateFrom || precision === "unknown") return t("service_log.precisions.unknown");
    if (precision === "month" || precision === "year") {
      return new Intl.DateTimeFormat(getLocaleCode(), {
        year: "numeric",
        month: precision === "month" ? "long" : undefined,
        timeZone: "UTC",
        // A Gregorian month is not one month of another calendar.
        calendar: "gregory",
      }).format(new Date(`${dateFrom}T00:00:00Z`));
    }
    return dateTo && dateTo !== dateFrom ? `${dayText(dateFrom)} – ${dayText(dateTo)}` : dayText(dateFrom);
  }

  function reading(record: ServiceHistoryRecord) {
    const [value, unit] = record.evidence
      ? [record.evidence.reportedReading, record.evidence.readingUnit]
      : [record.visit?.reading?.value, record.visit?.reading?.unit];
    if (!value) return;
    const amount = /^\d+(\.\d+)?$/.test(value) ? usageDecimal(value, getLocaleCode()) : value;
    const text = [amount, unit].filter(Boolean).join(" ");
    return record.evidence ? t("service_log.reported_value", { value: text }) : text;
  }

  /** The cost always says what it is, so that an unknown one never reads as zero. */
  function cost(record: ServiceHistoryRecord) {
    const entry = record.entry;
    const source = record.visit ??
      record.evidence ?? { ...entry?.serviceCost, currencyExponent: entry?.currencyExponent };
    const known = source.totalMinor != null && source.currency;
    const amount = known
      ? formattedServiceAmount(source.totalMinor!, source.currencyExponent ?? 0, source.currency!, getLocaleCode())
      : "";
    if (source.costKind === "actual")
      return known ? t("service_log.cost_text.paid", { amount }) : t("service_log.cost_text.paid_unknown");
    if (source.costKind === "estimate")
      return known ? t("service_log.cost_text.estimated", { amount }) : t("service_log.cost_text.estimated_unknown");
    return t(`service_log.costs.${source.costKind === "no_charge" ? "no_charge" : "unknown"}`);
  }

  function facts(record: ServiceHistoryRecord): string[] {
    const source = record.visit ?? record.evidence;
    const payer = source?.payer ?? record.entry?.serviceCost?.payer;
    const provenance = record.evidence?.provenance;
    return [
      (source ?? record.entry)?.providerName,
      provenance && t(`service_log.sources.${provenance}`),
      reading(record),
      payer && t(`service_log.payers.${payer}`),
      record.kind !== "entry" && cost(record),
    ].filter((fact): fact is string => !!fact);
  }
</script>

<template>
  <ol class="divide-y">
    <li
      v-for="record in records"
      :key="record.id"
      :data-testid="record.evidence ? `historical-service-${record.id}` : `maintenance-entry-${record.id}`"
      class="space-y-2 py-4"
    >
      <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
        <div class="min-w-0 space-y-1">
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <h3 class="min-w-0 break-words font-medium">{{ record.title }}</h3>
            <Badge :variant="badge(record).confirmed ? 'default' : 'outline'">
              <component :is="badge(record).icon" class="mr-1" aria-hidden="true" />
              {{ badge(record).label }}
            </Badge>
          </div>
          <p class="break-words text-sm text-muted-foreground">
            <span class="font-medium text-foreground">{{
              record.evidence ? evidenceDate(record.evidence) : dayText(record.day)
            }}</span>
            <template v-for="fact in facts(record)" :key="fact"> · {{ fact }}</template>
          </p>
          <p v-if="record.kind === 'entry'" class="flex flex-wrap gap-x-4 text-sm text-muted-foreground">
            <span v-if="record.entry.estimatedCost != null"
              >{{ t("maintenance.modal.estimated_cost") }}:
              <CollectionAmount :amount="record.entry.estimatedCost" :currency="currency" :exponent="exponent"
            /></span>
            <span v-if="record.entry.actualCost != null"
              >{{ t("maintenance.modal.actual_cost") }}:
              <CollectionAmount :amount="record.entry.actualCost" :currency="currency" :exponent="exponent"
            /></span>
            <span
              v-if="Number(record.entry.cost) && (record.entry.actualCost == null || !record.entry.legacyCostEligible)"
              >{{ t("maintenance.modal.legacy_cost") }}:
              <CollectionAmount :amount="record.entry.cost" :currency="currency" :exponent="exponent"
            /></span>
          </p>
          <p v-if="record.entry?.legacyCostOmitted" class="text-sm text-muted-foreground">
            {{ t("ownership.foreign_omitted") }}
          </p>
          <ul v-if="(record.visit ?? record.evidence)?.lines.length" class="list-inside list-disc text-sm">
            <li v-for="line in (record.visit ?? record.evidence)!.lines" :key="line.id">
              {{ operationLabel(line.definition, line) }}
            </li>
          </ul>
          <Markdown v-if="record.kind === 'entry' && record.entry.description" :source="record.entry.description" />
          <Button
            v-if="record.visit?.sourceHistoryId"
            size="sm"
            variant="link"
            class="h-auto whitespace-normal p-0 text-left"
            :disabled="!ready"
            @click="emit('source', record.visit.id, $event)"
            >{{ t("service_log.reconciled_from") }}</Button
          >
        </div>
        <div class="flex flex-wrap gap-2">
          <template v-if="record.kind === 'entry'">
            <Button
              v-if="canEnrich"
              v-write-guard
              size="sm"
              variant="outline"
              :disabled="!ready"
              @click="emit('enrich', record.entry)"
              >{{ t("service_log.enrich") }}</Button
            >
            <Button size="sm" variant="outline" @click="emit('edit', record.entry)">{{
              t("maintenance.list.edit")
            }}</Button>
            <Button v-write-guard size="sm" variant="ghost" @click="emit('duplicate', record.entry)">{{
              t("maintenance.list.duplicate")
            }}</Button>
            <Button v-write-guard size="sm" variant="ghost" @click="emit('delete', record.entry)">{{
              t("maintenance.list.delete")
            }}</Button>
          </template>
          <Button v-else size="sm" variant="outline" :disabled="!ready" @click="emit('details', record, $event)">{{
            t("service_log.details")
          }}</Button>
          <Button
            v-if="record.evidence && canWrite"
            v-write-guard
            size="sm"
            variant="outline"
            :disabled="!ready"
            @click="emit('reconcile', record.id)"
            >{{ t("service_log.reconcile") }}</Button
          >
        </div>
      </div>
    </li>
  </ol>
</template>
