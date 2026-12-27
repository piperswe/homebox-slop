<script setup lang="ts">
  import type { CableSave, CableTestInput, EntitySummary } from "~/lib/api/types/data-contracts";
  import { cableUUID } from "~/lib/cable-profile";
  const props = defineProps<{ items: EntitySummary[] }>();
  const emit = defineEmits<{ refresh: [] }>();
  const api = useUserApi();
  const { templates } = useLabelTemplates();
  const { find } = useLabelPresetLookup();
  const available = computed(() => templates.value?.filter(t => find(t.preset)?.tapeMm) ?? []);
  const queue = useQueueLabels();
  const template = ref("");
  function enqueue() {
    if (!available.value.some(t => t.id === template.value)) return;
    queue(
      props.items.map(item => ({
        entityId: item.id,
        name: item.name,
        templateId: template.value,
        kind: "item",
        copies: 1,
      }))
    );
  }
  type Edit = { item: EntitySummary; before: string; save?: CableSave; claim?: CableTestInput; state: string };
  const action = ref<"colors" | "power">("colors");
  const colors = ref("");
  const watts = ref<number>();
  const citation = ref("");
  const edits = ref<Edit[]>([]);
  const busy = ref(false);
  const message = ref("");
  const { tenant, session } = useGarageContext();
  let generation = 0;
  watch([tenant, session, () => props.items.map(i => i.id).join(",")], () => {
    generation++;
    edits.value = [];
    message.value = "";
  });
  onBeforeUnmount(() => generation++);
  async function preview() {
    const ticket = generation;
    busy.value = true;
    message.value = "";
    const rows: Edit[] = [];
    try {
      for (const item of props.items) {
        const res = await api.items.cableProfile(item.id);
        if (ticket !== generation) return;
        if (res.error) {
          message.value = "Could not read " + item.name + ". Refresh the selection.";
          return;
        }
        const { profile, revision } = res.data;
        const base = { requestKey: cableUUID(), expectedRevision: revision };
        const row: Edit = { item, before: profile.colors, state: "Ready" };
        if (action.value === "colors") {
          row.save = { ...base, profile: { ...profile, colors: colors.value } };
        } else {
          row.claim = {
            ...base,
            method: "Documented claim",
            conditions: "",
            rawText: "",
            tester: "",
            citation: citation.value,
            observedAt: new Date().toISOString(),
            preview: false,
            measurements: [
              {
                source: "manufacturer",
                property: "power.rating",
                unit: "mW",
                numberValue: Math.round(watts.value! * 1000),
                notes: "",
                status: "supported",
                outcome: "not_attempted",
                members: [],
              },
            ],
          };
          const checked = await api.items.recordCableTest(item.id, { ...row.claim, preview: true });
          if (ticket !== generation) return;
          if (checked.error) {
            message.value = "Could not preview the claim for " + item.name;
            return;
          }
        }
        rows.push(row);
      }
      edits.value = rows;
    } finally {
      busy.value = false;
    }
  }
  async function commit() {
    const ticket = generation;
    busy.value = true;
    try {
      for (const row of edits.value) {
        if (ticket !== generation) return;
        if (row.state === "Saved") continue;
        row.state = "Saving";
        try {
          const result = row.save
            ? await api.items.saveCable(row.item.id, row.save)
            : await api.items.recordCableTest(row.item.id, row.claim!);
          row.state = result.error ? (result.status === 409 ? "Changed since preview" : "Failed") : "Saved";
        } catch {
          row.state = "Failed";
        }
      }
    } finally {
      busy.value = false;
    }
  }
</script>
<template>
  <section aria-label="Selected cables" class="space-y-2 rounded border p-3">
    <p>{{ items.length }} selected on this page</p>
    <label v-if="available.length"
      >Tape label<select v-model="template">
        <option value="">Choose a template</option>
        <option v-for="t in available" :key="t.id" :value="t.id">{{ t.name }}</option>
      </select></label
    >
    <button v-if="available.length" type="button" :disabled="!template" @click="enqueue">Queue labels</button>
    <NuxtLink v-else to="/label-templates" class="underline">Create a tape label template</NuxtLink>
    <form v-if="!edits.length" @submit.prevent="preview">
      <fieldset :disabled="busy" class="flex flex-wrap items-end gap-2">
        <label
          >Shared edit<select v-model="action">
            <option value="colors">Set colors</option>
            <option value="power">Add claimed power rating</option>
          </select></label
        >
        <label v-if="action === 'colors'">New colors<input v-model.trim="colors" required maxlength="255" /></label>
        <template v-else
          ><label
            >Manufacturer rating (W)<input
              v-model.number="watts"
              required
              type="number"
              min="0.001"
              step="0.001" /></label
          ><label>Manufacturer source<input v-model.trim="citation" required /></label
        ></template>
        <button type="submit">Preview edits</button>
      </fieldset>
    </form>
    <div v-else>
      <p v-for="row in edits" :key="row.item.id">
        {{ row.item.name }} ·
        {{
          row.save
            ? (row.before || "Unknown") + " → " + row.save.profile.colors
            : "Claimed " + watts + " W · " + citation
        }}
        · {{ row.state }}
      </p>
      <button v-if="edits.some(row => row.state !== 'Saved')" type="button" :disabled="busy" @click="commit">
        {{ edits.some(row => row.state !== "Ready") ? "Retry unsaved rows" : "Confirm edits" }}
      </button>
      <button type="button" :disabled="busy" @click="emit('refresh')">Close and refresh</button>
    </div>
    <p role="status">{{ busy ? "Working…" : message }}</p>
  </section>
</template>
