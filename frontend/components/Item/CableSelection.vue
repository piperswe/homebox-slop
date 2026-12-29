<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import type { CableSave, CableTestInput, EntitySummary } from "~/lib/api/types/data-contracts";
  import { cableUUID } from "~/lib/cable-profile";
  const props = defineProps<{ items: EntitySummary[] }>();
  const emit = defineEmits<{ refresh: [] }>();
  const api = useUserApi();
  const { t } = useI18n();
  const { quantity, optionLabel } = useCableDisplay();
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
          message.value = t("cables.ui.read_profile_error", { name: item.name });
          return;
        }
        const { profile, revision } = res.data;
        const base = { requestKey: cableUUID(), expectedRevision: revision };
        const row: Edit = { item, before: profile.colors, state: "ready" };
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
            message.value = t("cables.ui.preview_claim_error", { name: item.name });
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
        if (row.state === "saved") continue;
        row.state = "saving";
        try {
          const result = row.save
            ? await api.items.saveCable(row.item.id, row.save)
            : await api.items.recordCableTest(row.item.id, row.claim!);
          row.state = result.error ? (result.status === 409 ? "changed" : "failed") : "saved";
        } catch {
          row.state = "failed";
        }
      }
    } finally {
      busy.value = false;
    }
  }
</script>
<template>
  <section :aria-label="$t('cables.ui.selected')" class="space-y-3 rounded-lg bg-card p-4 text-card-foreground shadow">
    <p>{{ $t("cables.ui.selected_count", { count: items.length }) }}</p>
    <label v-if="available.length" class="cable-label"
      >{{ $t("cables.ui.tape_label")
      }}<FormSelect
        v-model="template"
        class="border-foreground/70"
        :options="[
          { value: '', label: $t('cables.ui.choose_template') },
          ...available.map(labelTemplate => ({ value: labelTemplate.id, label: labelTemplate.name })),
        ]"
    /></label>
    <Button
      v-if="available.length"
      type="button"
      variant="outline"
      class="border-foreground/70"
      :disabled="!template"
      @click="enqueue"
      >{{ $t("cables.ui.queue_labels") }}</Button
    >
    <NuxtLink v-else to="/label-templates" class="underline">{{ $t("cables.ui.create_label") }}</NuxtLink>
    <form v-if="!edits.length" @submit.prevent="preview">
      <fieldset :disabled="busy" class="grid min-w-0 items-end gap-2 sm:grid-cols-2 lg:grid-cols-4">
        <label class="cable-label"
          >{{ $t("cables.ui.shared_edit")
          }}<FormSelect
            v-model="action"
            class="border-foreground/70"
            :options="[
              { value: 'colors', label: $t('cables.ui.set_colors') },
              { value: 'power', label: $t('cables.ui.add_rating') },
            ]"
        /></label>
        <label v-if="action === 'colors'" class="cable-label"
          >{{ $t("cables.ui.new_colors") }}<input v-model.trim="colors" class="cable-field" required maxlength="255"
        /></label>
        <template v-else
          ><label class="cable-label"
            >{{ $t("cables.ui.manufacturer_rating")
            }}<input
              v-model.number="watts"
              class="cable-field"
              required
              type="number"
              min="0.001"
              step="0.001" /></label
          ><label class="cable-label"
            >{{ $t("cables.ui.manufacturer_source")
            }}<input v-model.trim="citation" class="cable-field" required /></label
        ></template>
        <Button type="submit">{{ $t("cables.ui.preview_edits") }}</Button>
      </fieldset>
    </form>
    <div v-else>
      <p v-for="row in edits" :key="row.item.id">
        {{ row.item.name }} ·
        {{
          row.save
            ? (row.before || optionLabel("unknown")) + " → " + row.save.profile.colors
            : $t("cables.ui.claimed_power", { power: quantity(Number(watts), "W"), citation })
        }}
        · {{ optionLabel(row.state) }}
      </p>
      <Button v-if="edits.some(row => row.state !== 'saved')" type="button" :disabled="busy" @click="commit">
        {{ edits.some(row => row.state !== "ready") ? $t("cables.ui.retry_edits") : $t("cables.ui.confirm_edits") }}
      </Button>
      <Button type="button" variant="outline" class="border-foreground/70" :disabled="busy" @click="emit('refresh')">{{
        $t("cables.ui.close_refresh")
      }}</Button>
    </div>
    <p role="status">{{ busy ? $t("cables.ui.working") : message }}</p>
  </section>
</template>
