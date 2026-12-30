<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import type { AiProfile, AiConnection, AiDestination, AiDescriptor, AiCatalog } from "~/lib/api/types/data-contracts";
  const emit = defineEmits<{ open: [] }>();
  const profile = defineModel<AiProfile>({ required: true });
  const props = defineProps<{
    connections: AiConnection[];
    /** Connections that are turned off or disabled. */
    stopped?: string[];
    destinations: AiDestination[];
    providers: AiDescriptor[];
    catalog?: AiCatalog;
    minScore?: number;
  }>();
  const { t, te } = useI18n();
  const use = (op: string) => (te("ai.operations." + op) ? t("ai.operations." + op) : op);
  const hint = (key: string) => (te("ai.hints." + key) ? t("ai.hints." + key) : "");
  const adapter = computed(() =>
    props.destinations.find(d => d.id === props.connections.find(c => c.id === profile.value.connection)?.provider)
  );
  const descriptor = computed(() => props.providers.find(p => p.id === adapter.value?.provider));
  // What the provider documents for this exact model ID. Any other ID is
  // limited only by what its test shows.
  const documented = computed(() => descriptor.value?.models?.[profile.value.model]);
  const operations = computed(
    () =>
      descriptor.value?.operations?.filter(
        o => !["models", "joint", "cross-modal"].includes(o) && (!documented.value || documented.value.includes(o))
      ) ?? []
  );
  const formats = computed(() => descriptor.value?.formats?.[profile.value.operation] ?? []);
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
    responses: ["vision"],
    "chat/completions": ["vision"],
  };
  const capability: Record<string, string> = { crossModal: "cross-modal", joint: "joint" };
  const offered = computed(() =>
    (flags[profile.value.operation] ?? []).filter(
      key => !documented.value || !capability[key] || documented.value.includes(capability[key])
    )
  );
  // A request format other than the default has no field for a task.
  function format(value: string) {
    const { queryTask: _query, documentTask: _document, format: _format, ...rest } = profile.value;
    profile.value = (value ? { ...rest, format: value } : { ...profile.value, format: undefined }) as AiProfile;
  }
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
    set(key, el.type === "number" ? (el.value ? el.valueAsNumber : undefined) : el.value);
  }
  function set(key: string, next: string | number | boolean | undefined) {
    profile.value = { ...profile.value, [key]: next };
  }
</script>
<template>
  <div class="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2">
    <label>{{ t("ai.fields.name") }}<input v-model="profile.name" required maxlength="256" data-field="name" /></label>
    <label
      >{{ t("ai.connection")
      }}<FormSelect
        v-model="profile.connection"
        :options="
          connections.map(c => ({
            value: c.id,
            label: stopped?.includes(c.id) ? t('ai.connection_off', { name: c.name }) : c.name,
          }))
        "
        @change="operation('')"
    /></label>
    <label
      >{{ t("ai.operation")
      }}<FormSelect
        :model-value="profile.operation"
        :options="[
          { value: '', label: t('ai.choose'), disabled: true },
          ...(automatic ? [{ value: 'auto', label: t('ai.auto_operation', { operation: use(automatic) }) }] : []),
          ...operations.map(op => ({ value: op, label: use(op) })),
        ]"
        @update:model-value="operation($event)"
      /><small>{{ t("ai.operation_help") }}</small></label
    >
    <label
      >{{ t("ai.model")
      }}<input
        v-model="profile.model"
        :list="'ids-' + profile.id"
        required
        autocomplete="off"
        spellcheck="false"
        maxlength="256"
        data-field="model"
        @focus="emit('open')"
      />
      <datalist :id="'ids-' + profile.id">
        <option
          v-for="id in new Set([...(catalog?.models ?? []).filter(m => m.available).map(m => m.id)])"
          :key="id"
          :value="id"
        />
      </datalist>
      <small v-if="catalog?.models.some(m => m.available)">{{ t("ai.manual") }}</small>
      <small v-else data-ai-no-models>{{ t("ai.no_model_list") }}</small>
    </label>
    <label
      >{{ t("ai.daily")
      }}<input
        v-model.number="profile.daily"
        type="number"
        min="0"
        :max="profile.operation === 'decisions' ? 1000 : 10000000"
        data-field="daily"
      /><small>{{
        t("ai.hints.daily", { max: (profile.operation === "decisions" ? 1000 : 10000000).toLocaleString() })
      }}</small></label
    >
    <div v-if="profile.operation" class="border-t pt-3 sm:col-span-2" data-ai-fine-tuning>
      <h4 class="text-sm font-semibold">{{ t("ai.fine_tuning") }}</h4>
      <small>{{ t("ai.fine_tuning_help") }}</small>
    </div>
    <label v-if="profile.operation"
      >{{ t("ai.revision")
      }}<input v-model="profile.modelRevision" maxlength="256" data-field="modelRevision" /><small>{{
        t("ai.hints.modelRevision")
      }}</small></label
    >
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
        :placeholder="key === 'temperature' ? t('ai.default') : undefined"
        :data-field="key"
        @input="change(key, $event)"
      /><small v-if="hint(key)">{{ hint(key) }}</small></label
    >
    <label v-if="formats.length"
      >{{ t("ai.format")
      }}<FormSelect
        :model-value="profile.format ?? ''"
        data-field="format"
        :options="[
          { value: '', label: t('ai.formats.default') },
          ...formats.map(f => ({ value: f, label: t('ai.formats.' + f) })),
        ]"
        @update:model-value="format($event)"
      />
      <small>{{ t("ai.format_help") }}</small></label
    >
    <label v-for="key in offered" :key="key" class="flex flex-wrap items-center gap-2"
      ><Checkbox :model-value="!!profile[key as keyof AiProfile]" @update:model-value="set(key, $event === true)" />{{
        t("ai.fields." + key)
      }}<small v-if="hint(key)" class="basis-full">{{ hint(key) }}</small></label
    >
    <small v-if="profile.operation === 'image'" class="sm:col-span-2">{{ t("ai.image_note") }}</small>
    <template v-if="profile.operation === 'embeddings'">
      <label v-for="key in profile.format ? ['queryPrefix'] : ['queryPrefix', 'queryTask', 'documentTask']" :key="key"
        >{{ t("ai.fields." + key)
        }}<input :value="profile[key as keyof AiProfile]" :data-field="key" @input="change(key, $event)" /><small
          v-if="hint(key)"
          >{{ hint(key) }}</small
        ></label
      >
    </template>
    <template v-if="['responses', 'chat/completions'].includes(profile.operation)">
      <label
        >{{ t("ai.output")
        }}<FormSelect
          v-model="profile.outputMode"
          :options="[
            { value: 'json_schema', label: t('ai.output_modes.json_schema') },
            { value: 'json_object', label: t('ai.output_modes.json_object') },
          ]"
        /><small>{{ t("ai.hints.outputMode") }}</small></label
      >
      <label
        >{{ t("ai.reasoning")
        }}<FormSelect
          :model-value="profile.reasoning ?? ''"
          :options="[
            { value: '', label: t('ai.default') },
            { value: 'low', label: t('ai.effort.low') },
            { value: 'medium', label: t('ai.effort.medium') },
            { value: 'high', label: t('ai.effort.high') },
          ]"
          @update:model-value="set('reasoning', $event || undefined)"
        /><small>{{ t("ai.hints.reasoning") }}</small></label
      >
    </template>
  </div>
</template>
