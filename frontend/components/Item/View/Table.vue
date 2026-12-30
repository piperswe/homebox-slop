<script setup lang="ts">
  import { computed } from "vue";
  import type { EntitySummary } from "~/lib/api/types/data-contracts";
  import DataTable from "./table/data-table.vue";
  import { makeColumns } from "./table/columns";
  import { useI18n } from "vue-i18n";

  defineProps<{
    items: EntitySummary[];
  }>();

  const { t } = useI18n();

  // The caller has put them in the order that they are about.
  const columns = computed(() => makeColumns({ t, disableSort: true }).filter(c => c.enableHiding !== false));
</script>

<template>
  <DataTable view="table" :data="items" :columns="columns" disable-controls />
</template>
