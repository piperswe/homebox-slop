<script setup lang="ts">
  import type { EntitySummary } from "~/lib/api/types/data-contracts";
  const props = defineProps<{ itemId: string; label: string; snapshot: string; required: boolean }>();
  const selection = defineModel<string | null>();
  const api = useUserApi();
  const results = ref<EntitySummary[]>([]);
  const chosen = ref(props.snapshot || selection.value);
  let request = 0;
  async function search(event: Event) {
    const current = ++request;
    const q = (event.target as HTMLInputElement).value;
    results.value = [];
    const result = await api.items.getAll({ q, live: 1, isLocation: false });
    if (current === request && !result.error)
      results.value = result.data.items.filter(i => i.id !== props.itemId && (!props.required || i.quantity === 1));
  }
  function remember(event: Event) {
    chosen.value = (event.target as HTMLSelectElement).selectedOptions[0]?.textContent;
  }
</script>
<template>
  <label>Search {{ label }}<input type="search" placeholder="Search inventory" @input="search" /></label>
  <label
    >{{ label
    }}<select v-model="selection" :required="required" @change="remember">
      <option v-if="!required" :value="null">Unknown</option>
      <option v-if="selection && !results.some(i => i.id === selection)" :value="selection">
        {{ chosen || selection }}
      </option>
      <option v-for="i in results" :key="i.id" :value="i.id">{{ i.name }}</option>
    </select></label
  >
</template>
