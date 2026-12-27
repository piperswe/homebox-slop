<script setup lang="ts">
  import { formatCableAmount } from "~/lib/cable-money";
  import type { CableBatch, CableBatchPlan, CablesProfile, EntityOut, CableUnit } from "~/lib/api/types/data-contracts";
  import type { templates } from "~/lib/cable-profile";
  import { cableUUID, newProfile } from "~/lib/cable-profile";
  const props = defineProps<{ item: EntityOut; profile?: CablesProfile; template: keyof typeof templates }>();
  const emit = defineEmits<{ converted: [] }>();
  const api = useUserApi();
  const split = ref(props.item.quantity > 1);
  const count = ref(Math.max(2, props.item.quantity));
  const keep = ref(0);
  const units = ref<CableUnit[]>([]);
  const photos = computed(() => props.item.attachments?.filter(a => a.type === "photo") ?? []);
  const assignments = ref<Record<string, number>>({});
  const watts = ref<number | "">("");
  const citation = ref("");
  const busy = ref(false);
  const message = ref("");
  const pending = ref<{ request: CableBatch; plan: CableBatchPlan }>();
  const completed = ref<CableBatchPlan>();
  watch([split, count, () => props.template], () => {
    units.value = [];
    keep.value = 0;
    assignments.value = {};
    pending.value = undefined;
  });
  function prepare() {
    if (!Number.isInteger(count.value) || count.value < 1 || count.value > 500) return;
    units.value = Array.from({ length: count.value }, () => ({
      name: props.item.name,
      serial: "",
      colors: "",
      photos: [],
    }));
    message.value = "";
  }
  function request(): CableBatch {
    const profile = props.profile ?? newProfile(props.template);
    const rows = units.value.map((row, i) => ({
      ...row,
      lengthMm: row.lengthMm || null,
      photos: photos.value.filter(photo => assignments.value[photo.id] === i).map(photo => photo.id),
    }));
    return {
      requestKey: cableUUID(),
      profile,
      units: rows,
      physicalCount: count.value,
      split: split.value,
      keep: keep.value,
      citation: citation.value,
      claims:
        watts.value === ""
          ? []
          : [
              {
                source: "manufacturer",
                property: "power.rating",
                numberValue: Math.round(watts.value * 1000),
                unit: "mW",
                notes: "",
                members: [],
                status: "supported",
                outcome: "not_attempted",
              },
            ],
    };
  }
  async function submit() {
    if (busy.value) return;
    if (!units.value.length) {
      prepare();
      return;
    }
    busy.value = true;
    message.value = "";
    const preview = pending.value;
    const body = preview?.request ?? request();
    try {
      const result = await api.items.batchCables(props.item.id, { ...body, confirm: preview?.plan });
      if (result.error) {
        message.value =
          result.status === 409
            ? "Inventory changed. Review the batch again."
            : "Batch unavailable. Check the unit count, fields and collection permissions.";
        return;
      }
      if (!preview) {
        pending.value = { request: body, plan: result.data };
        return;
      }
      completed.value = result.data;
      if (body.split) emit("converted");
    } finally {
      busy.value = false;
    }
  }
</script>
<template>
  <details class="my-3 rounded border p-3">
    <summary>Batch creation and lot conversion</summary>
    <div v-if="completed" role="status">
      <p>Saved {{ completed.rows.length }} individual cables.</p>
      <NuxtLink v-for="(row, i) in completed.rows" :key="row.id" class="block underline" :to="'/item/' + row.id"
        >{{ units[i]?.name }} · {{ row.asset || row.id }}</NuxtLink
      >
    </div>
    <form v-else class="space-y-3" @submit.prevent="submit">
      <fieldset :disabled="busy || !!pending" class="space-y-2">
        <label v-if="!profile && item.quantity === 1"
          ><input v-model="split" type="checkbox" /> Split this pair or kit into physical units</label
        >
        <p>
          {{
            split
              ? "The designated unit keeps the original ID, receipts and unassigned photos. Values are divided equally using the collection currency precision."
              : "Create additional units in this location without copying prices, serials, photos, test history or connections."
          }}
        </p>
        <p>Common specification · {{ profile?.kind ?? template }}. Per-unit lengths are measured in millimetres.</p>
        <label
          >Physical unit count<input
            v-model.number="count"
            type="number"
            :min="split ? 2 : 1"
            max="500"
            required
            :readonly="item.quantity > 1"
        /></label>
        <fieldset v-for="(row, i) in units" :key="i" class="grid gap-2 rounded border p-2 sm:grid-cols-2">
          <legend>Unit {{ i + 1 }}</legend>
          <label v-if="split"
            ><input v-model="keep" type="radio" :value="i" /> Keep original asset on unit {{ i + 1 }}</label
          >
          <label>Unit name<input v-model.trim="row.name" required maxlength="255" /></label>
          <label
            >Serial<input v-model.trim="row.serial" :placeholder="split && i === keep ? item.serialNumber : ''"
          /></label>
          <label>Colors<input v-model="row.colors" :placeholder="profile?.colors" /></label>
          <label
            >Measured length (mm)<input
              v-model.number="row.lengthMm"
              type="number"
              min="1"
              :placeholder="String(profile?.lengthMm ?? '')"
          /></label>
        </fieldset>
        <template v-if="units.length">
          <template v-if="split">
            <label v-for="photo in photos" :key="photo.id"
              >{{ photo.title || photo.path
              }}<select v-model="assignments[photo.id]">
                <option :value="undefined">Keep with original</option>
                <option v-for="(row, i) in units" :key="i" :value="i">Unit {{ i + 1 }} · {{ row.name }}</option>
              </select></label
            >
          </template>
          <label
            >Common manufacturer power rating (W)<input v-model.number="watts" type="number" min="0.001" step="0.001"
          /></label>
          <label v-if="watts !== ''">Manufacturer source<input v-model.trim="citation" required /></label>
        </template>
      </fieldset>
      <div v-if="pending" role="status">
        <p>Preview · {{ pending.plan.currency }} · no changes saved yet</p>
        <p v-for="(row, i) in pending.plan.rows" :key="row.id">
          Unit {{ i + 1 }} · {{ row.id === item.id ? "Original asset" : "New item" }} {{ row.asset || "" }} · purchase
          {{ formatCableAmount(row.amount.purchase, pending.plan.decimals) }} · market
          {{ row.amount.market == null ? "unknown" : formatCableAmount(row.amount.market, pending.plan.decimals) }} ·
          sold
          {{ formatCableAmount(row.amount.sold, pending.plan.decimals) }}
        </p>
        <button type="button" :disabled="busy" @click="pending = undefined">Edit units</button>
      </div>
      <p role="alert">{{ message }}</p>
      <button type="submit" :disabled="busy">
        {{ pending ? "Confirm batch" : units.length ? "Preview batch" : "Prepare units" }}
      </button>
    </form>
  </details>
</template>
