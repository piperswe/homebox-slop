<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import ServicePackageDirectory from "~/components/Garage/ServicePackageDirectory.vue";
  import { Button } from "~/components/ui/button";
  import type {
    GarageServiceField,
    ServiceOperation,
    ServiceProvider,
    ServiceRole,
  } from "~/lib/api/types/data-contracts";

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
      if (result.error) error.value = (result.data as { error?: string })?.error || t("service_log.save_error");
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
        <select
          v-model="currentProvider"
          class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
          @change="load"
        >
          <option value="">{{ t("service_log.new_provider") }}</option>
          <option v-for="item in providers" :key="item.id" :value="item.id">{{ item.name }}</option>
        </select>
      </label>
      <label v-if="section === 'roles'" class="grid gap-1"
        >{{ t("service_log.role") }}
        <select
          v-model="currentRole"
          class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
          @change="load"
        >
          <option value="">{{ t("service_log.new_role") }}</option>
          <option v-for="item in roles" :key="item.id" :value="item.id">{{ item.name }}</option>
        </select>
      </label>
      <label v-if="section === 'catalog'" class="grid gap-1"
        >{{ t("service_log.operation") }}
        <select
          v-model="currentOperation"
          class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
          @change="load"
        >
          <option value="">{{ t("service_log.new_operation") }}</option>
          <option v-for="item in operations.filter(o => o.custom)" :key="item.key" :value="item.key">
            {{ item.label }}
          </option>
        </select>
      </label>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="grid gap-1"
          >{{ t("service_log.name")
          }}<input
            v-model="name"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            required
            maxlength="200"
        /></label>
        <template v-if="section === 'providers'">
          <label class="grid gap-1"
            >{{ t("service_log.contact")
            }}<input
              v-model="contact"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              maxlength="500"
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.location")
            }}<input
              v-model="location"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              maxlength="500"
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.notes")
            }}<textarea
              v-model="notes"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              maxlength="2500"
            />
          </label>
          <label class="flex items-center gap-2"
            ><input v-model="diy" type="checkbox" />{{ t("service_log.diy") }}</label
          >
        </template>
        <label v-else class="grid gap-1"
          >{{ t("service_log.component") }}
          <input
            v-model="component"
            list="garage-service-components"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            required
            :disabled="!!role"
          />
          <datalist id="garage-service-components">
            <option v-for="value in components" :key="value" :value="value" />
          </datalist>
        </label>
        <label v-if="section === 'roles'" class="grid gap-1"
          >{{ t("service_log.position") }}
          <input
            v-model="position"
            list="garage-service-positions"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            :disabled="!!role"
          />
          <datalist id="garage-service-positions">
            <option v-for="value in positions" :key="value" :value="value" />
          </datalist>
        </label>
        <template v-if="section === 'catalog'">
          <label class="grid gap-1"
            >{{ t("service_log.operation_key")
            }}<input
              v-model="operationKey"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              required
              :disabled="!!operation"
              pattern="[a-z][a-z0-9_.-]*"
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.effect") }}
            <select v-model="effect" class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground">
              <option v-for="value in effectOptions" :key="value" :value="value">
                {{ value.replaceAll("_", " ") }}
              </option>
            </select>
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
            }}<input
              v-model="field.id"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              required
              pattern="[a-z][a-z0-9_.-]*"
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.name")
            }}<input
              v-model="field.label"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              required
          /></label>
          <label class="grid gap-1"
            >{{ t("service_log.field_type") }}
            <select
              v-model="field.type"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            >
              <option v-for="type in ['text', 'number', 'integer', 'date', 'enum', 'boolean']" :key="type">
                {{ type }}
              </option>
            </select>
          </label>
          <label v-if="['enum', 'number', 'integer'].includes(field.type)" class="grid gap-1"
            >{{ t("service_log.field_options")
            }}<input
              v-model="field.optionsText"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
          /></label>
          <label class="flex items-center gap-2"
            ><input v-model="field.required" type="checkbox" />{{ t("service_log.required") }}</label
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
      <label class="flex items-center gap-2"
        ><input v-model="retired" type="checkbox" />{{ t("service_log.retired") }}</label
      >
      <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
      <div class="flex gap-2">
        <Button v-write-guard type="submit">{{ t("service_log.save") }}</Button>
        <Button type="button" variant="ghost" @click="emit('close')">{{ t("service_log.cancel") }}</Button>
      </div>
    </fieldset>
  </form>
</template>
