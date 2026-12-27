<script setup lang="ts">
  import { formatCableAmount } from "~/lib/cable-money";
  import { cableUUID } from "~/lib/cable-profile";
  import type { CableStock, CableCut, CablesCutPlan } from "~/lib/api/types/data-contracts";
  const props = defineProps<{ itemId: string; revision: number }>();
  const emit = defineEmits<{ changed: [] }>();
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
  onMounted(async () => {
    const result = await api.items.wireStock(props.itemId);
    if (result.error) error.value = "Could not load stock.";
    else stock.value = result.data;
  });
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
    if (!stock.value || busy.value) return;
    const preview = pending.value;
    const input = preview?.input ?? {
      ...lead,
      shareBps: reverse.value || share.value === "" ? null : Math.round(share.value * 100),
      expectedRevision: Math.max(props.revision, stock.value.revision),
      leadId: reverse.value ? stock.value.movements[0]!.leadId! : cableUUID(),
      reverseId: reverse.value ? stock.value.movements[0]!.id : null,
      requestKey: cableUUID(),
    };
    busy.value = true;
    error.value = "";
    try {
      const result = await api.items.cutWire(props.itemId, { ...input, confirm: preview?.plan });
      if (result.error) {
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
    if (!stock.value || busy.value) return;
    const payload = {
      restock: restock.value,
      remainingMm: remaining.value === "" ? null : remaining.value,
      source: source.value.trim(),
      expectedRevision: Math.max(props.revision, stock.value.revision),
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
        error.value = result.status === 409 ? "Stock changed. Reload before recording." : "Could not record stock.";
        return;
      }
      emit("changed");
    } finally {
      busy.value = false;
    }
  }
</script>
<template>
  <p role="status">{{ error }}</p>
  <form v-if="stock" @submit.prevent="measure">
    <p>
      Remaining · {{ stock.movements[0]?.remainingMm == null ? "Unknown" : stock.movements[0].remainingMm + " mm" }}
    </p>
    <details>
      <summary>Measure wire stock</summary>
      <label
        >Remaining millimetres<input v-model.number="remaining" type="number" min="0" placeholder="Unknown"
      /></label>
      <label>Measurement source<input v-model="source" required maxlength="255" /></label>
      <label v-if="!restock && stock.movements.length && !['cut', 'reversal'].includes(stock.movements[0]!.operation)"
        ><input v-model="correction" type="checkbox" /> Correct latest measurement</label
      >
      <label v-if="!correction && stock.movements[0]?.remainingMm != null"
        ><input v-model="restock" type="checkbox" /> Record increased balance as restock</label
      >
      <button type="submit" :disabled="busy">Record measurement</button>
      <p v-for="m in stock.movements" :key="m.id">
        {{ m.occurredAt }} · {{ m.operation }} · {{ m.remainingMm ?? "Unknown" }} · {{ m.snapshot }}
        <NuxtLink v-if="m.leadId" :to="'/item/' + m.leadId" class="underline">Open cut lead</NuxtLink>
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
    <summary>Cut wire</summary>
    <form @submit.prevent="cut">
      <fieldset :disabled="busy" class="flex flex-col gap-2">
        <label v-if="stock.movements[0]?.operation === 'cut' && stock.movements[0]?.leadId">
          <input v-model="reverse" type="checkbox" /> Reverse the latest cut recorded in error
        </label>
        <p v-if="reverse">
          Only reverse a cut that never happened. The lead will be archived and its value and recorded length, including
          waste, returned to the spool.
        </p>
        <template v-else>
          <label>Lead name<input v-model.trim="lead.name" required maxlength="255" /></label>
          <label>Cut length (mm)<input v-model.number="lead.lengthMm" type="number" min="1" required /></label>
          <label
            >Share of spool value assigned to lead (%)
            <input
              v-model.number="share"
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
          <label>Trimming waste (mm)<input v-model.number="lead.wasteMm" type="number" min="0" required /></label>
        </template>
        <label
          >{{ reverse ? "Reason for reversal" : "Cut measurement source"
          }}<input v-model.trim="lead.source" required maxlength="255"
        /></label>
        <div v-if="pending" role="status">
          <p>
            {{ reverse ? "After reversal" : "After cut" }} ·
            {{
              pending.plan.remainingMm == null ? "Remaining length unknown" : pending.plan.remainingMm + " mm remaining"
            }}
          </p>
          <p v-if="!reverse">
            The new bare lead includes the cost of trimming waste. Amounts in {{ pending.plan.currency }}.
          </p>
          <p>
            Purchase · lead {{ formatCableAmount(pending.plan.output.purchase, pending.plan.decimals) }} · spool
            {{ formatCableAmount(pending.plan.spool.purchase, pending.plan.decimals) }}
          </p>
          <p v-if="pending.plan.output.market != null && pending.plan.spool.market != null">
            Market value · lead {{ formatCableAmount(pending.plan.output.market, pending.plan.decimals) }} · spool
            {{ formatCableAmount(pending.plan.spool.market, pending.plan.decimals) }}
          </p>
          <button type="button" @click="pending = undefined">Cancel preview</button>
        </div>
        <button type="submit">
          {{ reverse ? (pending ? "Confirm reversal" : "Preview reversal") : pending ? "Confirm cut" : "Preview cut" }}
        </button>
      </fieldset>
    </form>
  </details>
</template>
