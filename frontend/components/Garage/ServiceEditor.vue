<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { decimalAmount, historicalBounds, minorUnits } from "~/lib/garage-service";
  import type {
    EvidenceLink,
    GarageOperationDefinition,
    GarageServiceAnswer,
    HistoricalService,
    ItemAttachment,
    MaintenanceEntryWithDetails,
    MeterSummary,
    ServiceLineInput,
    ServiceOperation,
    ServiceProvider,
    ServiceRole,
    ServiceVisit,
    VisitReading,
  } from "~/lib/api/types/data-contracts";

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
    historical: boolean;
  }>();
  const emit = defineEmits<{ close: []; saved: [] }>();
  const { t, te } = useI18n();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  const existing = props.history ?? props.visit;
  const detailed = ref(props.historical || !!existing?.lines.length);
  const title = ref(existing?.title ?? props.legacy?.name ?? "");
  const notes = ref(existing?.notes ?? props.legacy?.description ?? "");
  const date = ref(props.visit?.date ? String(props.visit.date) : String(props.legacy?.completedDate || props.today));
  const providerId = ref(existing?.providerId ?? "");
  const invoiceNumber = ref(props.visit?.invoiceNumber ?? "");
  const payer = ref(existing?.payer ?? (props.historical ? "unknown" : "current_owner"));
  const costKind = ref(existing?.costKind ?? (props.legacy && Number(props.legacy.cost) > 0 ? "actual" : "unknown"));
  const amount = ref(
    existing ? decimalAmount(existing.totalMinor, existing.currencyExponent) : (props.legacy?.cost ?? "")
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
  const confirmLegacyDate = ref(false);
  const evidence = ref<EvidenceLink[]>(existing?.evidence?.map(link => ({ ...link })) ?? []);
  const attachmentId = ref("");
  const evidenceKind = ref("receipt");
  const includeAll = ref(false);
  const error = ref("");
  const busy = ref(false);
  const preview = ref<ServiceVisit>();
  const key = ref(crypto.randomUUID());

  type DraftLine = {
    id: string;
    savedId?: string;
    suggested?: Record<string, GarageServiceAnswer>;
    definition?: GarageOperationDefinition;
    roleId: string;
    answers: Record<string, GarageServiceAnswer>;
    notes: string;
    followUp: boolean;
    amount: string;
    parts: string;
    labor: string;
    discount: string;
  };
  const lines = ref<DraftLine[]>(
    (existing?.lines ?? []).map(line => ({
      id: line.id,
      savedId: line.id,
      definition: line.definition,
      roleId: line.roleId ?? "",
      answers: Object.fromEntries(Object.entries(line.answers ?? {}).map(([id, answer]) => [id, { ...answer }])),
      notes: line.notes,
      followUp: line.followUp,
      amount:
        line.partsMinor == null && line.laborMinor == null && line.discountMinor == null
          ? decimalAmount(line.amountMinor, props.exponent)
          : "",
      parts: decimalAmount(line.partsMinor, props.exponent),
      labor: decimalAmount(line.laborMinor, props.exponent),
      discount: decimalAmount(line.discountMinor, props.exponent),
    }))
  );

  const catalog = computed(() => props.operations.filter(op => !op.retired && (includeAll.value || op.suggested)));
  const meter = computed(() => props.meters.find(m => m.id === meterId.value));
  const dateType = computed(() =>
    precision.value === "year" ? "text" : precision.value === "month" ? "month" : "date"
  );
  const effects = computed(() => lines.value.flatMap(line => (line.definition ? [line.definition.effect] : [])));

  function addLine() {
    lines.value.push({
      id: crypto.randomUUID(),
      roleId: "",
      answers: {},
      notes: "",
      followUp: false,
      amount: "",
      parts: "",
      labor: "",
      discount: "",
    });
  }

  function moveLine(index: number, step: number) {
    const entry = lines.value[index];
    lines.value.splice(index, 1);
    lines.value.splice(index + step, 0, entry!);
  }

  function selectOperation(line: DraftLine, key: string) {
    line.savedId = undefined;
    line.definition = props.operations.find(op => op.key === key);
    line.roleId = "";
    line.answers = {};
  }

  function catalogLabel(key: string, name: string) {
    const label = `service_log.catalog.${key}`;
    return te(label) ? t(label) : name;
  }

  async function suggestAnswers(line: DraftLine) {
    const op = line.definition;
    if (!op || !current.value) return;
    const role = line.roleId;
    const result = await api.garage.serviceAnswerSuggestion(
      props.groupId,
      props.itemId,
      op.key,
      op.revision,
      role || undefined
    );
    if (!current.value || result.error || line.definition?.key !== op.key || line.roleId !== role) return;
    line.suggested = result.data.answers;
  }
  function setAnswer(line: DraftLine, id: string, value: string, unit?: string) {
    line.answers[id] = { value, unit };
  }

  async function unlink(index: number) {
    const result = await useConfirm().open(t("service_log.unlink_confirm"));
    if (!result.isCanceled && current.value) evidence.value.splice(index, 1);
  }

  function addEvidence() {
    if (attachmentId.value && !evidence.value.some(link => link.attachmentId === attachmentId.value)) {
      evidence.value.push({ attachmentId: attachmentId.value, kind: evidenceKind.value });
      attachmentId.value = "";
    }
  }

  function linePayload(line: DraftLine): ServiceLineInput {
    if (!line.definition) throw new Error(t("service_log.operation_required"));
    return {
      lineId: line.savedId,
      operationKey: line.definition.key,
      operationRevision: line.definition.revision,
      roleId: line.roleId || undefined,
      answers: Object.fromEntries(Object.entries(line.answers).filter(([, answer]) => answer.value !== "")),
      notes: line.notes,
      followUp: line.followUp,
      amountMinor: minorUnits(line.amount, props.exponent),
      partsMinor: minorUnits(line.parts, props.exponent),
      laborMinor: minorUnits(line.labor, props.exponent),
      discountMinor: minorUnits(line.discount, props.exponent),
    };
  }

  function readingPayload(): VisitReading | undefined {
    if (meter.value && readingValue.value) {
      return {
        meterId: meter.value.id,
        confirmSameDay: sameDay.value,
        observation: {
          at: { date: date.value, order: readingOrder.value },
          rawValue: readingValue.value,
          unit: meter.value.displayUnit,
        },
      };
    }
    if (preserveReading.value && props.visit?.reading) {
      return { readingId: props.visit.reading.id, confirmSameDay: false };
    }
  }

  async function submit(check = false) {
    if (!current.value || busy.value) return;
    error.value = "";
    busy.value = true;
    try {
      const total =
        costKind.value === "unknown"
          ? undefined
          : costKind.value === "no_charge"
            ? 0
            : minorUnits(String(amount.value), props.exponent);
      const common = {
        requestKey: key.value,
        expectedRevision: existing?.revision ?? 0,
        title: title.value,
        notes: notes.value,
        payer: payer.value,
        costKind: costKind.value,
        currency: total == null ? undefined : props.currency,
        totalMinor: total,
        providerId: providerId.value || undefined,
        lines: lines.value.map(linePayload),
        evidence: evidence.value,
      };
      const result = props.historical
        ? await api.garage.saveHistoricalService(props.groupId, props.itemId, props.history?.id, {
            ...common,
            precision: precision.value,
            ...historicalBounds(precision.value, historicalDate.value, historicalEnd.value),
            confidence: confidence.value,
            provenance: provenance.value,
            reportedReading: reportedReading.value,
            readingUnit: reportedReading.value ? readingUnit.value : "",
          })
        : await api.garage.saveServiceVisit(
            props.groupId,
            props.itemId,
            props.visit?.id,
            {
              ...common,
              date: date.value,
              legacyEntryId: props.legacy?.id,
              confirmLegacyDate: confirmLegacyDate.value,
              invoiceNumber: invoiceNumber.value,
              reading: readingPayload(),
            },
            check
          );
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
    ],
    () => {
      preview.value = undefined;
      key.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );
</script>

<template>
  <form class="space-y-4 rounded-lg border p-4" @submit.prevent="submit()">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h3 class="text-base font-semibold">{{ t(historical ? "service_log.historical" : "service_log.visit") }}</h3>
      <Button type="button" size="sm" variant="outline" @click="detailed = !detailed">
        {{ t(detailed ? "service_log.quick" : "service_log.detailed") }}
      </Button>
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
          <select v-model="costKind" class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground">
            <option v-for="value in ['unknown', 'actual', 'no_charge', 'estimate']" :key="value" :value="value">
              {{ t(`service_log.costs.${value}`) }}
            </option>
          </select>
        </label>
        <label v-if="costKind === 'actual' || costKind === 'estimate'" class="grid gap-1"
          >{{ t("service_log.total", { currency: currency.toUpperCase() }) }}
          <input
            v-model="amount"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            inputmode="decimal"
            required
          />
        </label>
      </div>
      <label class="grid gap-1"
        >{{ t("service_log.notes")
        }}<textarea
          v-model="notes"
          class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
          maxlength="2500"
        />
      </label>
      <label v-if="legacy" class="flex gap-2"
        ><input v-model="confirmLegacyDate" type="checkbox" />{{ t("service_log.confirm_legacy") }}</label
      >
      <template v-if="detailed">
        <div class="grid gap-3 sm:grid-cols-2">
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
                <option v-for="option in meters" :key="option.id" :value="option.id">{{ option.name }}</option>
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
          <label v-if="visit?.reading" class="flex items-center gap-2"
            ><input v-model="preserveReading" type="checkbox" />{{ t("service_log.keep_reading") }}</label
          >
        </div>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h4 class="font-medium">{{ t("service_log.operations") }}</h4>
          <label class="flex gap-2 text-sm"
            ><input v-model="includeAll" type="checkbox" />{{ t("service_log.all_operations") }}</label
          >
        </div>
        <fieldset v-for="(line, index) in lines" :key="line.id" class="min-w-0 space-y-3 rounded border p-3">
          <legend class="px-1 text-sm">{{ t("service_log.line", { number: index + 1 }) }}</legend>
          <div class="grid gap-3 sm:grid-cols-2">
            <label class="grid min-w-0 gap-1"
              >{{ t("service_log.operation") }}
              <select
                :value="line.definition?.key"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                required
                @change="selectOperation(line, ($event.target as HTMLSelectElement).value)"
              >
                <option value="">{{ t("service_log.choose") }}</option>
                <option
                  v-if="line.definition && !catalog.some(op => op.key === line.definition?.key)"
                  :value="line.definition.key"
                >
                  {{ catalogLabel(line.definition.key, line.definition.label) }}
                </option>
                <option v-for="operation in catalog" :key="operation.key" :value="operation.key">
                  {{ catalogLabel(operation.key, operation.label) }}
                </option>
              </select>
            </label>
            <label v-if="line.definition" class="grid min-w-0 gap-1"
              >{{ t("service_log.role") }}
              <select
                v-model="line.roleId"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                @change="
                  line.savedId = undefined;
                  line.suggested = undefined;
                "
              >
                <option value="">{{ t("service_log.whole_item") }}</option>
                <option
                  v-for="role in roles.filter(
                    r => r.component === line.definition?.component && (!r.retired || r.id === line.roleId)
                  )"
                  :key="role.id"
                  :value="role.id"
                >
                  {{ role.name }}
                </option>
              </select>
            </label>
            <template v-for="field in line.definition?.fields" :key="field.id">
              <label class="grid min-w-0 gap-1"
                >{{ field.label }}
                <select
                  v-if="field.type === 'enum' || field.type === 'boolean'"
                  :required="field.required ?? false"
                  class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                  :value="line.answers[field.id]?.value ?? ''"
                  @change="setAnswer(line, field.id, ($event.target as HTMLSelectElement).value)"
                >
                  <option value="">{{ t("service_log.unknown") }}</option>
                  <option v-for="choice in field.choices ?? ['true', 'false']" :key="choice">{{ choice }}</option>
                </select>
                <input
                  v-else
                  :type="field.type === 'date' ? 'date' : 'text'"
                  :inputmode="['integer', 'number'].includes(field.type) ? 'decimal' : 'text'"
                  :required="field.required ?? false"
                  class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                  :value="line.answers[field.id]?.value ?? ''"
                  @input="
                    setAnswer(
                      line,
                      field.id,
                      ($event.target as HTMLInputElement).value,
                      line.answers[field.id]?.unit ?? field.units?.[0]
                    )
                  "
                />
              </label>
              <label v-if="field.units?.length" class="grid gap-1"
                >{{ t("service_log.unit_for", { field: field.label }) }}
                <select
                  class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                  :value="line.answers[field.id]?.unit ?? field.units[0]"
                  @change="
                    setAnswer(
                      line,
                      field.id,
                      line.answers[field.id]?.value ?? '',
                      ($event.target as HTMLSelectElement).value
                    )
                  "
                >
                  <option v-for="unit in field.units" :key="unit">{{ unit }}</option>
                </select>
              </label>
            </template>
            <template v-if="costKind !== 'unknown'">
              <label v-for="field in ['amount', 'parts', 'labor', 'discount'] as const" :key="field" class="grid gap-1"
                >{{ t(`service_log.${field}`)
                }}<input
                  v-model="line[field]"
                  class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                  inputmode="decimal"
              /></label>
            </template>
          </div>

          <div v-if="line.definition?.fields.length" class="space-y-2">
            <Button type="button" size="sm" variant="outline" @click="suggestAnswers(line)">{{
              t("service_log.suggest_answers")
            }}</Button>
            <p v-if="line.suggested && !Object.keys(line.suggested).length" class="text-sm">
              {{ t("service_log.no_answers") }}
            </p>
            <ul v-else-if="line.suggested" class="space-y-1 text-sm">
              <li v-for="(answer, id) in line.suggested" :key="id">
                {{ line.definition.fields.find(field => field.id === id)?.label ?? id }}: {{ answer.value }}
                {{ answer.unit }}
              </li>
            </ul>
            <Button
              v-if="line.suggested && Object.keys(line.suggested).length"
              type="button"
              size="sm"
              variant="outline"
              @click="line.answers = { ...line.suggested, ...line.answers }"
              >{{ t("service_log.use_answers") }}</Button
            >
          </div>
          <label class="grid gap-1"
            >{{ t("service_log.line_notes")
            }}<input
              v-model="line.notes"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              maxlength="1500"
          /></label>
          <label class="flex items-center gap-2"
            ><input v-model="line.followUp" type="checkbox" />{{ t("service_log.follow_up") }}</label
          >
          <div class="flex flex-wrap gap-2">
            <Button type="button" variant="outline" size="sm" :disabled="index === 0" @click="moveLine(index, -1)">{{
              t("service_log.move_up")
            }}</Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              :disabled="index + 1 === lines.length"
              @click="moveLine(index, 1)"
              >{{ t("service_log.move_down") }}</Button
            >
            <Button type="button" variant="outline" size="sm" @click="lines.splice(index, 1)">{{
              t("service_log.remove_line")
            }}</Button>
          </div>
        </fieldset>
        <Button type="button" variant="outline" @click="addLine">{{ t("service_log.add_line") }}</Button>
        <div class="space-y-2">
          <h4 class="font-medium">{{ t("service_log.evidence") }}</h4>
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
                <option v-for="att in attachments" :key="att.id" :value="att.id">{{ att.title }}</option>
              </select>
            </label>
            <label class="grid gap-1"
              >{{ t("service_log.evidence_kind") }}
              <select
                v-model="evidenceKind"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              >
                <option value="receipt">{{ t("service_log.receipt") }}</option>
                <option value="service_history">{{ t("service_log.history_evidence") }}</option>
              </select>
            </label>
            <Button type="button" variant="outline" :disabled="!attachmentId" @click="addEvidence">{{
              t("service_log.link_file")
            }}</Button>
          </div>
        </div>
      </template>
      <section v-if="effects.length || preview" class="space-y-1 rounded bg-muted p-3" aria-live="polite">
        <h4 class="font-medium">{{ t("service_log.effects") }}</h4>
        <ul class="list-inside list-disc">
          <li v-for="(effect, i) in effects" :key="i">{{ effect.replaceAll("_", " ") }}</li>
        </ul>
        <p v-if="preview?.unallocatedMinor != null">
          {{ t("service_log.unallocated", { amount: decimalAmount(preview.unallocatedMinor, exponent) }) }}
        </p>
      </section>
      <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <div class="flex flex-wrap gap-2">
        <Button v-write-guard type="submit" :disabled="!current || busy">{{ t("service_log.save") }}</Button>
        <Button v-if="!historical && detailed" type="button" variant="outline" @click="submit(true)">{{
          t("service_log.preview")
        }}</Button>
        <Button type="button" variant="ghost" @click="emit('close')">{{ t("service_log.cancel") }}</Button>
      </div>
    </fieldset>
  </form>
</template>
