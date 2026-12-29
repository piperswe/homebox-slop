<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Button } from "~/components/ui/button";
  import type { CableBatch, CableBatchPlan, CablesProfile, EntityOut, CableUnit } from "~/lib/api/types/data-contracts";
  import type { templates } from "~/lib/cable-profile";
  import { cableUUID, newProfile } from "~/lib/cable-profile";
  const props = defineProps<{ item: EntityOut; profile?: CablesProfile; template: keyof typeof templates }>();
  const emit = defineEmits<{ converted: [rows: { id: string; name: string }[]] }>();
  const api = useUserApi();
  const { optionLabel } = useCableDisplay();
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
  const completed = ref<{ id: string; name: string; suffix: string | number }[]>();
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
      // Named as submitted: the form can have been reset for another template meanwhile.
      const rows = result.data.rows.map((row, i) => {
        const unit = `Unit ${i + 1}`;
        return { id: row.id, name: body.units[i]?.name || unit, suffix: row.asset || unit };
      });
      completed.value = rows;
      if (body.split) emit("converted", rows);
    } finally {
      busy.value = false;
    }
  }
  // Only a split shares out what the original cost. Units added beside it have no price yet.
  function amount(minor: number | null | undefined, known: boolean) {
    const { plan, request } = pending.value!;
    const shared = request.split && known && minor != null;
    return fmtMinorMoney(shared ? minor : null, plan.decimals, plan.currency);
  }
  const cableDestination = useCableDestination();
</script>
<template>
  <details class="my-3 rounded border p-3">
    <summary class="cable-disclosure">{{ $t("cables.ui.batch") }}</summary>
    <div v-if="completed" role="status">
      <p>Saved {{ completed.length }} individual cables.</p>
      <NuxtLink v-for="row in completed" :key="row.id" class="block underline" :to="cableDestination(row.id)"
        >{{ row.name }} · {{ row.suffix }}</NuxtLink
      >
    </div>
    <form v-else class="space-y-3" @submit.prevent="submit">
      <fieldset :disabled="busy || !!pending" class="space-y-2">
        <label v-if="!profile && item.quantity === 1" class="cable-label"
          ><Checkbox v-model="split" /> Split this pair or kit into physical units</label
        >
        <p>
          {{
            split
              ? "The designated unit keeps the original ID, receipts and unassigned photos. Values are divided equally using the collection currency precision."
              : "Create additional units in this location without copying prices, serials, photos, test history or connections."
          }}
        </p>
        <p>
          Common specification · {{ optionLabel(profile?.kind ?? template) }}. Per-unit lengths are measured in
          millimetres.
        </p>
        <label class="cable-label"
          >Physical unit count<input
            v-model.number="count"
            class="cable-field"
            type="number"
            :min="split ? 2 : 1"
            max="500"
            required
            :readonly="item.quantity > 1"
        /></label>
        <fieldset v-for="(row, i) in units" :key="i" class="grid gap-x-4 gap-y-3 rounded-md border p-3 sm:grid-cols-2">
          <legend class="px-1 font-semibold">Unit {{ i + 1 }}</legend>
          <label v-if="split" class="cable-label sm:col-span-full"
            ><input v-model="keep" class="cable-field" type="radio" :value="i" /> Keep original asset on unit
            {{ i + 1 }}</label
          >
          <label class="cable-label"
            >Unit name<input v-model.trim="row.name" class="cable-field" required maxlength="255"
          /></label>
          <label class="cable-label"
            >Serial<input
              v-model.trim="row.serial"
              class="cable-field"
              :placeholder="split && i === keep ? item.serialNumber : ''"
          /></label>
          <label class="cable-label"
            >Colors<input v-model="row.colors" class="cable-field" :placeholder="profile?.colors"
          /></label>
          <label class="cable-label"
            >Measured length (mm)<input
              v-model.number="row.lengthMm"
              class="cable-field"
              type="number"
              min="1"
              :placeholder="String(profile?.lengthMm ?? '')"
          /></label>
        </fieldset>
        <template v-if="units.length">
          <template v-if="split">
            <label v-for="photo in photos" :key="photo.id" class="cable-label"
              >{{ photo.title || photo.path
              }}<FormSelect
                v-model="assignments[photo.id]"
                class="border-foreground/70"
                :options="[
                  { value: undefined, label: 'Keep with original' },
                  ...units.map((row, i) => ({ value: i, label: `Unit ${i + 1} · ${row.name}` })),
                ]"
            /></label>
          </template>
          <label class="cable-label"
            >Common manufacturer power rating (W)<input
              v-model.number="watts"
              class="cable-field"
              type="number"
              min="0.001"
              step="0.001"
          /></label>
          <label v-if="watts !== ''" class="cable-label"
            >Manufacturer source<input v-model.trim="citation" class="cable-field" required
          /></label>
        </template>
      </fieldset>
      <div v-if="pending" role="status">
        <p>Preview · no changes saved yet</p>
        <p v-for="(row, i) in pending.plan.rows" :key="row.id">
          Unit {{ i + 1 }} · {{ row.id === item.id ? "Original asset" : "New item" }} {{ row.asset || "" }} · purchase
          {{ amount(row.amount.purchase, item.purchasePriceKnown || !!item.purchasePrice) }} · market value
          {{ amount(row.amount.market, true) }} · sold for
          {{ amount(row.amount.sold, item.soldPriceKnown || !!item.soldPrice) }}
        </p>
        <Button
          type="button"
          variant="outline"
          class="h-auto min-h-9 whitespace-normal border-foreground/70"
          :disabled="busy"
          @click="pending = undefined"
          >Edit units</Button
        >
      </div>
      <p role="alert">{{ message }}</p>
      <Button type="submit" :disabled="busy">
        {{ pending ? "Confirm batch" : units.length ? "Preview batch" : "Prepare units" }}
      </Button>
    </form>
  </details>
</template>
