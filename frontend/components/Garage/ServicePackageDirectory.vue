<script setup lang="ts">
  import { toggled } from "~/lib/form-select";
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { searchServiceOperations } from "~/lib/garage-service";
  import type { ServiceOperation, ServicePackageStep, ServicePackageView } from "~/lib/api/types/data-contracts";
  import { withReason } from "~/lib/request-error";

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
  const listError = ref(false);
  const listLoading = ref(false);
  const expectedRevision = ref(0);
  let listRequest: AbortController | undefined;
  let generation = 0;
  let resetting = false;
  let dirty = false;
  let originalKinds: string[] = [];
  let originalSteps = new Map<string, ServicePackageStep>();
  function operationApplies(operation: ServiceOperation) {
    return (
      !operation.retired &&
      (!operation.kinds?.length ||
        (kinds.value.length > 0 && kinds.value.every(kind => operation.kinds?.includes(kind))))
    );
  }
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
    searchServiceOperations(props.operations.filter(operationApplies), query.value, packageLabel)
  );

  const validSteps = computed(
    () =>
      steps.value.length > 0 &&
      steps.value.length <= 25 &&
      steps.value.every(step => Number.isInteger(step.quantity) && step.quantity >= 1 && step.quantity <= 25) &&
      steps.value.reduce((sum, step) => sum + step.quantity, 0) <= 100
  );

  async function reload() {
    listRequest?.abort();
    if (!current.value) return;
    const group = props.groupId;
    const scope = generation;
    const controller = new AbortController();
    listRequest = controller;
    listError.value = false;
    listLoading.value = true;
    const active = () =>
      scope === generation &&
      group === props.groupId &&
      current.value &&
      listRequest === controller &&
      !controller.signal.aborted;
    try {
      const result = await api.garage.servicePackages(group, controller.signal);
      if (!active()) return;
      if (result.error) listError.value = true;
      else {
        packages.value = result.data;
        if (!dirty && !busy.value) load();
      }
    } catch {
      if (active()) listError.value = true;
    } finally {
      if (active()) listLoading.value = false;
    }
  }

  watch(
    [tenant, session, readOnly, () => props.groupId],
    () => {
      generation++;
      listRequest?.abort();
      listLoading.value = false;
      listError.value = false;
      busy.value = false;
      packages.value = [];
      selected.value = "";
      load();
      void reload();
    },
    { immediate: true, flush: "sync" }
  );

  onBeforeUnmount(() => {
    generation++;
    listRequest?.abort();
  });

  function load() {
    resetting = true;
    const entry = selectedPackage.value;
    expectedRevision.value = entry?.revision ?? 0;
    name.value = entry?.name ?? "";
    retired.value = entry?.retired ?? false;
    originalKinds = [...(entry?.kinds ?? [])];
    kinds.value = [...originalKinds];
    steps.value = (entry?.steps ?? []).map(step => ({ ...step, id: crypto.randomUUID() }));
    originalSteps = new Map(steps.value.map(step => [step.id, packageStep(step)]));
    requestKey.value = crypto.randomUUID();
    dirty = false;
    error.value = "";
    resetting = false;
  }

  watch(
    search,
    items => {
      if (operation.value && !items.some(item => item.key === operation.value)) operation.value = "";
    },
    { flush: "sync" }
  );

  function append() {
    if (!search.value.some(item => item.key === operation.value) || steps.value.length >= 25) return;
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
      if (resetting) return;
      dirty = true;
      requestKey.value = crypto.randomUUID();
    },
    { deep: true, flush: "sync" }
  );

  function packageStep({ operation, position, label, quantity, optional }: ServicePackageStep): ServicePackageStep {
    return { operation, position, label, quantity, optional };
  }

  function isUnchanged(step: ServicePackageStep & { id: string }) {
    const original = originalSteps.get(step.id);
    return original && JSON.stringify(original) === JSON.stringify(packageStep(step));
  }

  async function save() {
    if (!current.value || busy.value || !name.value.trim()) return;
    const kindsUnchanged =
      kinds.value.length === originalKinds.length && kinds.value.every(kind => originalKinds.includes(kind));
    if (
      !validSteps.value ||
      steps.value.some(step => {
        const operation = props.operations.find(option => option.key === step.operation);
        if (operation && operationApplies(operation)) return false;
        return !(isUnchanged(step) && (!operation || operation.retired || kindsUnchanged));
      })
    ) {
      error.value = t("service_log.invalid_package_steps");
      return;
    }
    const group = props.groupId;
    const scope = generation;
    const active = () => scope === generation && group === props.groupId && current.value;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.garage.saveServicePackage(props.groupId, selected.value || undefined, {
        name: name.value,
        retired: retired.value,
        kinds: kinds.value,
        steps: steps.value.map(packageStep),
        expectedRevision: expectedRevision.value,
        requestKey: requestKey.value,
      });
      if (!active()) return;
      if (result.error) {
        error.value = withReason(t("service_log.save_error"), result.data);
        return;
      }
      listRequest?.abort();
      listLoading.value = false;
      listError.value = false;
      packages.value = [...packages.value.filter(item => item.id !== result.data.id), result.data];
      selected.value = result.data.id;
      load();
    } catch {
      if (active()) error.value = t("service_log.save_error");
    } finally {
      if (active()) busy.value = false;
    }
  }
