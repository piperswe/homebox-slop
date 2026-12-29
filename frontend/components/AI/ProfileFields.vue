<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { AiProfile, AiConnection, AiDestination, AiDescriptor, AiCatalog } from "~/lib/api/types/data-contracts";
  const emit = defineEmits<{ open: [] }>();
  const profile = defineModel<AiProfile>({ required: true });
  const props = defineProps<{
    connections: AiConnection[];
    destinations: AiDestination[];
    providers: AiDescriptor[];
    catalog?: AiCatalog;
    minScore?: number;
  }>();
  const { t } = useI18n();
  const grant = computed(() =>
    props.destinations.find(d => d.id === props.connections.find(c => c.id === profile.value.connection)?.grant)
  );
  const operations = computed(
    () =>
      props.providers
        .find(p => p.id === grant.value?.provider)
        ?.operations?.filter(o => !["models", "joint", "cross-modal"].includes(o)) ?? []
  );
  // Resolve Auto before testing. The stored operation is explicit and cannot
  // switch transports later during capture or a retry.
  const automatic = computed(() => ["chat/completions", "responses"].find(op => operations.value.includes(op)));
  const numbers: Record<string, string[]> = {
    embeddings: ["dimensions", "batchSize", "truncate", "threshold"],
    image: ["dimensions"],
    regions: ["regions"],
    rerank: ["candidates", "threshold"],
    responses: ["outputLimit", "temperature"],
    "chat/completions": ["outputLimit", "temperature"],
  };
  const flags: Record<string, string[]> = {
    embeddings: ["normalize", "omitDimensions"],
    image: ["crossModal", "joint"],
    decisions: ["vision", "reviewSelected"],
  };
  function operation(value: string) {
    if (value === "auto") value = automatic.value ?? "";
    const { id, name, connection, model, modelRevision, daily } = profile.value;
    const defaults: Record<string, number | string> = {
      dimensions: 1024,
      batchSize: 8,
      regions: 3,
      candidates: 20,
      outputLimit: 2400,
    };
    const extra: Record<string, number | string> = {};
    for (const key of numbers[value] ?? []) if (defaults[key]) extra[key] = defaults[key];
    if (value === "responses" || value === "chat/completions") extra.outputMode = "json_schema";
    profile.value = {
      id,
      name,
      connection,
      model,
      modelRevision,
      daily,
      operation: value,
      ...extra,
    } as AiProfile;
  }
  function change(key: string, event: Event) {
    const el = event.target as HTMLInputElement;
    const next =
      el.type === "checkbox" ? el.checked : el.type === "number" ? (el.value ? el.valueAsNumber : undefined) : el.value;
    profile.value = { ...profile.value, [key]: next };
  }
</script>
<template>
  <div class="grid min-w-0 gap-3 sm:grid-cols-2">
    <label>{{ t("ai.fields.name") }}<input v-model="profile.name" required /></label>
    <label
      >{{ t("ai.connection")
      }}<select v-model="profile.connection" @change="operation('')">
        <option v-for="c in connections" :key="c.id" :value="c.id">
          {{ c.name }}
        </option>
      </select></label
    >
    <label
      >{{ t("ai.operation")
      }}<select :value="profile.operation" @change="operation(($event.target as HTMLSelectElement).value)">
        <option value="" disabled>{{ t("ai.choose") }}</option>
        <option v-if="automatic" value="auto">{{ t("ai.auto_operation", { operation: automatic }) }}</option>
        <option v-for="op in operations" :key="op" :value="op">{{ op }}</option>
      </select></label
    >
    <label
      >{{ t("ai.model")
      }}<input
        v-model="profile.model"
        :list="'ids-' + profile.id"
        required
        autocomplete="off"
        spellcheck="false"
        @focus="emit('open')"
      />
      <datalist :id="'ids-' + profile.id">
        <option
          v-for="id in new Set([
            ...(grant?.models ?? []),
            ...(catalog?.models ?? []).filter(m => m.available).map(m => m.id),
          ])"
          :key="id"
          :value="id"
        />
      </datalist>
      <small>{{ t("ai.manual") }}</small>
    </label>
    <label>{{ t("ai.revision") }}<input v-model="profile.modelRevision" /></label>
    <label
      >{{ t("ai.daily")
      }}<input
        v-model.number="profile.daily"
        type="number"
        min="0"
        :max="profile.operation === 'decisions' ? 1000 : 10000000"
    /></label>
    <label v-for="key in numbers[profile.operation]" :key="key"
      >{{ t("ai.fields." + key)
      }}<span
        v-if="key === 'threshold' && profile.operation === 'embeddings' && minScore != null && minScore >= 0"
        class="block rounded bg-muted px-3 py-2"
        >{{ minScore }} · {{ t("ai.locked") }}</span
      ><input
        v-else
        :value="profile[key as keyof AiProfile]"
        type="number"
        min="0"
        :step="['threshold', 'temperature'].includes(key) ? 0.01 : 1"
        @input="change(key, $event)"
    /></label>
    <label v-for="key in flags[profile.operation]" :key="key" class="flex items-center gap-2"
      ><input :checked="!!profile[key as keyof AiProfile]" type="checkbox" @change="change(key, $event)" />{{
        t("ai.fields." + key)
      }}</label
    >
    <template v-if="profile.operation === 'embeddings'">
      <label v-for="key in ['queryPrefix', 'queryTask', 'documentTask']" :key="key"
        >{{ t("ai.fields." + key) }}<input :value="profile[key as keyof AiProfile]" @input="change(key, $event)"
      /></label>
    </template>
    <template v-if="['responses', 'chat/completions'].includes(profile.operation)">
      <label
        >{{ t("ai.output")
        }}<select v-model="profile.outputMode">
          <option>json_schema</option>
          <option>json_object</option>
        </select></label
      >
      <label
        >{{ t("ai.reasoning")
        }}<select v-model="profile.reasoning">
          <option value="">{{ t("ai.default") }}</option>
          <option>low</option>
          <option>medium</option>
          <option>high</option>
        </select></label
      >
    </template>
    <label v-if="grant?.extensions?.[profile.operation]" class="sm:col-span-2"
      >{{ t("ai.extensions")
      }}<textarea v-model="profile.extensions" rows="3" spellcheck="false" class="font-mono" /><small>{{
        Object.keys(grant.extensions[profile.operation] ?? {}).join(", ")
      }}</small></label
    >
  </div>
</template>
