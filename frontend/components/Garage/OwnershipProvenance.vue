<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { historicalBounds } from "~/lib/garage-service";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import ItemSelector from "~/components/Item/Selector.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import type {
    GarageOwnershipSnapshot,
    GarageProvenanceUpdate,
    GarageProvenanceView,
  } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{ tenant: string; itemId: string; ownership: GarageOwnershipSnapshot }>();
  const emit = defineEmits<{ changed: [] }>();
  const api = useUserApi();
  const { t } = useI18n();
  const itemSearch = useItemSearch(api, { immediate: false });
  const options = {
    kind: {
      label: "claim_type",
      keys: "claim_kinds",
      values: ["previous_owner", "matching_numbers", "originality", "configuration", "other"],
    },
    originality: {
      label: "originality",
      keys: "originality_values",
      values: ["original", "restored", "period_correct", "modified", "unknown"],
    },
    confidence: { label: "confidence", keys: "confidence_values", values: ["verified", "reported", "uncertain"] },
    precision: { label: "precision", keys: "precision_values", values: ["day", "month", "year", "range", "unknown"] },
  };
  const draft = ref<GarageProvenanceUpdate & { dateFrom: string; dateTo: string }>();
  const part = ref<{ id: string; name: string } | null>(null);
  const recordId = ref<string>();
  const approximate = ref("");
  let lastDatedPrecision = "";
  const { pending, error, save } = useGarageOwnershipWrite(
    () => props.ownership.canWrite,
    () => {
      closeDraft();
      emit("changed");
    }
  );

  function closeDraft() {
    draft.value = undefined;
    error.value = "";
  }

  function begin(row?: GarageProvenanceView) {
    if (draft.value || pending.value || !props.ownership.canWrite) return;
    recordId.value = row?.id;
    part.value = row?.partId ? { id: row.partId, name: row.partName } : null;
    approximate.value = row?.dateFrom?.slice(0, row.precision === "year" ? 4 : 7) ?? "";
    lastDatedPrecision = row?.precision === "unknown" ? "" : (row?.precision ?? "");
    error.value = "";
    draft.value = {
      kind: row?.kind ?? "originality",
      subject: row?.subject ?? "",
      source: row?.source ?? "",
      originality: row?.originality ?? "unknown",
      confidence: row?.confidence ?? "reported",
      description: row?.description ?? "",
      precision: row?.precision ?? "unknown",
      dateFrom: row?.dateFrom ?? "",
      dateTo: row?.dateTo ?? "",
      expectedRevision: row?.revision ?? 0,
      requestKey: crypto.randomUUID(),
    };
  }

  watch(
    () => draft.value?.precision,
    (next, previous) => {
      const form = draft.value;
      if (!form || !previous || !next || next === "unknown") return;
      const before = previous === "unknown" ? lastDatedPrecision : previous;
      const previousWasApproximate = before === "month" || before === "year";
      if (next === "month" || next === "year") {
        const current = previousWasApproximate ? approximate.value : form.dateFrom;
        approximate.value = current.slice(0, next === "year" ? 4 : 7);
      } else if (previousWasApproximate && !form.dateFrom.startsWith(approximate.value)) {
        form.dateFrom = "";
      }
      lastDatedPrecision = next;
    }
  );

  function submit() {
    if (!draft.value || pending.value) return;
    const body = { ...draft.value, partId: part.value?.id };
    const date = body.precision === "year" || body.precision === "month" ? approximate.value : body.dateFrom;
    try {
      const bounds = historicalBounds(body.precision, date, body.dateTo);
      body.dateFrom = bounds.dateFrom ?? "";
      body.dateTo = bounds.dateTo ?? "";
    } catch {
      error.value = t("service_log.invalid_history_date");
      return;
    }
    void save(signal =>
      api.garage.saveOwnership(props.tenant, props.itemId, "provenance", recordId.value, body, signal)
    );
  }
</script>

