<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { decimalAmount, minorUnits } from "~/lib/garage-service";
  import type { GarageSaleChecklist, OwnershipReport, OwnershipValuation } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    report: OwnershipReport;
    itemId: string;
    kind: "purchase" | "sale" | "valuation";
    valuation?: OwnershipValuation;
  }>();
  const emit = defineEmits<{ close: []; saved: [] }>();
  const { t } = useI18n();
  const api = useUserApi();
  const confirmGarageSale = useConfirmGarageSale();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const gid = props.report.groupId;
  const id = props.itemId;
  const current = () => owner === session.value && gid === tenant.value && !readOnly.value;
  const version = props.report.itemUpdatedAt;
  const initialPrice =
    props.kind === "purchase"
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
  const requestKey = crypto.randomUUID();
  const controller = new AbortController();
  const exponent = props.valuation?.price.currencyExponent ?? props.report.currencyExponent;

  onMounted(async () => {
    if (props.kind !== "sale") return;
    const result = await garageRequest(api.garage.saleChecklist(gid, id, controller.signal), controller.signal);
    if (!result || !current()) return;
    if (result.error) error.value = t("ownership.load_error");
    else checklist.value = result.data;
  });
  onBeforeUnmount(() => controller.abort());

  async function save() {
    if (busy.value || !current() || !version || (props.kind === "sale" && (!checklist.value || !reviewSale.value)))
      return;
    busy.value = true;
    error.value = "";
    try {
      const amountMinor = minorUnits(amount.value, exponent);
      let result: { error: boolean; status: number };
      if (props.kind === "valuation") {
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
      } else {
        const kind = props.kind;
        const input = {
          date: date.value,
          amountMinor,
          expectedUpdatedAt: checklist.value ? String(checklist.value.updatedAt) : version,
          reviewSale: reviewSale.value,
          requestKey,
        };
        const transaction = await api.garage.saveOwnershipTransaction(gid, id, kind, input, controller.signal);
        result = transaction;
        if (kind === "sale" && current() && !controller.signal.aborted) {
          const parts = await confirmGarageSale(id, input.date, transaction);
          if (parts && current() && !controller.signal.aborted) {
            result = await api.garage.saveOwnershipTransaction(
              gid,
              id,
              kind,
              { ...input, ...parts },
              controller.signal
            );
          }
        }
      }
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
    <fieldset :disabled="busy" class="grid gap-3 sm:grid-cols-2">
      <label class="grid gap-1 text-sm"
        >{{ t("ownership.date") }}<Input v-model="date" type="date" :max="report.today" required
      /></label>
      <label class="grid gap-1 text-sm"
        >{{ t("ownership.price", { currency: report.currency.toUpperCase() }) }}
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
      <template v-if="kind === 'sale'">
        <p v-if="!checklist && !error" role="status" class="text-sm sm:col-span-2">
          {{ t("ownership.loading") }}
        </p>
        <div v-if="checklist" class="space-y-2 rounded border p-3 sm:col-span-2">
          <h4 class="font-medium">{{ t("ownership.sale_checklist") }}</h4>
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
            {{ t("ownership.sale_notice") }}
          </p>
          <label class="flex items-center gap-2 text-sm"
            ><input v-model="reviewSale" type="checkbox" required /> {{ t("ownership.review_sale") }}</label
          >
        </div>
      </template>
    </fieldset>
    <p v-if="error" role="alert" class="text-sm text-destructive">
      {{ error }}
    </p>
    <div class="flex flex-wrap gap-2">
      <Button type="submit" :disabled="busy || (kind === 'sale' && !reviewSale)">{{ t("global.save") }}</Button>
      <Button type="button" variant="outline" @click="emit('close')">{{ t("global.cancel") }}</Button>
    </div>
  </form>
</template>
