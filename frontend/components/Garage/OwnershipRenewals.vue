<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import DateTime from "~/components/global/DateTime.vue";
  import type {
    GarageOwnershipSnapshot,
    GaragePlateUpdate,
    GaragePlateView,
    GarageRenewalUpdate,
    GarageRenewalView,
  } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{ tenant: string; itemId: string; ownership: GarageOwnershipSnapshot }>();
  const emit = defineEmits<{ changed: [] }>();
  const api = useUserApi();
  const kinds = ["registration", "inspection", "emissions"];
  const term = ref<GarageRenewalUpdate>();
  const plate = ref<GaragePlateUpdate>();
  const recordId = ref<string>();
  const { pending, error, save } = useGarageOwnershipWrite(
    () => props.ownership.canWrite,
    () => {
      term.value = undefined;
      plate.value = undefined;
      emit("changed");
    }
  );
  const latest = computed(() => new Set(kinds.map(kind => props.ownership.terms.find(row => row.kind === kind)?.id)));

  function editTerm(row?: GarageRenewalView, renew = false) {
    plate.value = undefined;
    error.value = "";
    recordId.value = renew ? undefined : row?.id;
    term.value = {
      kind: row?.kind ?? "registration",
      jurisdiction: row?.jurisdiction ?? "",
      reference: renew ? "" : (row?.reference ?? ""),
      effectiveOn: renew ? "" : (row?.effectiveOn ?? props.ownership.today),
      expiresOn: renew ? "" : (row?.expiresOn ?? ""),
      remind: row?.remind ?? false,
      notes: renew ? "" : (row?.notes ?? ""),
      previousId: renew ? row?.id : undefined,
      expectedRevision: row?.revision ?? 0,
      requestKey: crypto.randomUUID(),
    };
  }

  function editPlate(row?: GaragePlateView) {
    term.value = undefined;
    error.value = "";
    recordId.value = row?.id;
    plate.value = {
      jurisdiction: row?.jurisdiction ?? "",
      effectiveOn: row?.effectiveOn ?? props.ownership.today,
      plate: row?.plate ?? "",
      expectedRevision: row?.revision ?? 0,
      requestKey: crypto.randomUUID(),
    };
  }

  function saveTerm() {
    if (!term.value) return;
    const body = { ...term.value };
    body.plate =
      body.kind === "registration" && body.plate
        ? { ...body.plate, effectiveOn: body.effectiveOn, jurisdiction: body.jurisdiction }
        : undefined;
    void save(signal => api.garage.saveOwnership(props.tenant, props.itemId, "renewals", recordId.value, body, signal));
  }

  function savePlate() {
    if (!plate.value) return;
    const body = { ...plate.value };
    void save(signal => api.garage.saveOwnership(props.tenant, props.itemId, "plates", recordId.value, body, signal));
  }
</script>

