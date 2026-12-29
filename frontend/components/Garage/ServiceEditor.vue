<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { serviceDraftLineTotal, validateServiceForm } from "~/lib/service-form";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import ServiceOperationEditor from "~/components/Garage/ServiceOperationEditor.vue";
  import { Button } from "~/components/ui/button";
  import {
    convertedPriceExponent,
    decimalAmount,
    formattedServiceAmount,
    historicalBounds,
    minorUnits,
    newServiceLineDraft,
    serviceLineDrafts,
    serviceLinePayloads,
    serviceLinePriceFields,
  } from "~/lib/garage-service";
  import type {
    EvidenceLink,
    HistoricalService,
    ItemAttachment,
    MaintenanceEntryWithDetails,
    MeterSummary,
    ServiceAppointmentView,
    ServiceAppointmentWorkView,
    ServiceOperation,
    ServiceProvider,
    ServiceRole,
    ServiceVisit,
    VisitReading,
  } from "~/lib/api/types/data-contracts";
  import { wholeItemRole } from "~/lib/garage-schedules";

  const props = defineProps<{
    itemId: string;
    groupId: string;
    today: string;
    currency: string;
    exponent: number;
    operations: ServiceOperation[];
    roles: ServiceRole[];
    providers: ServiceProvider[];
    attachments: ItemAttachment[];
    meters: MeterSummary[];
    active: boolean;
    history?: HistoricalService;
    visit?: ServiceVisit;
    legacy?: MaintenanceEntryWithDetails;
    appointment?: ServiceAppointmentView;
    historical: boolean;
  }>();
  const emit = defineEmits<{ close: []; saved: [] }>();
  const { t, locale } = useI18n();
  const { operationLabel } = useServiceOperationLabels();
  const api = useUserApi();
  const confirm = useConfirm();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  const existing = props.history ?? props.visit;
  const title = ref(existing?.title ?? props.appointment?.name ?? props.legacy?.name ?? "");
  const notes = ref(existing?.notes ?? props.appointment?.notes ?? props.legacy?.description ?? "");
  const date = ref(props.visit?.date ? String(props.visit.date) : String(props.legacy?.completedDate || props.today));
  const providerId = ref(existing?.providerId ?? "");
  const invoiceNumber = ref(props.visit?.invoiceNumber ?? "");
  const payer = ref(existing?.payer ?? (props.historical ? "unknown" : "current_owner"));
  const legacyActual =
    props.legacy?.actualCost ?? (props.legacy?.legacyCostEligible ? Number(props.legacy.cost) : undefined);
  const legacyEstimate = props.legacy?.estimatedCost;
  const costKind = ref(
    existing?.costKind ??
      (legacyActual != null
        ? legacyActual === 0
          ? "no_charge"
          : "actual"
        : legacyEstimate != null
          ? "estimate"
          : "unknown")
  );
  const amount = ref(
    existing
      ? decimalAmount(existing.totalMinor, existing.currencyExponent)
      : ((legacyActual ?? legacyEstimate)?.toString() ?? "")
  );
  const precision = ref(props.history?.precision ?? "unknown");
  const historicalDate = ref(
    props.history?.dateFrom?.slice(0, precision.value === "year" ? 4 : precision.value === "month" ? 7 : 10) ?? ""
  );
  const historicalEnd = ref(props.history?.dateTo ?? "");
  const confidence = ref(props.history?.confidence ?? "reported");
  const provenance = ref(props.history?.provenance ?? "invoice");
  const reportedReading = ref(props.history?.reportedReading ?? "");
  const readingUnit = ref(props.history?.readingUnit ?? "mi");
  const readingValue = ref("");
  const meterId = ref("");
  const readingOrder = ref(1);
  const sameDay = ref(false);
  const preserveReading = ref(!!props.visit?.reading);
  const originalVisitDate = props.visit?.date && String(props.visit.date);
  const readingCanBePreserved = computed(() => !!props.visit?.reading && date.value === originalVisitDate);
  const historicalDates = new Map<string, string>();
  watch(
    precision,
    (next, previous) => {
      historicalDates.set(previous, historicalDate.value);
      const source = historicalDate.value || props.history?.dateFrom || "";
      historicalDate.value =
        historicalDates.get(next) ??
        (next === "year"
          ? source.slice(0, 4)
          : next === "month"
            ? source.slice(0, 7)
            : next === "unknown"
              ? ""
              : source.length === 10
                ? source
                : "");
    },
    { flush: "sync" }
  );
  const confirmLegacyDate = ref(false);
  const evidence = ref<EvidenceLink[]>(existing?.evidence?.map(link => ({ ...link })) ?? []);
  const attachmentId = ref("");
  const evidenceKind = ref("receipt");
  const error = ref("");
  const busy = ref(false);
  defineExpose({ busy });
  const preview = ref<ServiceVisit>();
  const key = ref(crypto.randomUUID());
  const appointmentSelection = ref<Record<string, string | undefined>>({});
  const appointmentTargets = computed(
    () => props.appointment?.targets.filter(target => target.outcome === "pending") ?? []
  );
  const form = ref<HTMLFormElement>();
  const operationEditor = ref<InstanceType<typeof ServiceOperationEditor>>();
  const heading = ref<HTMLElement>();
  const headingId = useId();

  onMounted(() => {
    if (props.appointment || existing) heading.value?.focus();
  });

  const lines = ref(
    serviceLineDrafts(existing?.lines, existing?.currency ? existing.currencyExponent : props.exponent)
  );
  const {
    currency: transactionCurrency,
    foreign,
    choices: currencyChoices,
    priceExponent,
  } = useGaragePriceCurrency(props.currency, props.exponent, existing, () => current.value);
  const converted = ref(
    decimalAmount(props.visit?.converted?.amountMinor, props.visit?.converted?.currencyExponent ?? props.exponent)
  );
  const conversionSource = ref(props.visit?.conversionSource ?? "");
  watch(transactionCurrency, () => {
    converted.value = "";
    conversionSource.value = "";
  });
  const convertedExponent = computed(() =>
    convertedPriceExponent(transactionCurrency.value, props.currency, props.exponent, props.visit)
  );

  const meter = computed(() => props.meters.find(m => m.id === meterId.value));
  const dateType = computed(() =>
    precision.value === "year" ? "text" : precision.value === "month" ? "month" : "date"
  );

  const balance = computed(() => {
    if (!["actual", "estimate"].includes(costKind.value) || priceExponent.value < 0) return "";
    try {
      const total = minorUnits(amount.value, priceExponent.value, locale.value);
      if (total == null) return "";
      let remainder = total;
      for (const line of lines.value) {
        const cost = serviceDraftLineTotal(line, priceExponent.value, locale.value);
        if (cost == null) return "";
        remainder -= cost;
      }
      if (Number.isSafeInteger(remainder)) {
        return formattedServiceAmount(remainder, priceExponent.value, transactionCurrency.value, locale.value);
      }
    } catch {
      // Invalid amounts are handled by the form and the save endpoint.
    }
    return "";
  });

  function matchingLines(target: ServiceAppointmentWorkView) {
    return lines.value.filter(
      line =>
        !line.packagePending &&
        line.definition?.key === target.target.operation &&
        line.definition.effect === target.target.effect &&
        (line.roleId || wholeItemRole) === target.target.roleId
    );
  }

  function bookedOperation(target: ServiceAppointmentWorkView) {
    return props.operations.find(
      operation =>
        !operation.retired && operation.key === target.target.operation && operation.effect === target.target.effect
    );
  }

  function linkedLine(target: ServiceAppointmentWorkView) {
    return matchingLines(target).find(line => line.id === appointmentSelection.value[target.id]);
  }

  function addBookedLine(target: ServiceAppointmentWorkView) {
    if (!target.available || !current.value || busy.value) return;
    const matches = matchingLines(target);
    if (matches.length > 1) return;
    let line = matches[0];
    if (!line) {
      const operation = bookedOperation(target);
      if (!operation || lines.value.length >= 100) return;
      const role = props.roles.find(role => role.id === target.target.roleId);
      line = newServiceLineDraft(operation, role?.id);
      lines.value.push(line);
    }
    appointmentSelection.value[target.id] = line.id;
    void operationEditor.value?.revealLine(line.id);
  }

  watch(
    lines,
    () => {
      for (const target of appointmentTargets.value) {
        if (appointmentSelection.value[target.id] && !linkedLine(target))
          appointmentSelection.value[target.id] = undefined;
      }
    },
    { deep: true }
  );

  function selectedTargets() {
    return appointmentTargets.value.flatMap(target => {
      const id = appointmentSelection.value[target.id];
      if (!id) return [];
      const line = matchingLines(target).find(candidate => candidate.id === id);
      if (!line || !target.available) throw new Error(t("garage.appointments.selection_changed"));
      return [
        {
          targetId: target.id,
          lineIndex: lines.value.findIndex(candidate => candidate.id === id),
          expectedLink: target.expectedLink,
        },
      ];
    });
  }

  async function changeCostKind(select: HTMLSelectElement) {
    const next = select.value;
    select.value = costKind.value;
    if (!current.value || busy.value || next === costKind.value) return;
    if (
      (next === "unknown" || next === "no_charge") &&
      lines.value.some(line => serviceLinePriceFields.some(field => line[field] !== ""))
    ) {
      const result = await confirm.open({
        title: t("confirm.clear_prices"),
        message: t("confirm.clear_prices_message"),
        tone: "destructive",
      });
      if (result.isCanceled || !current.value) return;
      for (const line of lines.value) {
        for (const field of serviceLinePriceFields) line[field] = "";
      }
    }
    if (next === "no_charge") {
      converted.value = "";
      conversionSource.value = "";
    }
    costKind.value = next;
  }

  async function unlink(index: number) {
    const result = await confirm.open({
      title: t("confirm.remove_evidence_link"),
      message: t("service_log.unlink_confirm"),
      tone: "default",
    });
    if (!result.isCanceled && current.value) evidence.value.splice(index, 1);
  }

  function addEvidence() {
    if (attachmentId.value && !evidence.value.some(link => link.attachmentId === attachmentId.value)) {
      evidence.value.push({
        attachmentId: attachmentId.value,
        kind: evidenceKind.value,
      });
      attachmentId.value = "";
    }
  }

  function readingPayload(): VisitReading | undefined {
    if (meter.value && readingValue.value) {
      if (!Number.isInteger(readingOrder.value) || readingOrder.value < 1 || readingOrder.value > 1000000) {
        throw new Error(t("service_log.invalid_reading_order"));
      }
      return {
        meterId: meter.value.id,
        confirmSameDay: sameDay.value,
        observation: {
          at: { date: date.value, order: readingOrder.value },
          rawValue: inputUsageDecimal(readingValue.value, locale.value),
          unit: meter.value.displayUnit,
        },
      };
    }
    if (readingCanBePreserved.value && preserveReading.value && props.visit?.reading) {
      return { readingId: props.visit.reading.id, confirmSameDay: false };
    }
  }

  async function submit(check = false) {
    if (!current.value || busy.value) return;
    error.value = "";
    if (!check && !(await validateServiceForm(form.value))) return;
    if (!current.value || busy.value) return;
    const invalidLine = lines.value.find(line => line.partSelectionInvalid || !line.definition || line.packagePending);
    if (invalidLine) {
      await operationEditor.value?.revealLine(invalidLine.id);
      error.value = t(
        invalidLine.partSelectionInvalid
          ? "garage_parts.choose_valid_part"
          : invalidLine.packagePending
            ? "service_log.package_pending"
            : "service_log.operation_required"
      );
      return;
    }
    busy.value = true;
    try {
      const total =
        costKind.value === "unknown"
          ? undefined
          : costKind.value === "no_charge"
            ? 0
            : minorUnits(String(amount.value), priceExponent.value, locale.value);
      const noCharge = costKind.value === "no_charge";
      if (
        noCharge &&
        lines.value.some(line =>
          serviceLinePriceFields.some(
            field => line[field] !== "" && minorUnits(line[field], priceExponent.value, locale.value) !== 0
          )
        )
      )
        throw new Error(t("service_log.invalid_no_charge_prices"));
      const retainZeroConversion =
        noCharge &&
        props.visit?.costKind === "no_charge" &&
        props.visit.converted?.amountMinor === 0 &&
        converted.value !== "" &&
        minorUnits(converted.value, convertedExponent.value, locale.value) === 0;
      const common = {
        requestKey: key.value,
        expectedRevision: existing?.revision ?? 0,
        title: title.value,
        notes: notes.value,
        payer: payer.value,
        costKind: costKind.value,
        currency: total == null ? undefined : transactionCurrency.value,
        ...(total != null &&
        (!noCharge || retainZeroConversion) &&
        !props.historical &&
        foreign.value &&
        converted.value !== ""
          ? {
              converted: {
                amountMinor: minorUnits(converted.value, convertedExponent.value, locale.value) ?? 0,
                currency: props.currency,
                currencyExponent: convertedExponent.value,
              },
              conversionSource: conversionSource.value,
            }
          : {}),
        totalMinor: total,
        providerId: providerId.value || undefined,
        lines: serviceLinePayloads(
          lines.value,
          priceExponent.value,
          t("service_log.operation_required"),
          t("service_log.package_pending"),
          locale.value
        ),
        replaceReceiptLines: true,
        evidence: evidence.value,
      };
      const visit = {
        ...common,
        date: date.value,
        legacyEntryId: props.legacy?.id,
        confirmLegacyDate: confirmLegacyDate.value,
        invoiceNumber: invoiceNumber.value,
        reading: props.historical ? undefined : readingPayload(),
      };
      const bounds = props.historical
        ? historicalBounds(
            precision.value,
            historicalDate.value,
            historicalEnd.value,
            t("service_log.invalid_history_date")
          )
        : undefined;
      if (bounds?.dateTo && bounds.dateTo > props.today) throw new Error(t("service_log.invalid_history_date"));
      const result = props.appointment
        ? await api.garage.completeServiceAppointment(
            props.groupId,
            props.itemId,
            props.appointment.id,
            {
              expectedRevision: props.appointment.revision,
              requestKey: key.value,
              performed: selectedTargets(),
              visit,
            },
            check
          )
        : props.historical
          ? await api.garage.saveHistoricalService(props.groupId, props.itemId, props.history?.id, {
              ...common,
              precision: precision.value,
              ...bounds,
              confidence: confidence.value,
              provenance: provenance.value,
              reportedReading: reportedReading.value,
              readingUnit: reportedReading.value ? readingUnit.value : "",
            })
          : await api.garage.saveServiceVisit(props.groupId, props.itemId, props.visit?.id, visit, check);
      if (!current.value) return;
      if (result.error) {
        error.value = (result.data as { error?: string })?.error || t("service_log.save_error");
      } else if (!check) {
        emit("saved");
      } else {
        preview.value = result.data as ServiceVisit;
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : t("service_log.save_error");
    } finally {
      busy.value = false;
    }
  }

  watch(
    [
      title,
      notes,
      date,
      providerId,
      payer,
      costKind,
      amount,
      transactionCurrency,
      converted,
      conversionSource,
      lines,
      invoiceNumber,
      evidence,
      meterId,
      readingValue,
      readingOrder,
      sameDay,
      preserveReading,
      precision,
      historicalDate,
      historicalEnd,
      confidence,
      provenance,
      reportedReading,
      readingUnit,
      confirmLegacyDate,
      appointmentSelection,
    ],
    () => {
      preview.value = undefined;
      key.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );
</script>

<template>
  <form
    ref="form"
    novalidate
    class="space-y-4 rounded-lg border p-4"
    :aria-labelledby="headingId"
    @submit.prevent="submit()"
  >
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 :id="headingId" ref="heading" tabindex="-1" class="text-base font-semibold">
        {{
          t(appointment ? "garage.appointments.complete" : historical ? "service_log.historical" : "service_log.visit")
        }}
      </h3>
    </div>
    <fieldset :disabled="!current || busy" class="space-y-4">
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="grid gap-1"
          >{{ t("service_log.title")
          }}<input
            v-model="title"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            required
            maxlength="255"
        /></label>
        <label v-if="!historical" class="grid gap-1"
          >{{ t("service_log.date")
          }}<input
            v-model="date"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            type="date"
            required
            :max="today"
        /></label>
        <template v-else>
          <label class="grid gap-1"
            >{{ t("service_log.precision") }}
            <select
              v-model="precision"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            >
              <option v-for="value in ['unknown', 'year', 'month', 'day', 'range']" :key="value" :value="value">
                {{ t(`service_log.precisions.${value}`) }}
              </option>
            </select>
          </label>
          <label v-if="precision !== 'unknown'" class="grid gap-1"
            >{{ t("service_log.reported_date")
            }}<input
              v-model="historicalDate"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              :type="dateType"
              required
          /></label>
          <label v-if="precision === 'range'" class="grid gap-1"
            >{{ t("service_log.end_date")
            }}<input
              v-model="historicalEnd"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              type="date"
              required
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.provenance") }}
            <select
              v-model="provenance"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            >
              <option
                v-for="value in ['invoice', 'service_book', 'seller', 'recollection', 'other']"
                :key="value"
                :value="value"
              >
                {{ t(`service_log.sources.${value}`) }}
              </option>
            </select>
          </label>
          <label class="grid gap-1"
            >{{ t("service_log.confidence") }}
            <select
              v-model="confidence"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            >
              <option v-for="value in ['verified', 'reported', 'uncertain']" :key="value" :value="value">
                {{ t(`service_log.confidences.${value}`) }}
              </option>
            </select>
          </label>
        </template>
      </div>
      <label class="grid gap-1"
        >{{ t("service_log.notes")
        }}<textarea
          v-model="notes"
          class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
          maxlength="2500"
        />
      </label>
      <section class="space-y-2 rounded-md border bg-muted/30 p-3">
        <h4 class="font-medium">{{ t("service_log.cost_summary") }}</h4>
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="grid gap-1"
            >{{ t("service_log.payer") }}
            <select v-model="payer" class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground">
              <option v-for="value in ['current_owner', 'previous_owner', 'unknown']" :key="value" :value="value">
                {{ t(`service_log.payers.${value}`) }}
              </option>
            </select>
          </label>
          <label class="grid gap-1"
            >{{ t("service_log.cost_kind") }}
            <select
              :value="costKind"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              @change="changeCostKind($event.target as HTMLSelectElement)"
            >
              <option v-for="value in ['unknown', 'actual', 'no_charge', 'estimate']" :key="value" :value="value">
                {{ t(`service_log.costs.${value}`) }}
              </option>
            </select>
          </label>
          <label v-if="!historical && costKind !== 'unknown'" class="grid gap-1">
            {{ t("ownership.currency") }}
            <select v-model="transactionCurrency" class="min-h-10 rounded border bg-background px-2">
              <option v-for="choice in currencyChoices" :key="choice" :value="choice">
                {{ choice.toUpperCase() }}
              </option>
            </select>
          </label>
          <template v-if="!historical && costKind !== 'unknown' && costKind !== 'no_charge' && foreign">
            <label class="grid gap-1"
              >{{ t("ownership.converted", { currency: currency.toUpperCase() }) }}
              <input v-model="converted" inputmode="decimal" class="min-h-10 rounded border bg-background px-2" />
            </label>
            <label class="grid gap-1"
              >{{ t("ownership.conversion_source") }}
              <input
                v-model="conversionSource"
                :required="converted !== ''"
                maxlength="255"
                class="min-h-10 rounded border bg-background px-2"
              />
            </label>
          </template>
          <label v-if="costKind === 'actual' || costKind === 'estimate'" class="grid gap-1"
            >{{
              t("service_log.total", {
                currency: transactionCurrency.toUpperCase(),
              })
            }}
            <input
              v-model="amount"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              inputmode="decimal"
              required
            />
          </label>
        </div>
        <p v-if="balance" class="text-sm text-muted-foreground">
          {{ t("service_log.unallocated", { amount: balance }) }}
        </p>
      </section>
      <label v-if="legacy" class="flex gap-2"
        ><input v-model="confirmLegacyDate" type="checkbox" />{{ t("service_log.confirm_legacy") }}</label
      >
      <fieldset v-if="appointment" class="space-y-3 rounded-md border p-3">
        <legend class="px-1 font-medium">
          {{ t("garage.appointments.performed") }}
        </legend>
        <p class="text-sm text-muted-foreground">
          {{ t("garage.appointments.remainder") }}
        </p>
        <ul class="space-y-2">
          <li v-for="target in appointmentTargets" :key="target.id" class="space-y-2 rounded border p-3 text-sm">
            <p class="font-medium">
              {{
                [target.name, roles.find(role => role.id === target.target.roleId)?.name].filter(Boolean).join(" · ")
              }}
            </p>
            <template v-if="linkedLine(target)">
              <p class="text-muted-foreground">
                {{
                  t("service_log.booked_work_linked", {
                    operation: operationLabel(linkedLine(target)!.definition!, linkedLine(target)!),
                  })
                }}
              </p>
              <Button type="button" size="sm" variant="outline" @click="appointmentSelection[target.id] = undefined">
                {{ t("service_log.booked_work_unlink") }}
              </Button>
            </template>
            <template v-else-if="target.available && matchingLines(target).length > 1">
              <label class="grid gap-1">
                {{ t("garage.appointments.performed") }}
                <select v-model="appointmentSelection[target.id]" class="rounded border bg-background p-2">
                  <option :value="undefined">
                    {{ t("garage.appointments.unperformed") }}
                  </option>
                  <option v-for="line in matchingLines(target)" :key="line.id" :value="line.id">
                    {{
                      t("garage.appointments.actual_line", {
                        number: lines.indexOf(line) + 1,
                        name: operationLabel(line.definition!, line),
                      })
                    }}
                  </option>
                </select>
              </label>
            </template>
            <Button
              v-else
              type="button"
              size="sm"
              variant="outline"
              :disabled="!target.available || !(bookedOperation(target) || matchingLines(target).length)"
              @click="addBookedLine(target)"
            >
              {{
                t(target.available ? "garage.appointments.add_performed" : "garage.appointments.outcomes.unavailable")
              }}
            </Button>
            <p v-if="!linkedLine(target) && matchingLines(target).length" class="text-muted-foreground">
              {{ t("service_log.booked_work_unlinked") }}
            </p>
          </li>
        </ul>
      </fieldset>
      <ServiceOperationEditor
        ref="operationEditor"
        v-model="lines"
        compact
        :group-id="groupId"
        :item-id="itemId"
        :day="date"
        :price-exponent="priceExponent"
        :price-lines="costKind !== 'unknown' && costKind !== 'no_charge'"
        :operations="operations"
        :roles="roles"
        :historical="historical"
      />
      <details class="rounded-md border p-3">
        <summary class="cursor-pointer break-words font-medium">
          {{ t("service_log.provider_invoice") }}
          <span v-if="providerId || invoiceNumber" class="font-normal text-muted-foreground">
            ·
            {{
              [providers.find(provider => provider.id === providerId)?.name, invoiceNumber].filter(Boolean).join(" · ")
            }}
          </span>
        </summary>
        <div class="mt-3 grid gap-3 sm:grid-cols-2">
          <label class="grid gap-1"
            >{{ t("service_log.provider") }}
            <select
              v-model="providerId"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            >
              <option value="">{{ t("service_log.none") }}</option>
              <option
                v-for="provider in providers.filter(p => !p.retired || p.id === providerId)"
                :key="provider.id"
                :value="provider.id"
              >
                {{ provider.name }}
              </option>
            </select>
          </label>
          <label v-if="!historical" class="grid gap-1"
            >{{ t("service_log.invoice")
            }}<input
              v-model="invoiceNumber"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              maxlength="200"
          /></label>
        </div>
      </details>
      <details v-if="historical || (active && meters.length) || visit?.reading" class="rounded-md border p-3">
        <summary class="cursor-pointer font-medium">
          {{ t("service_log.reading_summary") }}
          <span
            v-if="reportedReading || readingValue || (preserveReading && visit?.reading)"
            class="font-normal text-muted-foreground"
          >
            ·
            {{
              reportedReading
                ? [reportedReading, readingUnit].join(" ")
                : readingValue
                  ? [readingValue, meter?.displayUnit].filter(Boolean).join(" ")
                  : [visit?.reading?.value, visit?.reading?.unit].filter(Boolean).join(" ")
            }}
          </span>
        </summary>
        <div class="mt-3 grid gap-3 sm:grid-cols-2">
          <template v-if="historical">
            <label class="grid gap-1"
              >{{ t("service_log.reported_reading")
              }}<input
                v-model="reportedReading"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                inputmode="decimal"
            /></label>
            <label v-if="reportedReading" class="grid gap-1"
              >{{ t("service_log.unit") }}
              <select
                v-model="readingUnit"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              >
                <option v-for="unit in ['mi', 'km', 'h', 'min', 'cycles', 'L', 'gal_us']" :key="unit">
                  {{ unit }}
                </option>
              </select>
            </label>
          </template>
          <template v-else-if="active && meters.length">
            <label class="grid gap-1"
              >{{ t("service_log.meter") }}
              <select
                v-model="meterId"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              >
                <option value="">{{ t("service_log.unknown") }}</option>
                <option v-for="option in meters" :key="option.id" :value="option.id">
                  {{ option.name }}
                </option>
              </select>
            </label>
            <label v-if="meter" class="grid gap-1"
              >{{ t("service_log.reading", { unit: meter.displayUnit })
              }}<input
                v-model="readingValue"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                inputmode="decimal"
            /></label>
            <label v-if="meter" class="grid gap-1"
              >{{ t("service_log.reading_order")
              }}<input
                v-model.number="readingOrder"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                type="number"
                min="1"
                max="1000000"
            /></label>
            <label v-if="meter" class="flex items-center gap-2"
              ><input v-model="sameDay" type="checkbox" />{{ t("service_log.same_day") }}</label
            >
          </template>
          <label v-if="readingCanBePreserved" class="flex items-center gap-2"
            ><input v-model="preserveReading" type="checkbox" />{{ t("service_log.keep_reading") }}</label
          >
        </div>
      </details>
      <details class="rounded-md border p-3">
        <summary class="cursor-pointer font-medium">
          {{ t("service_log.evidence") }}
          <span v-if="evidence.length" class="font-normal text-muted-foreground">· {{ evidence.length }}</span>
        </summary>
        <div class="mt-3 space-y-2">
          <ul v-if="evidence.length" class="space-y-2">
            <li v-for="(link, index) in evidence" :key="link.attachmentId" class="flex flex-wrap items-center gap-2">
              <a
                class="underline"
                :href="api.garage.serviceEvidenceURL(groupId, link.itemId ?? itemId, link.attachmentId)"
              >
                {{ attachments.find(a => a.id === link.attachmentId)?.title ?? t("service_log.linked_file") }}
              </a>
              <Button type="button" variant="outline" size="sm" @click="unlink(index)">{{
                t("service_log.unlink")
              }}</Button>
            </li>
          </ul>
          <div v-if="attachments.length" class="flex flex-wrap items-end gap-2">
            <label class="grid min-w-0 gap-1"
              >{{ t("service_log.attachment") }}
              <select
                v-model="attachmentId"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              >
                <option value="">{{ t("service_log.choose") }}</option>
                <option v-for="att in attachments" :key="att.id" :value="att.id">
                  {{ att.title }}
                </option>
              </select>
            </label>
            <label class="grid gap-1"
              >{{ t("service_log.evidence_kind") }}
              <select
                v-model="evidenceKind"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              >
                <option value="receipt">{{ t("service_log.receipt") }}</option>
                <option value="service_history">
                  {{ t("service_log.history_evidence") }}
                </option>
              </select>
            </label>
            <Button type="button" variant="outline" :disabled="!attachmentId" @click="addEvidence">{{
              t("service_log.link_file")
            }}</Button>
          </div>
        </div>
      </details>
      <section v-if="preview" class="space-y-1 rounded bg-muted p-3" aria-live="polite">
        <h4 class="font-medium">{{ t("service_log.effects") }}</h4>
        <ul v-if="preview.lines.length" class="list-inside list-disc">
          <li v-for="line in preview.lines" :key="line.id">{{ operationLabel(line.definition, line) }}</li>
        </ul>
        <p v-if="preview.unallocatedMinor != null">
          {{
            t("service_log.unallocated", {
              amount: decimalAmount(preview.unallocatedMinor, preview.currencyExponent),
            })
          }}
        </p>
      </section>
      <p v-if="error" role="alert" class="text-sm text-destructive">
        {{ error }}
      </p>
      <div class="flex flex-wrap gap-2">
        <Button v-write-guard type="submit" :disabled="!current || busy">{{ t("service_log.save") }}</Button>
        <Button v-if="!historical" type="button" variant="outline" @click="submit(true)">{{
          t("service_log.preview")
        }}</Button>
        <Button type="button" variant="ghost" @click="emit('close')">{{ t("service_log.cancel") }}</Button>
      </div>
    </fieldset>
  </form>
</template>
