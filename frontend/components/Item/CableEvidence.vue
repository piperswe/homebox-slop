<script setup lang="ts">
  import type { CableResult, CablesCatalog, CablesProfile } from "~/lib/api/types/data-contracts";
  import { basis, scope } from "~/lib/cable-evidence";

  /** Results of a cable as a table: what, how much, who says so, and how a test of it went. */
  const props = defineProps<{
    results: readonly CableResult[];
    catalog: CablesCatalog;
    profile: CablesProfile;
    label: string;
  }>();
  const { propertyLabel, observationValue, observationFlags, optionLabel } = useCableDisplay();
  const rows = computed(() =>
    props.results.map(r => {
      const kind = basis(r, props.catalog);
      return {
        id: r.id,
        kind,
        property: propertyLabel(r.property, props.catalog.properties),
        scope: scope(r, props.profile),
        notes: r.notes,
        value: observationValue(r),
        // A value that is supported needs no words. Anything else must be said.
        status: r.status === "supported" ? "" : optionLabel(r.status),
        source: optionLabel(r.source),
        outcome: optionLabel(r.outcome),
        // A marker that was read, or a claim that was checked, is still not a measurement.
        unmeasured: kind !== "tested" && r.outcome !== "not_attempted",
        flags: observationFlags(r),
      };
    })
  );
</script>

<template>
  <!-- On a phone the last two columns are as wide as their longest word, and the others share the rest. -->
  <table class="w-full border-collapse text-start text-sm max-sm:text-[0.8125rem] sm:table-fixed">
    <caption class="sr-only">
      {{
        label
      }}
    </caption>
    <thead>
      <tr class="border-b text-muted-foreground">
        <th scope="col" class="py-1.5 pe-2 text-start font-medium max-sm:pe-1.5 sm:w-[32%]">
          {{ $t("cables.ui.property") }}
        </th>
        <th scope="col" class="py-1.5 pe-2 text-start font-medium max-sm:pe-1.5 sm:w-[22%]">
          {{ $t("cables.ui.value") }}
        </th>
        <th scope="col" class="py-1.5 pe-2 text-start font-medium max-sm:pe-1.5 sm:w-[23%]">
          {{ $t("cables.ui.basis") }}
        </th>
        <th scope="col" class="py-1.5 text-start font-medium sm:w-[23%]">{{ $t("cables.ui.result") }}</th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="row in rows" :key="row.id" class="border-b align-top last:border-b-0">
        <th scope="row" class="hyphens-none break-words py-2 pe-2 text-start font-medium max-sm:pe-1.5">
          {{ row.property }}
          <span v-if="row.scope" class="block font-normal text-muted-foreground [overflow-wrap:anywhere]">{{
            row.scope
          }}</span>
          <span v-if="row.notes" class="block whitespace-pre-wrap font-normal [overflow-wrap:anywhere]">{{
            row.notes
          }}</span>
        </th>
        <td class="py-2 pe-2 [overflow-wrap:anywhere] max-sm:pe-1.5">
          <span v-if="row.value" class="block min-w-14 tabular-nums">{{ row.value }}</span>
          <span v-if="row.status" class="block min-w-14">{{ row.status }}</span>
        </td>
        <td data-whole-words class="py-2 pe-2 max-sm:pe-1.5">
          <template v-if="row.kind !== 'untested'">{{ $t("cables.values." + row.kind) }}</template>
          <span v-if="!['marker', 'certified'].includes(row.kind)" class="block text-muted-foreground max-sm:text-xs">{{
            row.source
          }}</span>
        </td>
        <td data-whole-words class="py-2">
          {{ row.outcome }}
          <span v-if="row.unmeasured" class="block text-muted-foreground">{{ $t("cables.ui.not_measured") }}</span>
          <strong v-for="flag in row.flags" :key="String(flag)" class="block font-semibold">{{ flag }}</strong>
        </td>
      </tr>
    </tbody>
  </table>
</template>

<style scoped>
  /* These cells hold single words of ours, which set how narrow a column can be. */
  [data-whole-words],
  [data-whole-words] * {
    overflow-wrap: normal;
    hyphens: none;
  }
</style>