<template>
  <div class="space-y-4">
    <div v-if="ownership.canWrite" class="flex flex-wrap gap-2">
      <Button variant="outline" type="button" :disabled="pending" @click="editTerm()">{{
        $t("garage.ownership.add_term")
      }}</Button>
      <Button type="button" variant="outline" :disabled="pending" @click="editPlate()">{{
        $t("garage.ownership.add_plate")
      }}</Button>
    </div>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <form v-if="term" class="space-y-3 rounded-md border p-3" @submit.prevent="saveTerm">
      <fieldset :disabled="pending || !ownership.canWrite" class="grid gap-3 md:grid-cols-2">
        <label class="grid gap-1 text-sm">
          {{ $t("garage.ownership.renewal_kind") }}
          <FormSelect
            v-model="term.kind"
            :disabled="!!term.expectedRevision"
            :options="kinds.map(kind => ({ value: kind, label: $t(`garage.ownership.categories.${kind}`) }))"
          />
        </label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.jurisdiction") }}<Input v-model="term.jurisdiction" maxlength="160" required
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.effective_on") }}<Input v-model="term.effectiveOn" type="date" required
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.expires_on") }}<Input v-model="term.expiresOn" type="date" :min="term.effectiveOn"
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.reference") }}<Input v-model="term.reference" maxlength="160"
        /></label>
        <label class="grid gap-1 text-sm md:col-span-2">
          {{ $t("garage.ownership.notes") }}
          <textarea v-model="term.notes" maxlength="2500" class="form-field" />
        </label>
        <label class="flex items-center gap-2 text-sm"
          ><Checkbox v-model="term.remind" />{{ $t("garage.ownership.send_reminder") }}</label
        >
        <template v-if="!recordId && term.kind === 'registration'">
          <label class="flex items-center gap-2 text-sm">
            <Checkbox
              :model-value="!!term.plate"
              @update:model-value="
                term.plate =
                  $event === true
                    ? { plate: '', jurisdiction: term.jurisdiction, effectiveOn: term.effectiveOn }
                    : undefined
              "
            />
            {{ $t("garage.ownership.change_plate") }}
          </label>
          <label v-if="term.plate" class="grid gap-1 text-sm"
            >{{ $t("garage.ownership.plate") }}<Input v-model="term.plate.plate" maxlength="80"
          /></label>
        </template>
      </fieldset>
      <div class="flex gap-2">
        <Button type="submit" :disabled="pending || !ownership.canWrite">{{ $t("global.save") }}</Button>
        <Button
          type="button"
          variant="outline"
          :disabled="pending"
          @click="
            term = undefined;
            error = '';
          "
          >{{ $t("global.cancel") }}</Button
        >
      </div>
    </form>
    <form v-if="plate" class="space-y-3 rounded-md border p-3" @submit.prevent="savePlate">
      <fieldset :disabled="pending || !ownership.canWrite" class="grid gap-3 md:grid-cols-2">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.plate") }}<Input v-model="plate.plate" maxlength="80"
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.effective_on") }}<Input v-model="plate.effectiveOn" type="date" required
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.jurisdiction") }}<Input v-model="plate.jurisdiction" maxlength="160" required
        /></label>
      </fieldset>
      <div class="flex gap-2">
        <Button type="submit" :disabled="pending || !ownership.canWrite">{{ $t("global.save") }}</Button>
        <Button
          type="button"
          variant="outline"
          :disabled="pending"
          @click="
            plate = undefined;
            error = '';
          "
          >{{ $t("global.cancel") }}</Button
        >
      </div>
    </form>
    <p v-if="!ownership.terms.length" class="text-sm text-muted-foreground">{{ $t("garage.ownership.no_terms") }}</p>
    <article v-for="row in ownership.terms" :key="row.id" class="space-y-2 rounded-md border p-3">
      <h3 class="font-medium">{{ $t(`garage.ownership.categories.${row.kind}`) }} · {{ row.jurisdiction }}</h3>
      <p class="text-sm">
        <DateTime :date="row.effectiveOn" format="human" datetime-type="date" />
        <template v-if="row.expiresOn">
          – <DateTime :date="row.expiresOn" format="human" datetime-type="date"
        /></template>
        <span class="ml-2 text-muted-foreground">{{ $t(`garage.ownership.states.${row.state}`) }}</span>
      </p>
      <p v-if="row.reference" class="break-words text-sm">{{ row.reference }}</p>
      <p v-if="row.notes" class="whitespace-pre-wrap break-words text-sm">{{ row.notes }}</p>
      <div v-if="ownership.canWrite" class="flex gap-2">
        <Button type="button" variant="outline" size="sm" :disabled="pending" @click="editTerm(row)">{{
          $t("global.edit")
        }}</Button>
        <Button
          v-if="latest.has(row.id)"
          type="button"
          variant="outline"
          size="sm"
          :disabled="pending"
          @click="editTerm(row, true)"
          >{{ $t("garage.ownership.renew") }}</Button
        >
      </div>
    </article>
    <template v-if="ownership.plates.length">
      <h3 class="font-medium">{{ $t("garage.ownership.plate_history") }}</h3>
      <article
        v-for="row in ownership.plates"
        :key="row.id"
        class="flex flex-wrap items-center gap-2 rounded-md border p-3 text-sm"
      >
        <span class="break-words font-medium">{{ row.plate || $t("garage.ownership.plate_removed") }}</span>
        <span>{{ row.jurisdiction }}</span>
        <DateTime :date="row.effectiveOn" format="human" datetime-type="date" />
        <span v-if="row.current" class="text-muted-foreground">{{ $t("garage.ownership.current_plate") }}</span>
        <Button
          v-if="ownership.canWrite"
          type="button"
          variant="outline"
          size="sm"
          :disabled="pending"
          @click="editPlate(row)"
          >{{ $t("global.edit") }}</Button
        >
      </article>
    </template>
  </div>
</template>
