<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import type { AiConnection, AiDestination, AiDescriptor, AiField } from "~/lib/api/types/data-contracts";

  const connection = defineModel<AiConnection>({ required: true });
  const props = defineProps<{
    destination: AiDestination;
    descriptor: AiDescriptor;
    saved: boolean;
    locked: boolean;
    localAllowed: boolean;
  }>();
  const emit = defineEmits<{ credential: [secret: string] }>();
  const { t, te } = useI18n();
  const secret = ref("");
  const supported = ["text", "secret", "url", "number", "boolean", "choice", "multi", "secret-json", "map"];
  const valid = computed(
    () => props.descriptor.ready && props.descriptor.fields.every(f => supported.includes(f.type))
  );
  const values = computed<Record<string, unknown>>(() => ({
    ...connection.value,
  }));
  const visible = computed(() =>
    props.descriptor.fields.filter(f =>
      Object.entries(f.visibleWhen ?? {}).every(([key, val]) => values.value[key] === val)
    )
  );
  function label(f: AiField) {
    return te("ai.fields." + f.key) ? t("ai.fields." + f.key) : f.label;
  }
  function maximum(f: AiField) {
    const k = f.key;
    return k === "attempts" || k === "concurrency" || k === "timeout" ? props.destination[k] : f.max || undefined;
  }
  function update(f: AiField, event: Event) {
    const el = event.target as HTMLInputElement;
    const v = el.value;
    if (f.type === "secret" || f.type === "secret-json") {
      secret.value = v;
      return;
    }
    set(
      f,
      f.type === "number"
        ? el.valueAsNumber
        : f.type === "multi"
          ? v
              .split(/[\n,]/)
              .map(x => x.trim())
              .filter(Boolean)
          : v
    );
  }
  function set(f: AiField, next: string | number | boolean | string[]) {
    if (!Object.hasOwn(connection.value, f.key)) return;
    const updated = { ...connection.value, [f.key]: next };
    if (f.key === "account") updated.endpoint = "https://api.cloudflare.com/client/v4/accounts/" + next + "/ai";
    connection.value = updated;
  }
  function store() {
    const value = secret.value;
    secret.value = "";
    emit("credential", value);
  }
</script>
<template>
  <div v-if="valid" class="grid gap-3 sm:grid-cols-2">
    <div v-if="descriptor.supportsCustomEndpoints" class="sm:col-span-2">
      <label v-if="localAllowed || connection.local" class="flex items-center gap-2"
        ><Checkbox v-model="connection.local" :disabled="locked || !localAllowed" />{{ t("ai.local") }}</label
      >
      <small>{{ t(localAllowed ? "ai.local_help" : "ai.public_help") }}</small>
    </div>
    <label
      v-for="f in visible"
      :key="f.key"
      class="min-w-0"
      :class="{ 'flex items-center gap-2': f.type === 'boolean' }"
    >
      <span>{{ label(f) }}</span>
      <span
        v-if="
          f.lock ||
          (locked && ['endpoint', 'account', 'source'].includes(f.key)) ||
          (f.type === 'choice' && f.choices.length === 1)
        "
        class="block break-all rounded bg-muted px-3 py-2"
        >{{ f.key === "source" ? t("ai.auth_" + connection.source) : values[f.key] }} · {{ t("ai.locked") }}</span
      >
      <template v-else-if="f.type === 'secret' || f.type === 'secret-json'">
        <input
          :value="secret"
          type="password"
          autocomplete="new-password"
          :disabled="!saved"
          @input="update(f, $event)"
        />
        <Button size="sm" variant="outline" type="button" :disabled="!saved || !secret" @click="store">{{
          t(connection.credentialVersion ? "ai.rotate" : "ai.set_key")
        }}</Button>
        <small>{{ t(saved ? "ai.write_only" : "ai.save_first") }}</small>
      </template>
      <Checkbox
        v-else-if="f.type === 'boolean'"
        :model-value="!!values[f.key]"
        @update:model-value="set(f, $event === true)"
      />
      <FormSelect
        v-else-if="f.type === 'choice'"
        :model-value="values[f.key] as string"
        :options="
          f.choices.map(choice => ({ value: choice, label: f.key === 'source' ? t('ai.auth_' + choice) : choice }))
        "
        @update:model-value="set(f, $event)"
      />
      <textarea
        v-else-if="f.type === 'multi' || f.type === 'map'"
        :value="Array.isArray(values[f.key]) ? (values[f.key] as string[]).join(', ') : (values[f.key] as string)"
        rows="2"
        @change="update(f, $event)"
      />
      <input
        v-else
        :value="values[f.key]"
        :type="f.type"
        :min="f.min"
        :max="maximum(f)"
        :required="f.required"
        :maxlength="f.type === 'text' ? f.max : undefined"
        @input="update(f, $event)"
      />
    </label>
  </div>
  <p v-else role="alert">{{ t("ai.unsupported") }}</p>
</template>
