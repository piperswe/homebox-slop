<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import ServicePartsFields from "~/components/Garage/ServicePartsFields.vue";
  import { serviceLinePriceFields, type ServiceLineDraft } from "~/lib/garage-service";
  import type { ServiceOperation, ServiceRole } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    groupId: string;
    itemId: string;
    day: string;
    priceLines: boolean;
    operations?: ServiceOperation[];
    roles?: ServiceRole[];
    historical?: boolean;
  }>();
  const lines = defineModel<ServiceLineDraft[]>({ required: true });
  const { t, te } = useI18n();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  const includeAll = ref(false);
  const loadedOperations = ref<ServiceOperation[]>([]);
  const loadedRoles = ref<ServiceRole[]>([]);
  const operations = computed(() => props.operations ?? loadedOperations.value);
  const roles = computed(() => props.roles ?? loadedRoles.value);
  const catalog = computed(() => operations.value.filter(op => !op.retired && (includeAll.value || op.suggested)));
  const effects = computed(() => lines.value.flatMap(line => (line.definition ? [line.definition.effect] : [])));
  const loading = ref(false);
  const loadError = ref(false);

  watch(
    [() => props.itemId, current],
    async ([item, allowed], _, onCleanup) => {
      loadedOperations.value = [];
      loadedRoles.value = [];
      loadError.value = false;
      loading.value = false;
      if (!item || !allowed || (props.operations && props.roles)) return;
      const controller = new AbortController();
      onCleanup(() => controller.abort());
      loading.value = true;
      const [catalogResult, rolesResult] = await Promise.all([
        api.garage.serviceOperations(props.groupId, item, controller.signal),
        api.garage.equipmentRoles(props.groupId, item, controller.signal),
      ]);
      if (controller.signal.aborted || props.itemId !== item || !current.value) return;
      loading.value = false;
      loadError.value = catalogResult.error || rolesResult.error;
      if (!loadError.value) {
        loadedOperations.value = catalogResult.data;
        loadedRoles.value = rolesResult.data;
      }
    },
    { immediate: true, flush: "sync" }
  );

  function addLine() {
    lines.value.push({
      id: crypto.randomUUID(),
      roleId: "",
      answers: {},
      notes: "",
      followUp: false,
      amount: "",
      parts: "",
      labor: "",
      discount: "",
    });
  }

  function moveLine(index: number, step: number) {
    const entry = lines.value[index];
    lines.value.splice(index, 1);
    lines.value.splice(index + step, 0, entry!);
  }

  function selectOperation(line: ServiceLineDraft, key: string) {
    line.savedId = undefined;
    line.physicalTarget = undefined;
    line.definition = operations.value.find(op => op.key === key);
    line.roleId = "";
    line.answers = {};
    line.suggested = undefined;
  }

  function catalogLabel(key: string, name: string) {
    const label = `service_log.catalog.${key}`;
    return te(label) ? t(label) : name;
  }

  async function suggestAnswers(line: ServiceLineDraft) {
    const op = line.definition;
    if (!op || !current.value) return;
    const role = line.roleId;
    const item = props.itemId;
    const result = await api.garage.serviceAnswerSuggestion(
      props.groupId,
      props.itemId,
      op.key,
      op.revision,
      role || undefined
    );
    if (
      !current.value ||
      props.itemId !== item ||
      result.error ||
      line.definition?.key !== op.key ||
      line.definition.revision !== op.revision ||
      line.roleId !== role ||
      !lines.value.includes(line)
    )
      return;
    line.suggested = result.data.answers;
  }
  function setAnswer(line: ServiceLineDraft, id: string, value: string, unit?: string) {
    line.answers[id] = { value, unit };
  }
</script>

