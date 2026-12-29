<script setup lang="ts">
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Button } from "~/components/ui/button";

  defineProps<{
    title: string;
    message: string;
    /** The list the record would have been in. */
    list?: { to: string; label: string };
  }>();
</script>

<template>
  <section data-not-found>
    <AppPageHeader :title="title">
      <template #description>{{ message }}</template>
    </AppPageHeader>
    <div class="flex flex-wrap gap-2">
      <Button v-if="list" as-child>
        <NuxtLink :to="list.to">{{ $t("components.app.not_found.open_list", { page: list.label }) }}</NuxtLink>
      </Button>
      <Button as-child :variant="list ? 'outline' : 'default'">
        <NuxtLink to="/home">{{ $t("global.return_home") }}</NuxtLink>
      </Button>
    </div>
  </section>
</template>
