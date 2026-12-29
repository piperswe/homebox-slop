<script setup lang="ts">
  import Currency from "~/components/global/Currency.vue";
  import { formatGarageInventoryAmount } from "~/lib/garage-ownership";

  /** An amount in the collection's currency, as the service history gave it. */
  defineProps<{
    amount: number | string;
    /** Empty when the history could not be read. The currency is then looked up on its own. */
    currency: string;
    exponent: number;
  }>();
</script>

<template>
  <Currency v-if="!currency" :amount="amount" />
  <span v-else>{{ formatGarageInventoryAmount(Number(amount), currency, getLocaleCode(), exponent) }}</span>
</template>