<template>
  <fieldset :disabled="!current" class="min-w-0 space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h4 class="font-medium">{{ t("service_log.operations") }}</h4>
      <label class="flex gap-2 text-sm"
        ><input v-model="includeAll" type="checkbox" />{{ t("service_log.all_operations") }}</label
      >
    </div>
    <p v-if="loading" role="status" class="text-sm text-muted-foreground">{{ t("service_log.loading") }}</p>
    <p v-if="loadError" role="alert" class="text-sm text-destructive">{{ t("service_log.load_error") }}</p>
    <fieldset v-for="(line, index) in lines" :key="line.id" class="min-w-0 space-y-3 rounded border p-3">
      <legend class="px-1 text-sm">{{ t("service_log.line", { number: index + 1 }) }}</legend>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="grid min-w-0 gap-1"
          >{{ t("service_log.operation") }}
          <select
            :value="line.definition?.key"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            required
            :disabled="loading || !!loadError"
            @change="selectOperation(line, ($event.target as HTMLSelectElement).value)"
          >
            <option value="">{{ t("service_log.choose") }}</option>
            <option
              v-if="line.definition && !catalog.some(op => op.key === line.definition?.key)"
              :value="line.definition.key"
            >
              {{ catalogLabel(line.definition.key, line.definition.label) }}
            </option>
            <option v-for="operation in catalog" :key="operation.key" :value="operation.key">
              {{ catalogLabel(operation.key, operation.label) }}
            </option>
          </select>
        </label>
        <label v-if="line.definition" class="grid min-w-0 gap-1"
          >{{ t("service_log.role") }}
          <select
            v-model="line.roleId"
            :disabled="loading || !!loadError"
            class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
            @change="
              line.savedId = undefined;
              line.physicalTarget = undefined;
              line.suggested = undefined;
            "
          >
            <option value="">{{ t("service_log.whole_item") }}</option>
            <option
              v-for="role in roles.filter(
                r => r.component === line.definition?.component && (!r.retired || r.id === line.roleId)
              )"
              :key="role.id"
              :value="role.id"
            >
              {{ role.name }}
            </option>
          </select>
        </label>
        <template v-for="field in line.definition?.fields" :key="field.id">
          <label class="grid min-w-0 gap-1"
            >{{ field.label }}
            <select
              v-if="field.type === 'enum' || field.type === 'boolean'"
              :required="field.required ?? false"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              :value="line.answers[field.id]?.value ?? ''"
              @change="setAnswer(line, field.id, ($event.target as HTMLSelectElement).value)"
            >
              <option value="">{{ t("service_log.unknown") }}</option>
              <option v-for="choice in field.choices ?? ['true', 'false']" :key="choice">{{ choice }}</option>
            </select>
            <input
              v-else
              :type="field.type === 'date' ? 'date' : 'text'"
              :inputmode="['integer', 'number'].includes(field.type) ? 'decimal' : 'text'"
              :required="field.required ?? false"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              :value="line.answers[field.id]?.value ?? ''"
              @input="
                setAnswer(
                  line,
                  field.id,
                  ($event.target as HTMLInputElement).value,
                  line.answers[field.id]?.unit ?? field.units?.[0]
                )
              "
            />
          </label>
          <label v-if="field.units?.length" class="grid gap-1"
            >{{ t("service_log.unit_for", { field: field.label }) }}
            <select
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              :value="line.answers[field.id]?.unit ?? field.units[0]"
              @change="
                setAnswer(
                  line,
                  field.id,
                  line.answers[field.id]?.value ?? '',
                  ($event.target as HTMLSelectElement).value
                )
              "
            >
              <option v-for="unit in field.units" :key="unit">{{ unit }}</option>
            </select>
          </label>
        </template>
        <template v-if="priceLines">
          <label v-for="field in serviceLinePriceFields" :key="field" class="grid gap-1"
            >{{ t(`service_log.${field}`)
            }}<input
              v-model="line[field]"
              class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
              inputmode="decimal"
          /></label>
        </template>
      </div>

      <div v-if="line.definition?.fields.length" class="space-y-2">
        <Button type="button" size="sm" variant="outline" @click="suggestAnswers(line)">{{
          t("service_log.suggest_answers")
        }}</Button>
        <p v-if="line.suggested && !Object.keys(line.suggested).length" class="text-sm">
          {{ t("service_log.no_answers") }}
        </p>
        <ul v-else-if="line.suggested" class="space-y-1 text-sm">
          <li v-for="(answer, id) in line.suggested" :key="id">
            {{ line.definition.fields.find(field => field.id === id)?.label ?? id }}: {{ answer.value }}
            {{ answer.unit }}
          </li>
        </ul>
        <Button
          v-if="line.suggested && Object.keys(line.suggested).length"
          type="button"
          size="sm"
          variant="outline"
          @click="line.answers = { ...line.suggested, ...line.answers }"
          >{{ t("service_log.use_answers") }}</Button
        >
      </div>
      <label class="grid gap-1"
        >{{ t("service_log.line_notes")
        }}<input
          v-model="line.notes"
          class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
          maxlength="1500"
      /></label>
      <label class="flex items-center gap-2"
        ><input v-model="line.followUp" type="checkbox" />{{ t("service_log.follow_up") }}</label
      >
      <ServicePartsFields
        :model-value="line"
        :tenant="groupId"
        :item-id="itemId"
        :day="day"
        :current="current"
        :allow-fit="!historical"
        @update:model-value="lines[index] = $event"
      />
      <div class="flex flex-wrap gap-2">
        <Button type="button" variant="outline" size="sm" :disabled="index === 0" @click="moveLine(index, -1)">{{
          t("service_log.move_up")
        }}</Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          :disabled="index + 1 === lines.length"
          @click="moveLine(index, 1)"
          >{{ t("service_log.move_down") }}</Button
        >
        <Button type="button" variant="outline" size="sm" @click="lines.splice(index, 1)">{{
          t("service_log.remove_line")
        }}</Button>
      </div>
    </fieldset>
    <Button type="button" variant="outline" :disabled="loading || !!loadError" @click="addLine">{{
      t("service_log.add_line")
    }}</Button>

    <section v-if="effects.length" class="space-y-1 rounded bg-muted p-3" aria-live="polite">
      <h4 class="font-medium">{{ t("service_log.effects") }}</h4>
      <ul class="list-inside list-disc">
        <li v-for="(effect, i) in effects" :key="i">{{ effect.replaceAll("_", " ") }}</li>
      </ul>
    </section>
  </fieldset>
</template>
