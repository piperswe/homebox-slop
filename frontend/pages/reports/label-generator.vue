<script setup lang="ts">
  // An address from before the three ways to print became one page.
  definePageMeta({
    redirect: to => ({ path: "/label-templates/print", query: { ...to.query, tab: "assets" }, hash: to.hash }),
  });
</script>

<template>
  <div />
</template>
