<script setup lang="ts">
  import type { GarageCurrencyTotal } from "~/lib/api/types/data-contracts";

  defineProps<{ amounts: GarageCurrencyTotal[] }>();
</script>

<template>
  <ul v-if="amounts.length" class="flex flex-wrap gap-x-3 gap-y-1">
    <li v-for="amount in amounts" :key="amount.currency" class="tabular-nums">
      {{ fmtMoney(amount.amount, amount.currency) }}
    </li>
  </ul>
  <span v-else class="text-muted-foreground">{{ $t("ownership.none") }}</span>
</template>