</script>

<template>
  <fieldset :disabled="!current || busy" class="space-y-3">
    <p v-if="listLoading" role="status">{{ t("global.loading") }}</p>
    <p v-if="listError" role="alert" class="text-destructive">
      {{ t("service_log.load_error") }}
      <Button type="button" size="sm" variant="ghost" @click="reload">{{ t("components.overview.retry") }}</Button>
    </p>
    <label class="grid gap-1">
      {{ t("service_log.service_package") }}
      <FormSelect
        v-model="selected"
        :options="[
          { value: '', label: t('service_log.new_package') },
          ...packages
            .filter(entry => entry.custom)
            .map(item => ({
              value: item.id,
              label: `${item.name}${item.retired ? ` (${t('service_log.retired')})` : ''}`,
            })),
        ]"
        @change="load()"
      />
    </label>
    <label class="grid gap-1">
      {{ t("service_log.name") }}
      <input v-model="name" class="form-field" maxlength="200" />
    </label>
    <fieldset class="flex flex-wrap gap-3">
      <legend>{{ t("service_log.package_vehicle_kinds") }}</legend>
      <label v-for="kind in ['automobile', 'motorcycle', 'bicycle']" :key="kind" class="flex items-center gap-1">
        <Checkbox
          :model-value="kinds.includes(kind)"
          @update:model-value="kinds = toggled(kinds, kind, $event === true)"
        />{{ t(`service_log.package_kind.${kind}`) }}
      </label>
    </fieldset>
    <label class="flex items-center gap-2"> <Checkbox v-model="retired" />{{ t("service_log.retired") }} </label>
    <fieldset v-for="(step, index) in steps" :key="step.id" class="space-y-2 rounded border p-2">
      <legend class="px-1">{{ index + 1 }}. {{ stepOperationLabel(step.operation) }}</legend>
      <div class="grid gap-2 sm:grid-cols-3">
        <label class="grid gap-1">
          {{ t("service_log.name") }}
          <input v-model="step.label" maxlength="200" class="form-field" />
        </label>
        <label class="grid gap-1">
          {{ t("service_log.position") }}
          <input v-model="step.position" maxlength="100" class="form-field" />
        </label>
        <label class="grid gap-1">
          {{ t("service_log.package_quantity") }}
          <input v-model.number="step.quantity" type="number" required min="1" max="25" class="form-field" />
        </label>
      </div>
      <label class="flex items-center gap-2">
        <Checkbox v-model="step.optional" />{{ t("service_log.package_optional") }}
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
      <input v-model="query" type="search" class="form-field" />
    </label>
    <label class="grid gap-1">
      {{ t("service_log.operation") }}
      <FormSelect
        v-model="operation"
        :options="[
          { value: '', label: t('service_log.choose') },
          ...search.map(item => ({ value: item.key, label: packageLabel(item) })),
        ]"
      />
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
