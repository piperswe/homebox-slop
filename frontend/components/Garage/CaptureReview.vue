<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { parseDateOnly } from "~/lib/datelib/dateOnly";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import ServiceOperationEditor from "~/components/Garage/ServiceOperationEditor.vue";
  import { Button } from "~/components/ui/button";
  import { GarageDispositionKind } from "~/lib/api/types/data-contracts";
  import type {
    CaptureConfirmation,
    InvoiceCandidate,
    InvoiceCandidates,
    CaptureDecision,
    CaptureDraftView,
    ServiceAppointmentView,
    ServiceAppointmentWorkView,
    ServiceLineInput,
    ServiceOperation,
    ServiceVisitInput,
    ServiceProvider,
  } from "~/lib/api/types/data-contracts";
  import {
    decimalAmount,
    historicalBounds,
    minorUnits,
    searchServiceOperations,
    serviceLinePayloads,
    type ServiceLineDraft,
  } from "~/lib/garage-service";

  const props = defineProps<{
    draft: CaptureDraftView;
    groupId: string;
    itemId: string;
    currency: string;
    exponent: number;
    original: string;
    providers: ServiceProvider[];
    operations: ServiceOperation[];
    appointments: ServiceAppointmentView[];
    busy: boolean;
    matchRevision: number;
  }>();
  const emit = defineEmits<{ confirm: [input: CaptureConfirmation]; dismiss: [] }>();
  const { t, locale } = useI18n();
  const { operationLabel } = useServiceOperationLabels();
  const field = (name: string) => props.draft.fields?.find(f => f.kind === name && !f.uncertain)?.value ?? "";
  const reviewed = ref(false);
  const requestKey = ref(crypto.randomUUID());
  const reading = ref(false);
  const service = ref("");
  const appointmentID = ref("");
  const performed = ref<string[]>([]);
  const capturedDate = field("date");
  const date = ref(capturedDate);
  const amount = ref(field("odometer"));
  const unit = ref(["mi", "km"].includes(field("unit")) ? field("unit") : "");
  const order = ref(1);
  const title = ref(field("operation") || field("historical_event"));
  const notes = ref("");
  const providers = computed(() => props.providers.filter(candidate => !candidate.retired));
  const provider = ref(
    providers.value.find(candidate => candidate.name.toLowerCase() === field("shop").toLowerCase())?.id ?? ""
  );
  const invoice = ref(field("invoice"));
  const precision = ref(
    parseDateOnly(capturedDate)
      ? "day"
      : /^\d{4}-\d{2}$/.test(capturedDate)
        ? "month"
        : /^\d{4}$/.test(capturedDate)
          ? "year"
          : "unknown"
  );
  const effectivePrecision = computed(() => (service.value === "history" && !reading.value ? precision.value : "day"));
  const datesByPrecision = new Map<string, string>();
  const endDate = ref("");
  const payer = ref("unknown");
  const recordCost = ref(false);
  const capturedCurrencies = props.draft.fields?.filter(entry => entry.kind === "currency") ?? [];
  const currencyMatches =
    capturedCurrencies.length > 0 &&
    capturedCurrencies.every(
      entry => !entry.uncertain && entry.value.trim().toLowerCase() === props.currency.toLowerCase()
    );
  const total = ref(currencyMatches ? field("total") : "");
  const operation = ref("");
  const operationQuery = ref("");
  const showAllOperations = ref(false);
  const extraLines = ref<ServiceLineDraft[]>([]);
  const lineAmount = ref("");
  const error = ref("");
  const rows = ref(
    (props.draft.csvRows ?? []).map(row => ({
      ...row,
      date: String(row.date),
      selected: false,
      dispositionReviewed: false,
    }))
  );
  const matches = shallowRef<InvoiceCandidates>();
  const api = useUserApi();
  const checking = ref(false);
  const matchError = ref(false);
  const dismissed = reactive(new Map<string, number>());
  const rejected = computed({
    get: () =>
      !!matches.value?.candidates.length && matches.value.candidates.every(c => dismissed.get(c.id) === c.revision),
    set: (value: boolean) => {
      for (const c of matches.value?.candidates ?? []) {
        if (value) dismissed.set(c.id, c.revision);
        else dismissed.delete(c.id);
      }
      requestKey.value = crypto.randomUUID();
    },
  });
  const offset = ref(0);
  const matchProvider = computed(() => props.providers.find(p => p.id === provider.value)?.name || field("shop"));
  let pending: AbortController | undefined;
  async function compare(start = 0) {
    pending?.abort();
    matches.value = undefined;

    matchError.value = false;
    checking.value = false;
    if (props.draft.task !== "invoice" || !invoice.value.trim()) return;
    const ctl = new AbortController();
    pending = ctl;
    checking.value = true;
    offset.value = start;
    try {
      const result = await api.garage.captureMatches(
        props.groupId,
        props.itemId,
        props.draft.id,
        { number: invoice.value, provider: matchProvider.value, offset: start },
        ctl.signal
      );
      if (ctl.signal.aborted) return;
      if (result.error) matchError.value = true;
      else matches.value = result.data;
    } catch {
      if (!ctl.signal.aborted) matchError.value = true;
    } finally {
      if (!ctl.signal.aborted) checking.value = false;
    }
  }
  watch(
    [invoice, matchProvider, () => props.draft.id, () => props.matchRevision],
    (_, __, onCleanup) => {
      dismissed.clear();
      pending?.abort();
      matches.value = undefined;
      checking.value = !!invoice.value.trim() && props.draft.task === "invoice";
      const timer = setTimeout(() => void compare(), 180);
      onCleanup(() => clearTimeout(timer));
    },
    { immediate: true, flush: "sync" }
  );
  watch(
    () => props.matchRevision,
    () => {
      reviewed.value = false;
      requestKey.value = crypto.randomUUID();
    }
  );
  onScopeDispose(() => pending?.abort());
  function fieldsFor(candidate: InvoiceCandidate) {
    return [
      ["shop", matchProvider.value, candidate.provider],
      ["invoice", invoice.value, candidate.number],
      ["date", date.value, String(candidate.date)],
      ["total", recordCost.value ? total.value : field("total"), decimalAmount(candidate.amount, candidate.exponent)],
      ["currency", recordCost.value ? props.currency : field("currency"), candidate.currency],
    ].map(([key, incoming = "", existing = ""]) => ({
      key,
      incoming,
      existing,
      different:
        !incoming ||
        !existing ||
        (key === "total" && /^-?\d+(\.\d+)?$/.test(incoming)
          ? incoming.replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "") !==
            existing.replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "")
          : incoming.trim().toLowerCase() !== existing.trim().toLowerCase()),
    }));
  }
  const reuseKeys = new Map<string, string>();
  function reuse(candidate: InvoiceCandidate) {
    if (!reviewed.value || props.busy || !matches.value?.candidates.includes(candidate)) return;
    const reuse = {
      number: invoice.value,
      revision: candidate.revision,
      visitId: candidate.id,
      attachmentId: props.draft.attachmentId,
    };
    const key = JSON.stringify(reuse);
    const intent = reuseKeys.get(key) ?? crypto.randomUUID();
    reuseKeys.set(key, intent);
    emit("confirm", { reviewed: true, requestKey: intent, decisions: [], reuse });
  }
  const ready = computed(
    () =>
      reviewed.value &&
      !checking.value &&
      !matchError.value &&
      (!matches.value?.total || (rejected.value && dismissed.size === matches.value.total)) &&
      (reading.value || service.value || rows.value.some(row => row.selected)) &&
      !rows.value.some(row => row.selected && row.kind === "disposition" && !row.dispositionReviewed)
  );
  const appointment = computed(() => props.appointments.find(entry => entry.id === appointmentID.value));
  const inputClass = "min-w-0 rounded-md border bg-background px-3 py-2 text-sm";
  const serviceChoices = computed(() =>
    props.operations.filter(op => !op.retired && !op.fields?.some(f => f.required))
  );

  const shownServiceChoices = computed(() =>
    searchServiceOperations(
      serviceChoices.value.filter(op => showAllOperations.value || op.suggested),
      operationQuery.value,
      op => operationLabel(op, op)
    )
  );
  const selectedServiceOperation = computed(() => serviceChoices.value.find(op => op.key === operation.value));
  function operationFor(work: ServiceAppointmentWorkView) {
    return serviceChoices.value.find(op => op.key === work.target.operation && op.effect === work.target.effect);
  }

  let appointmentTitle = "";
  watch(
    [appointmentID, service],
    () => {
      performed.value = [];
      if (!title.value || title.value === appointmentTitle) {
        appointmentTitle = service.value === "appointment" ? (appointment.value?.name ?? "") : "";
        title.value = appointmentTitle;
      }
    },
    { flush: "sync" }
  );

  watch(
    effectivePrecision,
    (next, previous) => {
      datesByPrecision.set(previous, date.value);
      const source = date.value || capturedDate;
      const compatible =
        next === "year"
          ? source.slice(0, 4)
          : next === "month"
            ? source.slice(0, 7)
            : next === "unknown"
              ? ""
              : parseDateOnly(source)
                ? source
                : parseDateOnly(capturedDate)
                  ? capturedDate
                  : "";
      date.value = datesByPrecision.get(next) || compatible;
    },
    { flush: "sync" }
  );

  watch(providers, next => {
    if (provider.value && !next.some(candidate => candidate.id === provider.value)) provider.value = "";
  });

  watch(
    [
      appointmentID,
      performed,
      reading,
      service,
      date,
      amount,
      unit,
      order,
      title,
      notes,
      provider,
      invoice,
      precision,
      endDate,
      payer,
      recordCost,
      total,
      operation,
      lineAmount,
      extraLines,
      rows,
    ],
    () => {
      requestKey.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );

  function documentDecisions(): CaptureDecision[] {
    const decisions: CaptureDecision[] = [];
    if (reading.value) {
      if (!amount.value || !unit.value || !parseDateOnly(date.value)) throw new Error(t("capture.reading_required"));
      decisions.push({
        row: 0,
        reading: {
          at: { date: date.value, order: order.value },
          rawValue: inputUsageDecimal(amount.value, locale.value),
          unit: unit.value,
        },
      });
    }
    if (!service.value) return decisions;
    if (!title.value.trim() || (service.value !== "history" && !parseDateOnly(date.value))) {
      throw new Error(t("capture.service_required"));
    }
    const selectedOperation = serviceChoices.value.find(op => op.key === operation.value);
    if (extraLines.value.some(line => line.partSelectionInvalid)) throw new Error(t("garage_parts.choose_valid_part"));
    const extra = serviceLinePayloads(
      recordCost.value
        ? extraLines.value
        : extraLines.value.map(line => ({ ...line, amount: "", parts: "", labor: "", discount: "" })),
      props.exponent,
      t("service_log.operation_required"),
      t("service_log.package_pending"),
      locale.value
    );
    const lines: ServiceLineInput[] = selectedOperation
      ? [
          {
            operationKey: selectedOperation.key,
            operationRevision: selectedOperation.revision,
            answers: {},
            followUp: false,
            notes: "",
            amountMinor:
              recordCost.value && lineAmount.value
                ? minorUnits(lineAmount.value, props.exponent, locale.value)
                : undefined,
          },
        ]
      : [];
    if (lines.length) {
      for (const line of extra) {
        if (line.relatedLine?.index != null) line.relatedLine.index += lines.length;
      }
    }
    lines.push(...extra);
    const base = {
      requestKey: requestKey.value,
      expectedRevision: 0,
      title: title.value,
      notes: notes.value,
      payer: payer.value,
      providerId: provider.value || undefined,
      costKind: recordCost.value ? "actual" : "unknown",
      currency: recordCost.value ? props.currency : undefined,
      totalMinor: recordCost.value ? minorUnits(total.value, props.exponent, locale.value) : undefined,
      evidence: [],
      lines,
    };
    if (service.value === "history") {
      const historyPrecision = reading.value ? "day" : precision.value;
      decisions.push({
        row: 0,
        history: {
          ...base,
          precision: historyPrecision,
          ...historicalBounds(historyPrecision, date.value, endDate.value, t("service_log.invalid_history_date")),
          confidence: "reported",
          provenance: "invoice",
          reportedReading: "",
          readingUnit: "",
        },
      });
    } else {
      const visit: ServiceVisitInput = {
        ...base,
        date: date.value,
        invoiceNumber: invoice.value,
        confirmLegacyDate: false,
      };
      decisions.push(service.value === "appointment" ? appointmentDecision(visit) : { row: 0, visit });
    }
    return decisions;
  }

  function appointmentDecision(visit: ServiceVisitInput): CaptureDecision {
    const booked = appointment.value;
    if (!booked) throw new Error(t("capture.appointment_required"));
    const wholeItem = "00000000-0000-0000-0000-000000000000";
    const work = booked.targets
      .filter(target => performed.value.includes(target.id))
      .map(target => {
        const op = operationFor(target);
        if (!op || !target.available) throw new Error(t("capture.booked_operation_required"));
        const roleID = target.target.roleId;
        let lineIndex = visit.lines.findIndex(
          line =>
            line.operationKey === op.key &&
            line.operationRevision === op.revision &&
            (line.roleId ?? wholeItem) === roleID
        );
        if (lineIndex < 0) {
          lineIndex = visit.lines.length;
          visit.lines.push({
            operationKey: op.key,
            operationRevision: op.revision,
            roleId: roleID === wholeItem ? undefined : roleID,
            answers: {},
            followUp: false,
            notes: "",
          });
        }
        return { targetId: target.id, lineIndex, expectedLink: target.expectedLink };
      });
    if (!visit.lines.length) throw new Error(t("capture.booked_operation_required"));
    return {
      row: 0,
      appointment: {
        id: booked.id,
        expectedRevision: booked.revision,
        requestKey: requestKey.value,
        visit,
        performed: work,
      },
    };
  }

  function dispositionLabel(kind?: GarageDispositionKind | null) {
    if (!kind) return t("ownership.disposition.kinds.unknown");
    return Object.values(GarageDispositionKind).includes(kind) ? t(`ownership.disposition.kinds.${kind}`) : kind;
  }

  function csvDecisions(): CaptureDecision[] {
    return rows.value
      .filter(row => row.selected)
      .map((row): CaptureDecision => {
        if (row.kind === "disposition" && row.dispositionKind && row.datePrecision && props.draft.itemUpdatedAt) {
          return {
            row: row.number,
            disposition: {
              kind: row.dispositionKind,
              precision: row.datePrecision,
              date: row.date,
              notes: row.notes,
              amountMinor: row.proceedsMinor,
              expectedUpdatedAt: String(props.draft.itemUpdatedAt),
              requestKey: requestKey.value,
              reviewDisposition: row.dispositionReviewed,
            },
          };
        }
        if (row.kind === "reading" && row.value && row.unit && row.date) {
          return {
            row: row.number,
            reading: {
              at: { date: row.date, order: row.order },
              rawValue: inputUsageDecimal(row.value, locale.value),
              unit: row.unit,
            },
          };
        }
        if (row.kind === "history" && row.title.trim()) {
          return {
            row: row.number,
            history: {
              requestKey: requestKey.value,
              expectedRevision: 0,
              title: row.title,
              notes: row.notes,
              payer: "unknown",
              costKind: "unknown",
              precision: row.date ? "day" : "unknown",
              dateFrom: row.date || undefined,
              dateTo: row.date || undefined,
              confidence: "reported",
              provenance: "other",
              reportedReading: "",
              readingUnit: "",
              lines: [],
              evidence: [],
            },
          };
        }
        throw new Error(t("capture.row_required", { row: row.number }));
      });
  }

  function submit() {
    if (!ready.value || props.busy) return;
    error.value = "";
    try {
      const decisions = props.draft.task === "csv" ? csvDecisions() : documentDecisions();
      emit("confirm", {
        reviewed: reviewed.value,
        requestKey: requestKey.value,
        decisions,
        ...(props.draft.task === "invoice" && service.value === "history" ? { reviewedNumber: invoice.value } : {}),
        ...(dismissed.size ? { rejected: Array.from(dismissed, ([id, revision]) => ({ id, revision })) } : {}),
      });
    } catch (err) {
      error.value = err instanceof Error ? err.message : t("capture.error");
    }
  }
</script>

<template>
  <form class="space-y-4 rounded-lg border p-3" @submit.prevent="submit">
    <h3 class="font-semibold">{{ t("capture.review") }}</h3>
    <p v-if="draft.provider" class="break-words text-sm">{{ draft.provider }} / {{ draft.model }}</p>
    <a :href="original" class="text-sm underline" target="_blank" rel="noopener noreferrer">
      {{ t("capture.original") }}
    </a>
    <ul v-if="draft.warnings?.length" class="list-disc space-y-1 pl-5 text-sm">
      <li v-for="warning in draft.warnings" :key="warning">{{ warning }}</li>
    </ul>
    <fieldset :disabled="busy" class="space-y-4">
      <template v-if="draft.task === 'csv'">
        <p v-if="!rows.length" role="status">{{ t("capture.no_rows") }}</p>
        <div v-for="row in rows" :key="row.number" class="space-y-2 rounded-md border p-3">
          <label class="flex items-center gap-2">
            <input
              v-model="row.selected"
              type="checkbox"
              :disabled="row.kind === 'disposition' && Boolean(row.problems?.length)"
            />
            {{ t("capture.row", { row: row.number }) }}
          </label>
          <ul v-if="row.problems?.length" class="list-disc pl-5 text-sm">
            <li v-for="problem in row.problems" :key="problem">{{ problem }}</li>
          </ul>
          <div v-if="row.kind === 'disposition'" class="space-y-1 text-sm">
            <p class="font-medium">
              {{ dispositionLabel(row.dispositionKind) }} ·
              {{ row.date || t("ownership.disposition.dates.unknown") }}
            </p>
            <p>
              {{ t("ownership.disposition.proceeds_input", { currency: currency.toUpperCase() }) }}:
              {{
                row.proceedsMinor == null ? t("ownership.missing_amount") : decimalAmount(row.proceedsMinor, exponent)
              }}
            </p>
            <p v-if="row.notes" class="whitespace-pre-wrap break-words">{{ row.notes }}</p>
            <template v-if="row.selected">
              <p>{{ t("ownership.disposition.import_notice") }}</p>
              <label class="flex items-center gap-2">
                <input v-model="row.dispositionReviewed" type="checkbox" />
                {{ t("ownership.disposition.review") }}
              </label>
            </template>
          </div>
          <p v-else-if="!row.selected" class="break-words text-sm">
            {{ [row.date, row.value, row.unit, row.title].filter(Boolean).join(" · ") }}
          </p>
          <div v-else class="grid gap-2 sm:grid-cols-2">
            <label class="grid gap-1"
              >{{ t("capture.record") }}
              <select v-model="row.kind" :class="inputClass">
                <option value="reading">{{ t("capture.reading") }}</option>
                <option value="history">{{ t("service_log.historical") }}</option>
              </select>
            </label>
            <label class="grid gap-1"
              >{{ t("capture.date") }}<input v-model="row.date" type="date" :class="inputClass"
            /></label>
            <template v-if="row.kind === 'reading'">
              <label class="grid gap-1"
                >{{ t("capture.value")
                }}<input v-model="row.value" inputmode="decimal" maxlength="20" :class="inputClass"
              /></label>
              <label class="grid gap-1"
                >{{ t("service_log.unit") }}
                <select v-model="row.unit" :class="inputClass">
                  <option value="">—</option>
                  <option>mi</option>
                  <option>km</option>
                </select>
              </label>
              <label class="grid gap-1"
                >{{ t("service_log.reading_order")
                }}<input v-model.number="row.order" type="number" min="1" max="1000000" :class="inputClass"
              /></label>
            </template>
            <template v-else>
              <label class="grid gap-1"
                >{{ t("service_log.title") }}<input v-model="row.title" maxlength="255" :class="inputClass"
              /></label>
              <label class="grid gap-1"
                >{{ t("service_log.notes") }}<input v-model="row.notes" maxlength="1000" :class="inputClass"
              /></label>
            </template>
          </div>
        </div>
      </template>
      <template v-else>
        <dl class="space-y-1 text-sm">
          <div v-for="(suggestion, index) in draft.fields" :key="index" class="grid gap-1 border-b py-1 sm:grid-cols-2">
            <dt>{{ t(`capture.fields.${suggestion.kind}`) }} · {{ t("capture.page", { page: suggestion.page }) }}</dt>
            <dd class="break-words">
              {{ suggestion.value }}
              <span v-if="suggestion.uncertain" class="font-medium">({{ t("capture.uncertain") }})</span>
            </dd>
          </div>
        </dl>
        <label class="flex gap-2">
          <input v-model="reading" type="checkbox" />
          {{ t("capture.reading") }}
        </label>
        <label v-if="draft.task === 'invoice'" class="grid gap-1"
          >{{ t("capture.record") }}
          <select v-model="service" :class="inputClass">
            <option value="">{{ t("capture.skip_service") }}</option>
            <option value="visit">{{ t("service_log.visit") }}</option>
            <option v-if="appointments.length" value="appointment">{{ t("capture.complete_appointment") }}</option>
            <option value="history">{{ t("service_log.historical") }}</option>
          </select>
        </label>
        <div v-if="service === 'appointment'" class="space-y-2">
          <label class="grid gap-1"
            >{{ t("capture.appointment") }}
            <select v-model="appointmentID" :class="inputClass">
              <option value="">{{ t("capture.choose_appointment") }}</option>
              <option v-for="booking in appointments" :key="booking.id" :value="booking.id">
                {{ booking.name }} · {{ booking.scheduledDate }}
              </option>
            </select>
          </label>
          <fieldset v-if="appointment?.targets.length" class="space-y-1">
            <legend>{{ t("capture.performed") }}</legend>
            <label v-for="target in appointment.targets" :key="target.id" class="flex items-center gap-2">
              <input
                v-model="performed"
                type="checkbox"
                :value="target.id"
                :disabled="!target.available || !operationFor(target)"
              />
              {{ target.name }}
            </label>
            <p class="text-sm">{{ t("capture.unchecked_work") }}</p>
          </fieldset>
        </div>
        <div v-if="reading || service" class="grid gap-2 sm:grid-cols-2">
          <label v-if="service === 'history' && !reading" class="grid gap-1"
            >{{ t("capture.precision") }}
            <select v-model="precision" :class="inputClass">
              <option v-for="kind in ['day', 'month', 'year', 'range', 'unknown']" :key="kind" :value="kind">
                {{ t(`capture.precisions.${kind}`) }}
              </option>
            </select>
          </label>
          <label v-if="precision !== 'unknown' || reading || service !== 'history'" class="grid gap-1"
            >{{ t("capture.date") }}
            <input
              v-model="date"
              :type="
                reading || service !== 'history' || precision === 'range' || precision === 'day'
                  ? 'date'
                  : precision === 'month'
                    ? 'month'
                    : 'text'
              "
              :class="inputClass"
            />
          </label>
          <label v-if="service === 'history' && !reading && precision === 'range'" class="grid gap-1">
            {{ t("capture.end_date") }}<input v-model="endDate" type="date" :class="inputClass" />
          </label>
          <template v-if="reading">
            <label class="grid gap-1"
              >{{ t("capture.value") }}<input v-model="amount" maxlength="20" inputmode="decimal" :class="inputClass"
            /></label>
            <label class="grid gap-1"
              >{{ t("service_log.unit") }}
              <select v-model="unit" :class="inputClass">
                <option value="">—</option>
                <option>mi</option>
                <option>km</option>
              </select>
            </label>
            <label class="grid gap-1"
              >{{ t("service_log.reading_order")
              }}<input v-model.number="order" type="number" min="1" max="1000000" :class="inputClass"
            /></label>
          </template>
          <template v-if="service">
            <label class="grid gap-1"
              >{{ t("service_log.title") }}<input v-model="title" maxlength="255" :class="inputClass"
            /></label>
            <label class="grid gap-1"
              >{{ t("service_log.notes") }}<input v-model="notes" maxlength="2500" :class="inputClass"
            /></label>
            <label class="grid gap-1"
              >{{ t("capture.fields.shop") }}
              <select v-model="provider" :class="inputClass">
                <option value="">{{ t("service_log.unknown") }}</option>
                <option v-for="shop in providers" :key="shop.id" :value="shop.id">{{ shop.name }}</option>
              </select>
            </label>
            <label v-if="service !== 'history' || draft.task === 'invoice'" class="grid gap-1"
              >{{ t("capture.fields.invoice") }}<input v-model="invoice" maxlength="200" :class="inputClass"
            /></label>
            <label class="grid gap-1"
              >{{ t("capture.payer") }}
              <select v-model="payer" :class="inputClass">
                <option value="unknown">{{ t("service_log.unknown") }}</option>
                <option value="current_owner">{{ t("capture.current_owner") }}</option>
                <option value="previous_owner">{{ t("capture.previous_owner") }}</option>
              </select>
            </label>
            <label class="flex items-center gap-2"
              ><input v-model="recordCost" type="checkbox" />{{ t("capture.record_cost") }}</label
            >
            <label v-if="recordCost" class="grid gap-1"
              >{{ t("capture.total", { currency: currency.toUpperCase() })
              }}<input v-model="total" inputmode="decimal" :class="inputClass"
            /></label>
            <label class="grid gap-1">
              {{ t("service_log.search_operations") }}
              <input v-model="operationQuery" type="search" :class="inputClass" />
            </label>
            <label class="flex items-center gap-2">
              <input v-model="showAllOperations" type="checkbox" />{{ t("service_log.all_operations") }}
            </label>
            <label class="grid gap-1"
              >{{ t("capture.fields.operation") }}
              <select v-model="operation" :class="inputClass">
                <option value="">{{ t("capture.skip_operation") }}</option>
                <option v-if="operation && !shownServiceChoices.some(op => op.key === operation)" :value="operation">
                  {{
                    selectedServiceOperation
                      ? operationLabel(selectedServiceOperation, selectedServiceOperation)
                      : operation
                  }}
                </option>
                <option v-for="op in shownServiceChoices" :key="op.key" :value="op.key">
                  {{ operationLabel(op, op) }}
                </option>
              </select>
            </label>
            <label v-if="operation && recordCost" class="grid gap-1"
              >{{ t("capture.line_amount") }}<input v-model="lineAmount" inputmode="decimal" :class="inputClass"
            /></label>
          </template>
        </div>
      </template>
      <section
        v-if="checking || matchError || matches?.total"
        class="space-y-3 rounded-md border p-3"
        :aria-label="t('capture.matches.title')"
      >
        <h3 class="font-medium">{{ t("capture.matches.title") }}</h3>
        <p v-if="checking" role="status">{{ t("global.loading") }}</p>
        <p v-else-if="matchError" role="alert">
          {{ t("capture.matches.error") }}
          <Button type="button" variant="outline" @click="compare(offset)">{{ t("global.retry") }}</Button>
        </p>
        <template v-else-if="matches">
          <p>{{ t("capture.matches.count", { count: matches.total }) }}</p>
          <article
            v-for="candidate in matches.candidates"
            :key="candidate.id"
            class="space-y-2 rounded-md bg-muted/40 p-3 text-sm"
          >
            <div class="grid grid-cols-2 gap-2 font-medium">
              <span>{{ t("capture.matches.incoming") }}</span><span>{{ t("capture.matches.existing") }}</span>
            </div>
            <dl>
              <div v-for="pair in fieldsFor(candidate)" :key="pair.key" class="grid grid-cols-2 gap-x-2 border-t py-2">
                <dt class="col-span-2 text-muted-foreground">
                  {{ t("capture.fields." + pair.key) }}
                  <strong v-if="pair.different"> · {{ t("capture.matches.check") }}</strong>
                </dt>
                <dd class="min-w-0 break-words">{{ pair.incoming || t("capture.matches.missing") }}</dd>
                <dd class="min-w-0 break-words">{{ pair.existing || t("capture.matches.missing") }}</dd>
              </div>
            </dl>
            <p>{{ t(candidate.linked ? "capture.matches.linked" : "capture.matches.link") }}</p>
            <Button type="button" :disabled="busy || !reviewed || rejected" @click="reuse(candidate)">{{
              t("capture.matches.reuse")
            }}</Button>
          </article>
          <div class="flex flex-wrap gap-2">
            <Button v-if="offset" type="button" variant="outline" @click="compare(offset - 10)">{{
              t("capture.matches.previous")
            }}</Button>
            <Button v-if="offset + 10 < matches.total" type="button" variant="outline" @click="compare(offset + 10)">{{
              t("capture.matches.next")
            }}</Button>
          </div>
          <label class="flex gap-2"
            ><input v-model="rejected" type="checkbox" />{{ t("capture.matches.reject") }}</label
          >
        </template>
      </section>
      <label class="flex gap-2">
        <input v-model="reviewed" type="checkbox" />
        {{ t("capture.reviewed") }}
      </label>
      <p v-if="error" role="alert">{{ error }}</p>
      <div class="flex flex-wrap gap-2">
        <Button type="submit" :disabled="!ready || busy">{{ t("capture.confirm") }}</Button>
        <Button type="button" variant="outline" @click="emit('dismiss')">{{ t("capture.dismiss") }}</Button>
      </div>
      <details v-if="service && draft.task !== 'csv'" class="space-y-2">
        <summary>{{ t("service_log.operations") }}</summary>
        <ServiceOperationEditor
          v-model="extraLines"
          :group-id="groupId"
          :item-id="itemId"
          :day="date"
          :price-lines="recordCost"
          :price-exponent="exponent"
          :operations="operations"
          :historical="service === 'history'"
        />
      </details>
    </fieldset>
  </form>
</template>
