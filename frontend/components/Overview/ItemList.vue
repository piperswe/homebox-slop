<script setup lang="ts" generic="Row extends { id: string; name: string; href?: string }">
  import AppPager from "~/components/App/Pager.vue";
  import { scrollBelowHeader } from "~~/lib/alphabet";

  const props = defineProps<{ rows: Row[] }>();
  const page = defineModel<number>("page", { required: true });

  // Thousands of rows at once would stall a phone.
  const PAGE_SIZE = 25;
  // An address can name a page that the list no longer has.
  const current = computed(() => Math.min(page.value, Math.max(1, Math.ceil(props.rows.length / PAGE_SIZE))));
  const shown = computed(() => props.rows.slice((current.value - 1) * PAGE_SIZE, current.value * PAGE_SIZE));

  const list = ref<HTMLElement>();
  /** The next page starts at its first row, not where the last one ended. */
  async function turnTo(next: number) {
    page.value = next;
    await nextTick();
    if (list.value && list.value.getBoundingClientRect().top < 0) scrollBelowHeader(list.value);
  }
</script>

<template>
  <div>
    <ul ref="list" class="divide-y rounded-lg border bg-card text-card-foreground shadow">
      <li v-for="row in shown" :key="row.id">
        <NuxtLink
          :to="row.href ?? `/item/${row.id}`"
          class="flex min-h-14 items-center gap-3 px-4 py-2 hover:bg-accent hover:text-accent-foreground"
        >
          <slot :row="row" />
        </NuxtLink>
      </li>
    </ul>
    <AppPager
      v-if="rows.length > PAGE_SIZE"
      :page="current"
      class="mx-auto mt-3 w-fit sm:mr-0"
      :total="rows.length"
      :page-size="PAGE_SIZE"
      @update:page="turnTo"
    />
  </div>
</template>
