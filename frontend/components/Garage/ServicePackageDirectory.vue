<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { searchServiceOperations } from "~/lib/garage-service";
  import type { ServiceOperation, ServicePackageStep, ServicePackageView } from "~/lib/api/types/data-contracts";

  const props = defineProps<{ groupId: string; operations: ServiceOperation[] }>();
  const { t } = useI18n();
  const { operationLabel } = useServiceOperationLabels();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  const packages = ref<ServicePackageView[]>([]);
  const selected = ref("");
  const name = ref("");
  const retired = ref(false);
  const kinds = ref<string[]>([]);
  const steps = ref<(ServicePackageStep & { id: string })[]>([]);
  const query = ref("");
  const operation = ref("");
  const requestKey = ref(crypto.randomUUID());
  const error = ref("");
  const busy = ref(false);
  const selectedPackage = computed(() => packages.value.find(item => item.id === selected.value));
  function packageLabel(operation: ServiceOperation) {
    return operationLabel(operation, { labelVariant: kinds.value.length === 1 ? kinds.value[0] : undefined });
  }
  function stepOperationLabel(key: string) {
    const operation = props.operations.find(item => item.key === key);
    return operation ? packageLabel(operation) : key;
  }
  const search = computed(() =>
    searchServiceOperations(
      props.operations.filter(item => !item.retired),
      query.value,
      packageLabel
    )
  );

  watch(
    current,
    async (allowed, _, onCleanup) => {
      if (!allowed) return;
      const controller = new AbortController();
      onCleanup(() => controller.abort());
      const result = await api.garage.servicePackages(props.groupId, controller.signal);
      if (!current.value || controller.signal.aborted) return;
      if (result.error) error.value = t("service_log.load_error");
      else packages.value = result.data;
    },
    { immediate: true }
  );

  function load() {
    const entry = selectedPackage.value;
    name.value = entry?.name ?? "";
    retired.value = entry?.retired ?? false;
    kinds.value = [...(entry?.kinds ?? [])];
    steps.value = (entry?.steps ?? []).map(step => ({ ...step, id: crypto.randomUUID() }));
    error.value = "";
  }

  function append() {
    if (!operation.value || steps.value.length >= 25) return;
    steps.value.push({
      id: crypto.randomUUID(),
      operation: operation.value,
      position: "",
      label: "",
      quantity: 1,
      optional: false,
    });
    operation.value = "";
  }

  function move(index: number, offset: number) {
    const [step] = steps.value.splice(index, 1);
    if (step) steps.value.splice(index + offset, 0, step);
  }

  watch(
    [name, retired, kinds, steps],
    () => {
      requestKey.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );

  async function save() {
    if (!current.value || busy.value || !name.value.trim() || !steps.value.length) return;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.garage.saveServicePackage(props.groupId, selected.value || undefined, {
        name: name.value,
        retired: retired.value,
        kinds: kinds.value,
        steps: steps.value.map(({ operation, position, label, quantity, optional }) => ({
          operation,
          position,
          label,
          quantity,
          optional,
        })),
        expectedRevision: selectedPackage.value?.revision ?? 0,
        requestKey: requestKey.value,
      });
      if (!current.value) return;
      if (result.error) {
        error.value = (result.data as { error?: string })?.error || t("service_log.save_error");
        return;
      }
      packages.value = [...packages.value.filter(item => item.id !== result.data.id), result.data];
      selected.value = result.data.id;
      load();
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <fieldset :disabled="!current || busy" class="space-y-3">
    <label class="grid gap-1">
      {{ t("service_log.service_package") }}
      <select v-model="selected" class="rounded border bg-background p-2" @change="load">
        <option value="">{{ t("service_log.new_package") }}</option>
        <option v-for="item in packages.filter(entry => entry.custom)" :key="item.id" :value="item.id">
          {{ item.name }}{{ item.retired ? ` (${t("service_log.retired")})` : "" }}
        </option>
      </select>
    </label>
    <label class="grid gap-1">
      {{ t("service_log.name") }}
      <input v-model="name" class="rounded border bg-background p-2" maxlength="200" />
    </label>
    <fieldset class="flex flex-wrap gap-3">
      <legend>{{ t("service_log.package_vehicle_kinds") }}</legend>
      <label v-for="kind in ['automobile', 'motorcycle', 'bicycle']" :key="kind" class="flex items-center gap-1">
        <input v-model="kinds" type="checkbox" :value="kind" />{{ t(`service_log.package_kind.${kind}`) }}
      </label>
    </fieldset>
    <label class="flex items-center gap-2">
      <input v-model="retired" type="checkbox" />{{ t("service_log.retired") }}
    </label>
    <fieldset v-for="(step, index) in steps" :key="step.id" class="space-y-2 rounded border p-2">
      <legend class="px-1">{{ index + 1 }}. {{ stepOperationLabel(step.operation) }}</legend>
      <div class="grid gap-2 sm:grid-cols-3">
        <label class="grid gap-1">
          {{ t("service_log.name") }}
          <input v-model="step.label" maxlength="200" class="min-w-0 rounded border bg-background p-2" />
        </label>
        <label class="grid gap-1">
          {{ t("service_log.position") }}
          <input v-model="step.position" maxlength="100" class="min-w-0 rounded border bg-background p-2" />
        </label>
        <label class="grid gap-1">
          {{ t("service_log.package_quantity") }}
          <input
            v-model.number="step.quantity"
            type="number"
            min="1"
            max="25"
            class="min-w-0 rounded border bg-background p-2"
          />
        </label>
      </div>
      <label class="flex items-center gap-2">
        <input v-model="step.optional" type="checkbox" />{{ t("service_log.package_optional") }}
      </label>
      <div class="flex flex-wrap gap-2">
        <Button type="button" variant="outline" size="sm" :disabled="index === 0" @click="move(index, -1)">{{
          t("service_log.move_up")
        }}</Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          :disabled="index + 1 === steps.length"
          @click="move(index, 1)"
          >{{ t("service_log.move_down") }}</Button
        >
        <Button type="button" variant="outline" size="sm" @click="steps.splice(index, 1)">{{
          t("service_log.remove_line")
        }}</Button>
      </div>
    </fieldset>
    <label class="grid gap-1">
      {{ t("service_log.search_operations") }}
      <input v-model="query" type="search" class="rounded border bg-background p-2" />
    </label>
    <label class="grid gap-1">
      {{ t("service_log.operation") }}
      <select v-model="operation" class="rounded border bg-background p-2">
        <option value="">{{ t("service_log.choose") }}</option>
        <option v-for="item in search" :key="item.key" :value="item.key">{{ packageLabel(item) }}</option>
      </select>
    </label>
    <div class="flex flex-wrap gap-2">
      <Button type="button" variant="outline" :disabled="!operation || steps.length >= 25" @click="append">{{
        t("service_log.add_line")
      }}</Button>
      <Button type="button" :disabled="!name.trim() || !steps.length" @click="save">{{
        t("service_log.save_package")
      }}</Button>
    </div>
    <p v-if="error" role="alert" class="text-destructive">{{ error }}</p>
  </fieldset>
</template>