<template>
  <div class="space-y-4">
    <Button v-if="ownership.canWrite" type="button" :disabled="!!draft || pending" @click="begin()">{{
      $t("garage.ownership.add_claim")
    }}</Button>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <form v-if="draft" class="space-y-3 rounded-md border p-3" @submit.prevent="submit">
      <p class="text-sm text-muted-foreground">{{ $t("garage.ownership.claims_help") }}</p>
      <fieldset :disabled="pending || !ownership.canWrite" class="grid gap-3 md:grid-cols-2">
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.subject") }}<Input v-model="draft.subject" maxlength="255" required
        /></label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.source") }}<Input v-model="draft.source" maxlength="500" required
        /></label>
        <label v-for="(option, key) in options" :key="key" class="grid gap-1 text-sm">
          {{ $t(`garage.ownership.${option.label}`) }}
          <select v-model="draft[key]" class="rounded-md border bg-background p-2">
            <option v-for="value in option.values" :key="value" :value="value">
              {{ $t(`garage.ownership.${option.keys}.${value}`) }}
            </option>
          </select>
        </label>
        <label v-if="draft.precision === 'day' || draft.precision === 'range'" class="grid gap-1 text-sm">
          {{ $t("garage.ownership.date_from") }}<Input v-model="draft.dateFrom" type="date" required />
        </label>
        <label v-if="draft.precision === 'range'" class="grid gap-1 text-sm">
          {{ $t("garage.ownership.date_to")
          }}<Input v-model="draft.dateTo" :min="draft.dateFrom ?? undefined" type="date" required />
        </label>
        <label v-if="draft.precision === 'month'" class="grid gap-1 text-sm">
          {{ $t("garage.ownership.precision_values.month") }}<Input v-model="approximate" type="month" required />
        </label>
        <label v-if="draft.precision === 'year'" class="grid gap-1 text-sm">
          {{ $t("garage.ownership.precision_values.year")
          }}<Input v-model="approximate" pattern="[0-9]{4}" inputmode="numeric" required />
        </label>
        <ItemSelector
          v-model="part"
          v-model:search="itemSearch.query.value"
          :label="$t('garage.ownership.related_part')"
          :items="
            itemSearch.results.value.filter(
              row => row.id !== itemId && row.quantity === 1 && !row.entityType?.isLocation
            )
          "
          item-text="name"
          item-value="id"
          :is-loading="itemSearch.isLoading.value"
          :search-outcome="itemSearch.searchOutcome.value"
          :trigger-search="itemSearch.triggerSearch"
        />
        <label class="grid gap-1 text-sm md:col-span-2">
          {{ $t("garage.ownership.description") }}
          <textarea v-model="draft.description" maxlength="2500" class="rounded-md border bg-background p-2" />
        </label>
      </fieldset>
      <div class="flex gap-2">
        <Button type="submit" :disabled="pending || !ownership.canWrite">{{ $t("global.save") }}</Button>
        <Button type="button" variant="outline" :disabled="pending" @click="closeDraft">{{
          $t("global.cancel")
        }}</Button>
      </div>
    </form>
    <p v-if="!ownership.provenance.length" class="text-sm text-muted-foreground">
      {{ $t("garage.ownership.no_claims") }}
    </p>
    <article v-for="row in ownership.provenance" :key="row.id" class="space-y-2 rounded-md border p-3">
      <h3 class="break-words font-medium">{{ row.subject }}</h3>
      <p class="text-sm">
        {{ $t(`garage.ownership.claim_kinds.${row.kind}`) }} ·
        {{ $t(`garage.ownership.originality_values.${row.originality}`) }} ·
        {{ $t(`garage.ownership.confidence_values.${row.confidence}`) }}
      </p>
      <p v-if="row.dateFrom" class="text-sm">
        {{ $t(`garage.ownership.precision_values.${row.precision}`) }}
        <DateTime :date="row.dateFrom" format="human" datetime-type="date" />
        <template v-if="row.dateTo && row.dateTo !== row.dateFrom">
          – <DateTime :date="row.dateTo" format="human" datetime-type="date"
        /></template>
      </p>
      <p class="break-words text-sm">{{ row.source }}</p>
      <p v-if="row.partName" class="break-words text-sm">
        <NuxtLink v-if="row.partId" :to="`/item/${row.partId}`" class="underline">{{ row.partName }}</NuxtLink>
        <template v-else>{{ row.partName }}</template>
      </p>
      <p v-if="row.description" class="whitespace-pre-wrap break-words text-sm">{{ row.description }}</p>
      <Button
        v-if="ownership.canWrite"
        type="button"
        variant="outline"
        size="sm"
        :disabled="!!draft || pending"
        @click="begin(row)"
        >{{ $t("global.edit") }}</Button
      >
    </article>
  </div>
</template>
