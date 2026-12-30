<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import type { MoneyAmount } from "~~/lib/money";
  import { type ValueGroup, barWidth } from "~~/lib/value/model";

  const props = defineProps<{
    title: string;
    hint: string;
    emptyLabel: string;
    groups: ValueGroup[];
    canGoUp: boolean;
    upLabel: string;
    money: (value: MoneyAmount) => string;
  }>();

  const emit = defineEmits<{ select: [id: string]; up: [] }>();

  const { t } = useI18n();

  const max = computed(() => props.groups.reduce((max, group) => Math.max(max, group.value ?? 0), 0));

  // Rows without a bar say little, and there can be many of them. When there is nothing else they are all there is.
  const worthless = computed(() => props.groups.filter(group => !group.value));
  const folded = computed(() => worthless.value.length > 0 && worthless.value.length < props.groups.length);
  const open = ref(false);
  const shown = computed(() =>
    folded.value && !open.value ? props.groups.filter(group => group.value) : props.groups
  );
  const listId = useId();

  const label = (group: ValueGroup) => {
    if (!group.id) return props.emptyLabel;
    return group.direct ? t("value.direct_items", { name: group.label }) : group.label;
  };
</script>

<template>
  <div class="rounded-lg border bg-card p-4 text-card-foreground shadow">
    <div class="flex items-center justify-between gap-2">
      <h2 class="text-lg font-medium">{{ title }}</h2>
      <Button v-if="canGoUp" size="sm" variant="outline" @click="emit('up')">{{ upLabel }}</Button>
    </div>
    <p class="mb-3 text-sm text-muted-foreground">{{ hint }}</p>
    <p v-if="groups.length === 0" class="text-sm">{{ $t("value.no_match") }}</p>
    <ul
      :id="listId"
      class="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto]"
    >
      <!-- On a phone the bar goes under the name, so long paths stay readable. -->
      <li v-for="group in shown" :key="group.id" class="col-span-full grid grid-cols-subgrid items-center gap-y-1">
        <component
          :is="group.selectable ? 'button' : 'span'"
          :type="group.selectable ? 'button' : undefined"
          class="min-w-0 break-words text-left text-sm"
          :class="{ 'hover:underline': group.selectable }"
          @click="group.selectable && emit('select', group.id)"
        >
          {{ label(group) }}
          <span class="block text-xs text-muted-foreground">
            {{ $t("value.records", { count: group.count }) }}
          </span>
        </component>
        <div
          class="order-last col-span-2 h-2 overflow-hidden rounded-full bg-muted sm:order-none sm:col-span-1"
          aria-hidden="true"
        >
          <div
            class="h-full rounded-full bg-primary"
            :style="{ width: barWidth(group.value, max), backgroundColor: group.color || undefined }"
          />
        </div>
        <span class="text-right text-sm font-medium tabular-nums">{{ money(group.value) }}</span>
      </li>
    </ul>
    <Button
      v-if="folded"
      class="mt-3"
      size="sm"
      variant="outline"
      :aria-expanded="open"
      :aria-controls="listId"
      @click="open = !open"
    >
      {{ open ? $t("value.hide_worthless") : $t("value.show_worthless", { count: worthless.length }) }}
    </Button>
  </div>
</template>
