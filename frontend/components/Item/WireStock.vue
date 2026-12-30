<script setup lang="ts">
  import { Checkbox } from "~/components/ui/checkbox";
  import { Button } from "~/components/ui/button";
  import { cableUUID } from "~/lib/cable-profile";
  import type { CableStock, CableCut, CablesCutPlan } from "~/lib/api/types/data-contracts";
  const { length, optionLabel } = useCableDisplay();
  const props = defineProps<{ itemId: string; revision: number; readonly?: boolean }>();
  const emit = defineEmits<{ changed: []; observed: [revision: number] }>();
  const api = useUserApi();
  const stock = ref<CableStock>();
  const remaining = ref<number | "">("");
  const source = ref("");
  const correction = ref(false);
  const restock = ref(false);
  const share = ref<number | "">("");
  const reverse = ref(false);
  const busy = ref(false);
  const error = ref("");
  let key = "",
    last = "";
  const loading = ref(false);
  const review = ref(false);
  const failed = ref(false);
  let generation = 0;
  async function refresh() {
    const seq = ++generation;
    loading.value = true;
    const result = await api.items.wireStock(props.itemId);
    if (seq !== generation) return;
    loading.value = false;
    failed.value = result.error || result.data.revision < props.revision;
    if (result.error || result.data.revision < props.revision) {
      error.value = "Could not load stock.";
      return;
    }
    if (result.data.revision > props.revision || (stock.value && stock.value.revision !== result.data.revision)) {
      review.value = true;
      reverse.value = correction.value = restock.value = false;
      pending.value = undefined;
    }
    stock.value = result.data;
    if (result.data.revision > props.revision) emit("observed", result.data.revision);
    error.value = "";
  }
  watch(
    () => props.revision,
    revision => {
      if (stock.value?.revision !== revision) void refresh();
    },
    { immediate: true }
  );
  const blocked = computed(
    () => props.readonly || failed.value || loading.value || review.value || stock.value?.revision !== props.revision
  );
  const lead = reactive({ name: "", lengthMm: 1, wasteMm: 0, source: "" });
  const pending = ref<{ input: CableCut; plan: CablesCutPlan }>();
  watch(
    [lead, share, reverse, () => props.revision],
    () => {
      pending.value = undefined;
    },
    { deep: true }
  );
  async function cut() {
    if (blocked.value || !stock.value || busy.value) return;
    const preview = pending.value;
    const input = preview?.input ?? {
      ...lead,
      shareBps: reverse.value || share.value === "" ? null : Math.round(share.value * 100),
      expectedRevision: stock.value.revision,
      leadId: reverse.value ? stock.value.movements[0]!.leadId! : cableUUID(),
      reverseId: reverse.value ? stock.value.movements[0]!.id : null,
      requestKey: cableUUID(),
    };
    busy.value = true;
    error.value = "";
    try {
      const result = await api.items.cutWire(props.itemId, { ...input, confirm: preview?.plan });
      if (result.error) {
        if (result.status === 409) {
          pending.value = undefined;
          await refresh();
          if (review.value || failed.value) return;
        }
        error.value =
          result.status === 409
            ? "Stock changed. Reload before cutting."
            : "Could not cut wire. Check the balance and lengths.";
        return;
      }
      if (preview) emit("changed");
      else pending.value = { input, plan: result.data };
    } finally {
      busy.value = false;
    }
  }
  async function measure() {
    if (blocked.value || !stock.value || busy.value) return;
    const payload = {
      restock: restock.value,
      remainingMm: remaining.value === "" ? null : remaining.value,
      source: source.value.trim(),
      expectedRevision: stock.value.revision,
      correctsId: correction.value ? stock.value.movements[0]?.id : null,
    };
    const serialized = JSON.stringify(payload);
    if (last !== serialized) {
      key = cableUUID();
      last = serialized;
    }
    busy.value = true;
    try {
      const result = await api.items.measureWire(props.itemId, { ...payload, requestKey: key });
      if (result.error) {
        if (result.status === 409) {
          pending.value = undefined;
          await refresh();
          if (review.value || failed.value) return;
        }
        error.value = result.status === 409 ? "Stock changed. Reload before recording." : "Could not record stock.";
        return;
      }
      emit("changed");
    } finally {
      busy.value = false;
    }
  }
  function amount(minor: number | null | undefined) {
    const { plan } = pending.value!;
    return fmtMinorMoney(minor, plan.decimals, plan.currency);
  }
  const cableDestination = useCableDestination();
