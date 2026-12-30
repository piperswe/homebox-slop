<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import ServicePackageDirectory from "~/components/Garage/ServicePackageDirectory.vue";
  import { Button } from "~/components/ui/button";
  import type {
    GarageServiceField,
    ServiceOperation,
    ServiceProvider,
    ServiceRole,
  } from "~/lib/api/types/data-contracts";
  import { withReason } from "~/lib/request-error";

  const props = defineProps<{
    itemId: string;
    groupId: string;
    providers: ServiceProvider[];
    roles: ServiceRole[];
    operations: ServiceOperation[];
  }>();
  const emit = defineEmits<{ close: []; saved: [] }>();
  const { t } = useI18n();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  const section = ref<"providers" | "roles" | "catalog" | "packages">("providers");
  const currentProvider = ref("");
  const currentRole = ref("");
  const currentOperation = ref("");
  const name = ref("");
  const contact = ref("");
  const location = ref("");
  const notes = ref("");
  const diy = ref(false);
  const retired = ref(false);
  const component = ref("");
  const position = ref("");
  const operationKey = ref("");
  const effect = ref("inspection_recorded");
  const fields = ref<(GarageServiceField & { optionsText: string })[]>([]);
  const busy = ref(false);
  const error = ref("");
  const provider = computed(() => props.providers.find(p => p.id === currentProvider.value));
  const role = computed(() => props.roles.find(r => r.id === currentRole.value));
  const operation = computed(() => props.operations.find(o => o.key === currentOperation.value && o.custom));
  const components = computed(() => [...new Set(props.operations.map(o => o.component))].sort());
  const positions = computed(() => [
    ...new Set(props.operations.filter(o => o.component === component.value).flatMap(o => o.positions ?? [])),
  ]);
  const requestKey = ref(crypto.randomUUID());
  const effectActions: Record<string, string> = {
    inspection_recorded: "inspect",
    component_replaced: "replace",
    component_rebuilt: "rebuild",
    repair_completed: "repair",
    adjustment_completed: "adjust",
    lubrication_completed: "lubricate",
    fluid_exchanged: "replace",
    fluid_added: "top_up",
    test_recorded: "test",
    component_service_completed: "service",
  };

  const effectOptions = computed(() => [
    ...new Set([...Object.keys(effectActions), operation.value?.effect].filter((value): value is string => !!value)),
  ]);
  let mounted = true;
  onBeforeUnmount(() => {
    mounted = false;
  });

  function load() {
    error.value = "";
    name.value = provider.value?.name ?? role.value?.name ?? operation.value?.label ?? "";
    contact.value = provider.value?.contact ?? "";
    location.value = provider.value?.location ?? "";
    notes.value = provider.value?.notes ?? "";
    diy.value = provider.value?.diy ?? false;
    retired.value = provider.value?.retired ?? role.value?.retired ?? operation.value?.retired ?? false;
    component.value = role.value?.component ?? operation.value?.component ?? "";
    position.value = role.value?.position ?? "";
    operationKey.value = operation.value?.key.replace(/^custom\./, "") ?? "";
    effect.value = operation.value?.effect ?? "inspection_recorded";
    fields.value = (operation.value?.fields ?? []).map(field => ({
      ...field,
      optionsText: (field.type === "enum" ? field.choices : field.units)?.join(", ") ?? "",
    }));
  }

  function switchSection(next: typeof section.value) {
    if (next === section.value || busy.value) return;
    section.value = next;
    currentProvider.value = "";
    currentRole.value = "";
    currentOperation.value = "";
    load();
  }

  async function save() {
    if (!current.value || busy.value || section.value === "packages") return;
    error.value = "";
    if (
      section.value === "catalog" &&
      (fields.value.length > 25 ||
        fields.value.some(
          field => field.type === "enum" && !field.optionsText.split(",").some(choice => choice.trim())
        ))
    ) {
      error.value = t("service_log.invalid_operation_fields");
      return;
    }
    const group = props.groupId;
    const item = props.itemId;
    const active = () => mounted && current.value && group === props.groupId && item === props.itemId;
    busy.value = true;
    try {
      const request = { requestKey: requestKey.value, retired: retired.value };
      const result =
        section.value === "providers"
          ? await api.garage.saveServiceProvider(props.groupId, provider.value?.id, {
              ...request,
              expectedRevision: provider.value?.revision ?? 0,
              name: name.value,
              contact: contact.value,
              location: location.value,
              notes: notes.value,
              diy: diy.value,
            })
          : section.value === "roles"
            ? await api.garage.saveEquipmentRole(props.groupId, props.itemId, role.value?.id, {
                ...request,
                expectedRevision: role.value?.revision ?? 0,
                name: name.value,
                component: component.value,
                position: position.value,
              })
            : await api.garage.saveServiceOperation(props.groupId, {
                ...request,
                expectedRevision: operation.value?.revision ?? 0,
                definition: {
                  key: "custom." + operationKey.value,
                  revision: operation.value?.revision ?? 0,
                  label: name.value,
                  action:
                    operation.value?.effect === effect.value
                      ? operation.value.action
                      : (effectActions[effect.value] ?? "service"),
                  effect: effect.value,
                  component: component.value,
                  category: operation.value?.category ?? "custom",
                  positions: operation.value?.positions ?? undefined,
                  kinds: operation.value?.kinds ?? undefined,
                  fields: fields.value.map(({ optionsText, ...field }) => {
                    const options = optionsText
                      .split(",")
                      .map(v => v.trim())
                      .filter(Boolean);
                    return {
                      ...field,
                      choices: field.type === "enum" ? options : undefined,
                      units: ["number", "integer"].includes(field.type) ? options : undefined,
                    };
                  }),
                },
              });
      if (!active()) return;
      if (result.error) error.value = withReason(t("service_log.save_error"), result.data);
      else emit("saved");
    } catch {
      if (active()) error.value = t("service_log.save_error");
    } finally {
      busy.value = false;
    }
  }

  watch(
    [name, contact, location, notes, diy, retired, component, position, operationKey, effect, fields],
    () => {
      requestKey.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );
</script>

<template>
  <form class="space-y-4 rounded border p-4" @submit.prevent="save">
    <div class="flex flex-wrap gap-2">
      <Button
        v-for="tab in ['providers', 'roles', 'catalog', 'packages'] as const"
        :key="tab"
        type="button"
        size="sm"
        :variant="section === tab ? 'default' : 'outline'"
        :aria-pressed="section === tab"
        :disabled="busy"
        @click="switchSection(tab)"
        >{{ t(`service_log.directory_tabs.${tab}`) }}</Button
      >
    </div>
    <template v-if="section === 'packages'">
      <ServicePackageDirectory :group-id="groupId" :operations="operations" />
      <Button type="button" variant="ghost" @click="emit('close')">{{ t("service_log.cancel") }}</Button>
    </template>
    <fieldset v-else class="space-y-3" :disabled="!current || busy">
      <label v-if="section === 'providers'" class="grid gap-1"
        >{{ t("service_log.provider") }}
        <FormSelect
          v-model="currentProvider"
          :options="[
            { value: '', label: t('service_log.new_provider') },
            ...providers.map(item => ({ value: item.id, label: item.name })),
          ]"
          @change="load()"
        />
      </label>
      <label v-if="section === 'roles'" class="grid gap-1"
        >{{ t("service_log.role") }}
        <FormSelect
          v-model="currentRole"
          :options="[
            { value: '', label: t('service_log.new_role') },
            ...roles.map(item => ({ value: item.id, label: item.name })),
          ]"
          @change="load()"
        />
      </label>
      <label v-if="section === 'catalog'" class="grid gap-1"
        >{{ t("service_log.operation") }}
        <FormSelect
          v-model="currentOperation"
          :options="[
            { value: '', label: t('service_log.new_operation') },
            ...operations.filter(o => o.custom).map(item => ({ value: item.key, label: item.label })),
          ]"
          @change="load()"
        />
      </label>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="grid gap-1"
          >{{ t("service_log.name") }}<input v-model="name" class="form-field" required maxlength="200"
        /></label>
        <template v-if="section === 'providers'">
          <label class="grid gap-1"
            >{{ t("service_log.contact") }}<input v-model="contact" class="form-field" maxlength="500"
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.location") }}<input v-model="location" class="form-field" maxlength="500"
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.notes") }}<textarea v-model="notes" class="form-field" maxlength="2500" />
          </label>
          <label class="flex items-center gap-2"><Checkbox v-model="diy" />{{ t("service_log.diy") }}</label>
        </template>
        <label v-else class="grid gap-1"
          >{{ t("service_log.component") }}
          <input v-model="component" list="garage-service-components" class="form-field" required :disabled="!!role" />
          <datalist id="garage-service-components">
            <option v-for="value in components" :key="value" :value="value" />
          </datalist>
        </label>
        <label v-if="section === 'roles'" class="grid gap-1"
          >{{ t("service_log.position") }}
          <input v-model="position" list="garage-service-positions" class="form-field" :disabled="!!role" />
          <datalist id="garage-service-positions">
            <option v-for="value in positions" :key="value" :value="value" />
          </datalist>
        </label>
        <template v-if="section === 'catalog'">
          <label class="grid gap-1"
            >{{ t("service_log.operation_key")
            }}<input
              v-model="operationKey"
              class="form-field"
              required
              :disabled="!!operation"
              pattern="[a-z][a-z0-9_.-]*"
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.effect") }}
            <FormSelect
              v-model="effect"
              :options="effectOptions.map(value => ({ value: value, label: value.replaceAll('_', ' ') }))"
            />
          </label>
        </template>
      </div>
      <div v-if="section === 'catalog'" class="space-y-2">
        <fieldset
          v-for="(field, index) in fields"
          :key="index"
          class="grid min-w-0 gap-2 rounded border p-2 sm:grid-cols-2"
        >
          <label class="grid gap-1"
            >{{ t("service_log.field_key")
            }}<input v-model="field.id" class="form-field" required pattern="[a-z][a-z0-9_.-]*"
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.name") }}<input v-model="field.label" class="form-field" required
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.field_type") }}
            <FormSelect
              v-model="field.type"
              :options="
                ['text', 'number', 'integer', 'date', 'enum', 'boolean'].map(type => ({ value: type, label: type }))
              "
            />
          </label>
          <label v-if="['enum', 'number', 'integer'].includes(field.type)" class="grid gap-1"
            >{{ t("service_log.field_options") }}<input v-model="field.optionsText" class="form-field"
          /></label>
          <label class="flex items-center gap-2"
            ><Checkbox v-model="field.required" />{{ t("service_log.required") }}</label
          >
          <Button type="button" size="sm" variant="outline" @click="fields.splice(index, 1)">{{
            t("service_log.remove_field")
          }}</Button>
        </fieldset>
        <Button
          type="button"
          size="sm"
          variant="outline"
          :disabled="fields.length >= 25"
          @click="fields.push({ id: '', label: '', type: 'text', optionsText: '' })"
          >{{ t("service_log.add_field") }}</Button
        >
      </div>
      <label class="flex items-center gap-2"><Checkbox v-model="retired" />{{ t("service_log.retired") }}</label>
      <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <div class="flex gap-2">
        <Button v-write-guard type="submit">{{ t("service_log.save") }}</Button>
        <Button type="button" variant="ghost" @click="emit('close')">{{ t("service_log.cancel") }}</Button>
      </div>
    </fieldset>
  </form>
</template>
