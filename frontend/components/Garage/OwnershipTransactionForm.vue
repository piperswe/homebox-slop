<script setup lang="ts">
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
    kind: "purchase" | "sale" | "valuation" | "disposition";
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
  const needsReview = isDisposition || props.kind === "sale";
  const dispositionKind = ref(existing?.kind ?? GarageDispositionKind.DispositionSale);
  const precision = ref(existing?.precision ?? GarageDispositionPrecision.DispositionUndated);
  const notes = ref(existing?.notes ?? "");
  const confirmClear = ref(false);
  const clearKey = crypto.randomUUID();
  const dispositionDate = ref(String(existing?.date ?? ""));
  const initialPrice = isDisposition
    ? existing?.proceeds
    : props.kind === "purchase"
      ? props.report.purchase
      : props.kind === "sale"
        ? props.report.sale
        : props.valuation?.price;
  const date = ref(
    String(
      (props.kind === "purchase"
        ? props.report.purchaseDate
        : props.kind === "sale"
          ? props.report.saleDate
          : props.valuation?.date) || props.report.today
    )
  );
  const amount = ref(
    decimalAmount(initialPrice?.amountMinor, initialPrice?.currencyExponent ?? props.report.currencyExponent)
  );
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
    if (!needsReview || !current() || checklistLoading.value) return;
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
    if (busy.value || !current() || !version || (needsReview && (!checklist.value || !reviewSale.value))) return;
    busy.value = true;
    error.value = "";
    try {
      const amountMinor = minorUnits(amount.value, exponent, locale.value);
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
      } else if (props.kind === "disposition") {
        if (amount.value.trim() && amountMinor == null) throw new Error(t("ownership.save_error"));
        const input: DispositionInput = {
          kind: dispositionKind.value,
          precision: precision.value,
          date: precision.value === GarageDispositionPrecision.DispositionUndated ? "" : dispositionDate.value,
          notes: notes.value,
          amountMinor,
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
      } else {
        const kind = props.kind;
        const input = {
          date: date.value,
          amountMinor,
          expectedUpdatedAt: version,
          reviewSale: reviewSale.value,
          requestKey,
        };
        result =
          kind === "sale"
            ? await reviewedWrite(input.date, parts =>
                api.garage.saveOwnershipTransaction(gid, id, kind, { ...input, ...parts }, controller.signal)
              )
            : await api.garage.saveOwnershipTransaction(gid, id, kind, input, controller.signal);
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
    <h3 class="font-semibold">{{ t(`ownership.record_${kind}`) }}</h3>
    <fieldset :disabled="busy || !!retryConfirmed" class="grid gap-3 sm:grid-cols-2">
      <template v-if="isDisposition">
        <label class="grid gap-1 text-sm">
          {{ t("ownership.disposition.type") }}
          <select v-model="dispositionKind" class="rounded-md border bg-background px-3 py-2">
            <option v-for="kindOption in Object.values(GarageDispositionKind)" :key="kindOption" :value="kindOption">
              {{ t(`ownership.disposition.kinds.${kindOption}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm">
          {{ t("ownership.disposition.precision") }}
          <select v-model="precision" class="rounded-md border bg-background px-3 py-2" @change="dispositionDate = ''">
            <option
              v-for="dateOption in Object.values(GarageDispositionPrecision)"
              :key="dateOption"
              :value="dateOption"
            >
              {{ t(`ownership.disposition.dates.${dateOption}`) }}
            </option>
          </select>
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
          <textarea v-model="notes" maxlength="1000" rows="3" class="rounded-md border bg-background px-3 py-2" />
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
        />
      </label>
      <label v-if="kind === 'valuation'" class="grid gap-1 text-sm sm:col-span-2"
        >{{ t("ownership.valuation_source") }}
        <Input v-model="source" maxlength="255" required />
      </label>
      <template v-if="needsReview">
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
            {{ t(isDisposition ? "ownership.disposition.checklist" : "ownership.sale_checklist") }}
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
            {{ t(isDisposition ? "ownership.disposition.notice" : "ownership.sale_notice") }}
          </p>
          <label class="flex items-center gap-2 text-sm"
            ><input v-model="reviewSale" type="checkbox" required />
            {{ t(isDisposition ? "ownership.disposition.review" : "ownership.review_sale") }}</label
          >
        </div>
      </template>
      <label v-if="isDisposition && existing" class="flex items-center gap-2 text-sm sm:col-span-2">
        <input v-model="confirmClear" type="checkbox" />
        {{ t("ownership.disposition.confirm_clear") }}
      </label>
    </fieldset>
    <p v-if="error" role="alert" class="text-sm text-destructive">
      {{ error }}
    </p>
    <div class="flex flex-wrap gap-2">
      <Button type="submit" :disabled="busy || (needsReview && (!checklist || !reviewSale))">{{
        t("global.save")
      }}</Button>
      <Button
        v-if="isDisposition && existing"
        type="button"
        variant="outline"
        :disabled="busy || !!retryConfirmed || !confirmClear"
        @click="clearDisposition"
      >
        {{ t("ownership.disposition.clear") }}
      </Button>
      <Button type="button" variant="outline" :disabled="busy" @click="emit('close')">{{ t("global.cancel") }}</Button>
    </div>
  </form>
</template>