</script>
<template>
  <p role="status">{{ error }}</p>
  <Button
    v-if="!loading && (failed || !stock || stock.revision !== revision)"
    variant="outline"
    type="button"
    @click="refresh"
    >{{ $t("global.retry") }}</Button
  >
  <form v-if="stock" @submit.prevent="measure">
    <p>
      {{ $t("cables.ui.remaining", { length: length(stock.movements[0]?.remainingMm) }) }}
    </p>
    <Button v-if="review" variant="outline" type="button" @click="review = false">{{
      $t("detail_tabs.review_balance")
    }}</Button>
    <details>
      <summary class="cable-disclosure">{{ $t("cables.ui.measure_stock") }}</summary>
      <label class="cable-label"
        >Remaining millimetres<input
          v-model.number="remaining"
          class="cable-field"
          type="number"
          min="0"
          placeholder="Unknown"
      /></label>
      <label class="cable-label"
        >Measurement source<input v-model="source" class="cable-field" required maxlength="255"
      /></label>
      <label
        v-if="!restock && stock.movements.length && !['cut', 'reversal'].includes(stock.movements[0]!.operation)"
        class="cable-label"
        ><Checkbox v-model="correction" /> Correct latest measurement</label
      >
      <label v-if="!correction && stock.movements[0]?.remainingMm != null" class="cable-label"
        ><Checkbox v-model="restock" /> Record increased balance as restock</label
      >
      <Button type="submit" class="mt-2" :disabled="busy || blocked">Record measurement</Button>
      <p v-for="m in stock.movements" :key="m.id">
        {{ fmtDate(m.occurredAt, "human", "datetime") }} · {{ optionLabel(m.operation) }} ·
        {{ length(m.remainingMm) }} · {{ m.snapshot }}
        <NuxtLink v-if="m.leadId" :to="cableDestination(m.leadId)" class="underline">Open cut lead</NuxtLink>
      </p>
    </details>
  </form>
  <details
    v-if="
      stock &&
      stock.movements.length &&
      (stock.movements[0]?.remainingMm !== 0 || stock.movements[0]?.operation === 'cut')
    "
  >
    <summary class="cable-disclosure">{{ $t("cables.ui.cut_wire") }}</summary>
    <form @submit.prevent="cut">
      <fieldset :disabled="busy || blocked" class="flex flex-col gap-2">
        <label v-if="stock.movements[0]?.operation === 'cut' && stock.movements[0]?.leadId" class="cable-label">
          <Checkbox v-model="reverse" /> Reverse the latest cut recorded in error
        </label>
        <p v-if="reverse">
          Only reverse a cut that never happened. The lead will be archived and its value and recorded length, including
          waste, returned to the spool.
        </p>
        <template v-else>
          <label class="cable-label"
            >Lead name<input v-model.trim="lead.name" class="cable-field" required maxlength="255"
          /></label>
          <label class="cable-label"
            >Cut length (mm)<input v-model.number="lead.lengthMm" class="cable-field" type="number" min="1" required
          /></label>
          <label class="cable-label"
            >Share of spool value assigned to lead (%)
            <input
              v-model.number="share"
              class="cable-field"
              type="number"
              min="0"
              max="100"
              step="0.01"
              :required="stock.movements[0]?.remainingMm == null"
              aria-describedby="allocation-help"
          /></label>
          <p id="allocation-help">
            {{
              stock.movements[0]?.remainingMm == null
                ? "Enter a share. Remaining length will stay unknown."
                : "Leave blank to allocate by length including waste."
            }}
          </p>
          <label class="cable-label"
            >Trimming waste (mm)<input v-model.number="lead.wasteMm" class="cable-field" type="number" min="0" required
          /></label>
        </template>
        <label class="cable-label"
          >{{ reverse ? "Reason for reversal" : "Cut measurement source"
          }}<input v-model.trim="lead.source" class="cable-field" required maxlength="255"
        /></label>
        <div v-if="pending" role="status">
          <p>
            {{ reverse ? "After reversal" : "After cut" }} ·
            {{
              pending.plan.remainingMm == null
                ? "Remaining length unknown"
                : length(pending.plan.remainingMm) + " remaining"
            }}
          </p>
          <p v-if="!reverse">The new bare lead includes the cost of trimming waste.</p>
          <p>
            Purchase price · lead
            {{ amount(pending.plan.output.purchaseKnown ? pending.plan.output.purchase : null) }} · spool
            {{ amount(pending.plan.spool.purchaseKnown ? pending.plan.spool.purchase : null) }}
          </p>
          <p v-if="pending.plan.output.market != null || pending.plan.spool.market != null">
            Market value · lead {{ amount(pending.plan.output.market) }} · spool
            {{ amount(pending.plan.spool.market) }}
          </p>
          <p v-if="pending.plan.output.soldKnown || pending.plan.spool.soldKnown">
            Sold for · lead {{ amount(pending.plan.output.soldKnown ? pending.plan.output.sold : null) }} · spool
            {{ amount(pending.plan.spool.soldKnown ? pending.plan.spool.sold : null) }}
          </p>
          <Button
            type="button"
            variant="outline"
            class="h-auto min-h-9 whitespace-normal border-foreground/70"
            @click="pending = undefined"
            >Cancel preview</Button
          >
        </div>
        <Button type="submit">
          {{ reverse ? (pending ? "Confirm reversal" : "Preview reversal") : pending ? "Confirm cut" : "Preview cut" }}
        </Button>
      </fieldset>
    </form>
  </details>
</template>
