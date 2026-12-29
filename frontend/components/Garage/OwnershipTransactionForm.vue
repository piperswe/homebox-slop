<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { decimalAmount, minorUnits } from "~/lib/garage-service";
  import {
    GarageDispositionKind,
    GarageDispositionPrecision,
    type DispositionInput,
    type GarageSaleChecklist,
    type OwnershipReport,
    type OwnershipValuation,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    report: OwnershipReport;
    itemId: string;
    kind: "valuation" | "disposition";
    valuation?: OwnershipValuation;
  }>();
  const emit = defineEmits<{ close: []; saved: [] }>();
  const { t, locale } = useI18n();
  const api = useUserApi();
  const confirmGarageSale = useConfirmGarageSale();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const gid = props.report.groupId;
  const id = props.itemId;
  const current = () =>
    owner === session.value &&
    gid === tenant.value &&
    !readOnly.value &&
    gid === props.report.groupId &&
    id === props.itemId &&
    !controller.signal.aborted;
  const version = props.report.itemUpdatedAt;
  const existing = props.report.disposition;
  const isDisposition = props.kind === "disposition";
  const dispositionKind = ref(existing?.kind ?? GarageDispositionKind.DispositionSale);
  const precision = ref(existing?.precision ?? GarageDispositionPrecision.DispositionDay);
  // Without a recorded disposition the report repeats the item's own sale notes,
  // which belong to the item and are edited there.
  const initialNotes = (props.report.dispositionRecorded && existing?.notes) || "";
  const notes = ref(initialNotes);
  const confirmClear = ref(false);
  const clearKey = crypto.randomUUID();
  const dispositionDate = ref(String(existing ? (existing.date ?? "") : props.report.today));
  const initialPrice = isDisposition ? props.report.recordedSalePrice : props.valuation?.price;
  const date = ref(String(props.valuation?.date || props.report.today));
  const initialAmount = decimalAmount(
    initialPrice?.amountMinor,
    initialPrice?.currencyExponent ?? props.report.currencyExponent
  );
  const amount = ref(initialAmount);
  // A negative or enormous price cannot be part of a sale, so it is replaced or removed.
  const unusableAmount = isDisposition && props.report.recordedSalePriceInvalid;
  const source = ref(props.valuation?.source ?? "");
  const reviewSale = ref(false);
  const busy = ref(false);
  const error = ref("");
  const checklist = ref<GarageSaleChecklist>();
  const checklistLoading = ref(false);
  const checklistError = ref("");
  type SaveResult = { error: boolean; status: number };
  const retryConfirmed = shallowRef<() => Promise<SaveResult>>();
  const requestKey = crypto.randomUUID();
  const controller = new AbortController();
  const exponent = props.valuation?.price.currencyExponent ?? props.report.currencyExponent;

  async function loadChecklist() {
    if (!isDisposition || !current() || checklistLoading.value) return;
    checklistLoading.value = true;
    checklistError.value = "";
    try {
      const result = await garageRequest(api.garage.saleChecklist(gid, id, controller.signal), controller.signal);
      if (!result || !current()) return;
      if (result.error) checklistError.value = t("ownership.load_error");
      else if (String(result.data.updatedAt) !== String(version)) checklistError.value = t("ownership.reload");
      else checklist.value = result.data;
    } catch {
      if (current()) checklistError.value = t("ownership.load_error");
    } finally {
      checklistLoading.value = false;
    }
  }

  onMounted(loadChecklist);
  onBeforeUnmount(() => controller.abort());

  async function reviewedWrite<Response extends SaveResult & { data: unknown }>(
    day: string,
    write: (
      parts?: Extract<Awaited<ReturnType<typeof confirmGarageSale>>, { status: "confirmed" }>["parts"]
    ) => Promise<Response>
  ) {
    const preliminary = await write();
    if (!current()) return;
    const review = await confirmGarageSale(id, day, preliminary, current, controller.signal);
    if (review.status === "unneeded") return preliminary;
    if (review.status === "unavailable") error.value = t("ownership.load_error");
    if (review.status !== "confirmed" || !current()) return;
    retryConfirmed.value = () => write(review.parts);
    return await retryConfirmed.value();
  }

  async function save() {
    if (busy.value || !current() || !version || (isDisposition && (!checklist.value || !reviewSale.value))) return;
    busy.value = true;
    error.value = "";
    try {
      // An untouched amount stays as stored, even one this form can only round.
      const keepAmount = isDisposition && !unusableAmount && amount.value === initialAmount;
      const amountMinor = keepAmount ? null : minorUnits(amount.value, exponent, locale.value);
      let result: SaveResult | undefined;
      if (retryConfirmed.value) {
        result = await retryConfirmed.value();
      } else if (props.kind === "valuation") {
        if (amountMinor == null) throw new Error(t("ownership.save_error"));
        result = await api.garage.saveValuation(
          gid,
          id,
          props.valuation?.id ?? undefined,
          {
            date: date.value,
            amountMinor,
            source: source.value,
            expectedRevision: props.valuation?.revision ?? 0,
            requestKey,
          },
          controller.signal
        );
      } else if (
        dispositionKind.value === GarageDispositionKind.DispositionSale &&
        precision.value === GarageDispositionPrecision.DispositionDay &&
        notes.value === initialNotes &&
        (!existing || props.report.saleDate)
      ) {
        // A sale on a known day is a fact of the item, so it stays editable
        // there while Garage is off.
        if (!keepAmount && amount.value.trim() && amountMinor == null) throw new Error(t("ownership.save_error"));
        const input = {
          date: dispositionDate.value,
          amountMinor,
          keepAmount,
          expectedUpdatedAt: String(version),
          reviewSale: reviewSale.value,
          requestKey,
        };
        result = await reviewedWrite(input.date, parts =>
          api.garage.saveOwnershipTransaction(gid, id, "sale", { ...input, ...parts }, controller.signal)
        );
      } else {
        if (!keepAmount && amount.value.trim() && amountMinor == null) throw new Error(t("ownership.save_error"));
        const input: DispositionInput = {
          kind: dispositionKind.value,
          precision: precision.value,
          date: precision.value === GarageDispositionPrecision.DispositionUndated ? "" : dispositionDate.value,
          notes: notes.value,
          amountMinor,
          keepAmount,
          expectedUpdatedAt: String(version),
          reviewDisposition: reviewSale.value,
          requestKey,
        };
        result =
          precision.value === GarageDispositionPrecision.DispositionDay
            ? await reviewedWrite(dispositionDate.value, parts =>
                api.garage.saveDisposition(gid, id, { ...input, ...parts }, controller.signal)
              )
            : await api.garage.saveDisposition(gid, id, input, controller.signal);
      }
      if (!current() || !result) return;
      if (result.status < 500) retryConfirmed.value = undefined;
      if (result.error) error.value = result.status === 409 ? t("ownership.reload") : t("ownership.save_error");
      else emit("saved");
    } catch {
      if (!controller.signal.aborted) error.value = t("ownership.save_error");
    } finally {
      busy.value = false;
    }
  }

  async function clearDisposition() {
    if (busy.value || !current() || !version || !confirmClear.value) return;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.garage.clearDisposition(
        gid,
        id,
        {
          expectedUpdatedAt: String(version),
          requestKey: clearKey,
          confirmGarageResume: true,
        },
        controller.signal
      );
      if (!current() || controller.signal.aborted) return;
      if (result.error) error.value = result.status === 409 ? t("ownership.reload") : t("ownership.save_error");
      else emit("saved");
    } catch {
      if (!controller.signal.aborted) error.value = t("ownership.save_error");
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <form class="space-y-4 rounded-lg border p-4" @submit.prevent="save">
    <h3 class="font-semibold">
      {{ t(isDisposition && existing ? "ownership.disposition.edit" : `ownership.record_${kind}`) }}
    </h3>
    <fieldset :disabled="busy || !!retryConfirmed" class="grid gap-3 sm:grid-cols-2">
      <template v-if="isDisposition">
        <label class="grid gap-1 text-sm">
          {{ t("ownership.disposition.type") }}
          <FormSelect
            v-model="dispositionKind"
            :options="
              Object.values(GarageDispositionKind).map(kindOption => ({
                value: kindOption,
                label: t(`ownership.disposition.kinds.${kindOption}`),
              }))
            "
          />
        </label>
        <label class="grid gap-1 text-sm">
          {{ t("ownership.disposition.precision") }}
          <FormSelect
            v-model="precision"
            :options="
              Object.values(GarageDispositionPrecision).map(dateOption => ({
                value: dateOption,
                label: t(`ownership.disposition.dates.${dateOption}`),
              }))
            "
            @change="dispositionDate = precision === GarageDispositionPrecision.DispositionDay ? report.today : ''"
          />
        </label>
        <label v-if="precision !== GarageDispositionPrecision.DispositionUndated" class="grid gap-1 text-sm">
          {{ t("ownership.date") }}
          <Input
            v-if="precision === GarageDispositionPrecision.DispositionDay"
            v-model="dispositionDate"
            type="date"
            :max="report.today"
            required
          />
          <Input
            v-else
            v-model="dispositionDate"
            :placeholder="precision === GarageDispositionPrecision.DispositionMonth ? 'YYYY-MM' : 'YYYY'"
            :pattern="precision === GarageDispositionPrecision.DispositionMonth ? '[0-9]{4}-[0-9]{2}' : '[0-9]{4}'"
            required
          />
        </label>
        <label class="grid gap-1 text-sm sm:col-span-2">
          {{ t("ownership.disposition.notes") }}
          <textarea v-model="notes" maxlength="1000" rows="3" class="form-field" />
        </label>
      </template>
      <label v-else class="grid gap-1 text-sm"
        >{{ t("ownership.date") }}<Input v-model="date" type="date" :max="report.today" required
      /></label>
      <label class="grid gap-1 text-sm"
        >{{
          t(isDisposition ? "ownership.disposition.proceeds_input" : "ownership.price", {
            currency: report.currency.toUpperCase(),
          })
        }}
        <Input
          v-model="amount"
          inputmode="decimal"
          :required="kind === 'valuation'"
          :placeholder="kind === 'valuation' ? '' : t('ownership.missing_amount')"
          :aria-describedby="unusableAmount ? 'unusable-amount' : undefined"
        />
        <span v-if="unusableAmount" id="unusable-amount" class="text-destructive">{{
          t("ownership.disposition.unusable_amount")
        }}</span>
      </label>
      <label v-if="kind === 'valuation'" class="grid gap-1 text-sm sm:col-span-2"
        >{{ t("ownership.valuation_source") }}
        <Input v-model="source" maxlength="255" required />
      </label>
      <template v-if="isDisposition">
        <p v-if="checklistLoading" role="status" class="text-sm sm:col-span-2">
          {{ t("ownership.loading") }}
        </p>
        <p v-if="checklistError" role="alert" class="text-sm text-destructive sm:col-span-2">
          {{ checklistError }}
          <Button type="button" variant="ghost" size="sm" @click="loadChecklist">{{
            t("components.overview.retry")
          }}</Button>
        </p>
        <div v-if="checklist" class="space-y-2 rounded border p-3 sm:col-span-2">
          <h4 class="font-medium">
            {{ t("ownership.disposition.checklist") }}
          </h4>
          <ul class="list-disc ps-5 text-sm">
            <li>
              {{
                t("ownership.pending_maintenance", {
                  count: checklist.pendingMaintenance,
                })
              }}
            </li>
            <li>
              {{ t("ownership.open_issues", { count: checklist.openIssues }) }}
            </li>
            <li>
              {{
                t("ownership.retained_parts", {
                  count: checklist.retainedParts,
                })
              }}
            </li>
          </ul>
          <p class="text-sm text-muted-foreground">
            {{ t("ownership.disposition.notice") }}
          </p>
          <label class="flex items-center gap-2 text-sm"
            ><Checkbox v-model="reviewSale" name="review-sale" required />
            {{ t("ownership.disposition.review") }}</label
          >
        </div>
      </template>
      <label v-if="isDisposition && existing" class="flex items-center gap-2 text-sm sm:col-span-2">
        <Checkbox v-model="confirmClear" />
        {{
          t(report.dispositionRecorded ? "ownership.disposition.confirm_clear" : "ownership.disposition.confirm_undo")
        }}
      </label>
    </fieldset>
    <p v-if="error" role="alert" class="text-sm text-destructive">
      {{ error }}
    </p>
    <div class="flex flex-wrap gap-2">
      <Button type="submit" :disabled="busy || (isDisposition && (!checklist || !reviewSale))">{{
        t("global.save")
      }}</Button>
      <Button
        v-if="isDisposition && existing"
        type="button"
        variant="outline"
        :disabled="busy || !!retryConfirmed || !confirmClear"
        @click="clearDisposition"
      >
        {{ t(report.dispositionRecorded ? "ownership.disposition.clear" : "ownership.disposition.undo") }}
      </Button>
      <Button type="button" variant="outline" :disabled="busy" @click="emit('close')">{{ t("global.cancel") }}</Button>
    </div>
  </form>
</template>
