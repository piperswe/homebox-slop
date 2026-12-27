<script setup lang="ts">
  import { cableUUID } from "~/lib/cable-profile";
  import type { CableStock } from "~/lib/api/types/data-contracts";
  const props = defineProps<{ itemId: string; revision: number }>();
  const emit = defineEmits<{ changed: [] }>();
  const api = useUserApi();
  const stock = ref<CableStock>();
  const remaining = ref<number | "">("");
  const source = ref("");
  const correction = ref(false);
  const busy = ref(false);
  const error = ref("");
  let key = "",
    last = "";
  onMounted(async () => {
    const result = await api.items.wireStock(props.itemId);
    if (result.error) error.value = "Could not load stock.";
    else stock.value = result.data;
  });
  async function measure() {
    if (!stock.value || busy.value) return;
    const payload = {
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
      <label v-if="stock.movements.length"
        ><input v-model="correction" type="checkbox" /> Correct latest measurement</label
      >
      <button type="submit" :disabled="busy">Record measurement</button>
      <p v-for="m in stock.movements" :key="m.id">
        {{ m.occurredAt }} · {{ m.operation }} · {{ m.remainingMm ?? "Unknown" }} · {{ m.snapshot }}
      </p>
    </details>
  </form>
</template>
