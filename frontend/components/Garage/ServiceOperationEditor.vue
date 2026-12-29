<script setup lang="ts">
  import { serviceDraftLineTotal } from "~/lib/service-form";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import ServicePartsFields from "~/components/Garage/ServicePartsFields.vue";
  import {
    decimalAmount,
    changeServiceLineOperation,
    newServiceLineDraft,
    searchServiceOperations,
    serviceLinePriceFields,
    type ServiceLineDraft,
  } from "~/lib/garage-service";
  import type {
    GarageReceiptDetail,
    ServiceOperation,
    ServicePackageView,
    ServiceRole,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    groupId: string;
    itemId: string;
    day: string;
    priceLines: boolean;
    priceExponent: number;
    operations?: ServiceOperation[];
    roles?: ServiceRole[];
    historical?: boolean;
    compact?: boolean;
  }>();
  const lines = defineModel<ServiceLineDraft[]>({ required: true });
  const { t, locale } = useI18n();
  const { operationLabel, operationFieldLabel, operationFieldHint } = useServiceOperationLabels();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && tenant.value === props.groupId && !readOnly.value
  );
  const includeAll = ref(false);
  const operationQuery = ref("");
  const loadedOperations = ref<ServiceOperation[]>([]);
  const loadedRoles = ref<ServiceRole[]>([]);
  const receipts = ref<GarageReceiptDetail[]>([]);
  const packages = ref<ServicePackageView[]>([]);
  const vehicleKind = ref("");
  const packageId = ref("");
  const selectedPackage = computed(() => packages.value.find(item => item.id === packageId.value));
  const availablePackages = computed(() =>
    packages.value.filter(item => !item.retired && (!item.kinds?.length || item.kinds.includes(vehicleKind.value)))
  );
  const packageSteps = computed(() =>
    (selectedPackage.value?.steps ?? []).map(step => ({
      step,
      operation: operations.value.find(
        op => op.key === step.operation && !op.retired && (includeAll.value || op.suggested)
      ),
    }))
  );
  const operations = computed(() => props.operations ?? loadedOperations.value);
  const roles = computed(() => props.roles ?? loadedRoles.value);
  const catalog = computed(() =>
    searchServiceOperations(
      operations.value.filter(op => !op.retired && (includeAll.value || op.suggested)),
      operationQuery.value,
      op => operationLabel(op, op)
    )
  );
  const effects = computed(() =>
    lines.value.flatMap(line =>
      line.definition && !isReceipt(line) && !line.packagePending ? [line.definition.effect] : []
    )
  );
  const loading = ref(false);
  const loadError = ref(false);
  const vehicleLookupFailed = ref(false);
  const answerError = ref<string>();
  const answerRequests = new Map<string, AbortController>();
  let scope = 0;
  function clearAnswerRequests() {
    for (const controller of answerRequests.values()) controller.abort();
    answerRequests.clear();
    answerError.value = undefined;
  }
  onBeforeUnmount(clearAnswerRequests);

  watch(
    [() => props.itemId, () => props.groupId, tenant, session, readOnly],
    async ([item, group], _, onCleanup) => {
      const generation = ++scope;
      clearAnswerRequests();
      loadedOperations.value = [];
      loadedRoles.value = [];
      loadError.value = false;
      vehicleLookupFailed.value = false;
      loading.value = false;
      packages.value = [];
      receipts.value = [];
      packageId.value = "";
      vehicleKind.value = "";
      if (!item || !current.value) return;
      const controller = new AbortController();
      onCleanup(() => controller.abort());
      loading.value = true;
      const active = () =>
        generation === scope &&
        !controller.signal.aborted &&
        current.value &&
        props.itemId === item &&
        props.groupId === group;
      try {
        const [catalogResult, rolesResult, receiptResult, packageResult, vehicleResult] = await Promise.all([
          props.operations ? undefined : api.garage.serviceOperations(group, item, controller.signal),
          props.roles ? undefined : api.garage.equipmentRoles(group, item, controller.signal),
          api.garage.serviceReceiptDetails(group, controller.signal),
          api.garage.servicePackages(group, controller.signal),
          api.garage.get(group, item, false, controller.signal).catch(() => undefined),
        ]);
        if (!active()) return;
        loadError.value = Boolean(
          catalogResult?.error || rolesResult?.error || receiptResult.error || packageResult.error
        );
        if (catalogResult && !catalogResult.error) loadedOperations.value = catalogResult.data;
        if (rolesResult && !rolesResult.error) loadedRoles.value = rolesResult.data;
        if (!receiptResult.error) receipts.value = receiptResult.data;
        if (!packageResult.error) packages.value = packageResult.data;
        if (vehicleResult && !vehicleResult.error && !vehicleResult.fromCache) {
          vehicleKind.value = vehicleResult.data.kind ?? "";
        } else {
          vehicleLookupFailed.value = true;
        }
      } catch {
        if (active()) loadError.value = true;
      } finally {
        if (active()) loading.value = false;
      }
    },
    { immediate: true, flush: "sync" }
  );

  async function revealLine(id: string) {
    if (!props.compact) return;
    await nextTick();
    const row = document.getElementById(`service-line-${id}`);
    if (row instanceof HTMLDetailsElement) row.open = true;
  }

  defineExpose({ revealLine });

  function addLine() {
    if (lines.value.length >= 100) return;
    const line = newServiceLineDraft();
    lines.value.push(line);
    void revealLine(line.id);
  }

  function linePrice(line: ServiceLineDraft) {
    if (!props.priceLines || !serviceLinePriceFields.some(field => line[field] !== "")) return "";
    try {
      return decimalAmount(serviceDraftLineTotal(line, props.priceExponent, locale.value), props.priceExponent);
    } catch {
      return "";
    }
  }

  function isReceipt(line: ServiceLineDraft) {
    return line.definition?.key.startsWith("receipt.") ?? false;
  }

  function addReceipt() {
    const detail = receipts.value[0];
    if (!detail || lines.value.length >= 100) return;
    const line = newServiceLineDraft(detail);
    lines.value.push(line);
    void revealLine(line.id);
  }

  function selectReceipt(line: ServiceLineDraft, key: string) {
    const detail = receipts.value.find(item => item.key === key);
    if (!detail) return;
    const matchingAnswers = Object.fromEntries(
      Object.entries(line.answers).filter(([id]) => id !== "status" && detail.fields.some(field => field.id === id))
    );
    Object.assign(line, newServiceLineDraft(detail), {
      id: line.id,
      savedId: undefined,
      relatedId: undefined,
      notes: line.notes,
      answers: matchingAnswers,
      statedAmount: detail.fields.some(field => field.id === "stated_amount") ? line.statedAmount : undefined,
    });
  }

  function priceFields(line: ServiceLineDraft) {
    if (!isReceipt(line)) return serviceLinePriceFields;
    return receipts.value.find(detail => detail.key === line.definition?.key)?.amountPolicy === "none"
      ? []
      : (["amount"] as const);
  }

  const packageSize = computed(() =>
    packageSteps.value.reduce((count, entry) => count + (entry.operation ? entry.step.quantity : 0), 0)
  );

  function addPackage() {
    const additions = packageSteps.value.flatMap(({ step, operation }) => {
      if (!operation) return [];
      const line = newServiceLineDraft(operation);
      const matchingRoles = roleOptions(line).filter(role => role.position === step.position);
      const role = step.position && matchingRoles.length === 1 ? matchingRoles[0]?.id : "";
      return Array.from({ length: step.quantity }, (_, index) => ({
        ...newServiceLineDraft(operation, index === 0 ? role : ""),
        packagePending: true,
        notes: step.label,
      }));
    });
    if (!additions.length || lines.value.length + additions.length > 100) return;
    lines.value.push(...additions);
    packageId.value = "";
  }

  function moveLine(index: number, step: number) {
    const entry = lines.value[index];
    lines.value.splice(index, 1);
    lines.value.splice(index + step, 0, entry!);
  }

  function selectOperation(line: ServiceLineDraft, key: string) {
    clearAnswerRequest(line);
    changeServiceLineOperation(
      line,
      operations.value.find(op => op.key === key)
    );
  }

  function clearAnswerRequest(line: ServiceLineDraft) {
    answerRequests.get(line.id)?.abort();
    answerRequests.delete(line.id);
    if (answerError.value === line.id) answerError.value = undefined;
    line.suggested = undefined;
  }

  function roleOptions(line: ServiceLineDraft) {
    const definition = line.definition;
    if (!definition) return [];
    return roles.value.filter(
      role =>
        role.component === definition.component &&
        (!role.position || !definition.positions?.length || definition.positions.includes(role.position)) &&
        (!role.retired || (!!line.savedId && role.id === line.roleId))
    );
  }

  function useAnswers(line: ServiceLineDraft) {
    const present = Object.entries(line.answers).filter(([, answer]) => String(answer.value).trim() !== "");
    line.answers = { ...line.suggested, ...Object.fromEntries(present) };
  }

  async function suggestAnswers(line: ServiceLineDraft) {
    const op = line.definition;
    if (!op || !current.value) return;
    clearAnswerRequest(line);
    const { groupId, itemId } = props;
    const role = line.roleId;
    const generation = scope;
    const ctl = new AbortController();
    answerRequests.set(line.id, ctl);
    const active = () =>
      generation === scope &&
      current.value &&
      !ctl.signal.aborted &&
      answerRequests.get(line.id) === ctl &&
      props.groupId === groupId &&
      props.itemId === itemId &&
      lines.value.includes(line) &&
      line.definition?.key === op.key &&
      line.definition.revision === op.revision &&
      line.roleId === role;
    try {
      const result = await api.garage.serviceAnswerSuggestion(
        groupId,
        itemId,
        op.key,
        op.revision,
        role || undefined,
        ctl.signal
      );
      if (!active()) return;
      if (result.error) answerError.value = line.id;
      else line.suggested = result.data.answers;
    } catch {
      if (active()) answerError.value = line.id;
    } finally {
      if (answerRequests.get(line.id) === ctl) answerRequests.delete(line.id);
    }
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
    <label class="grid min-w-0 gap-1 text-sm">
      {{ t("service_log.search_operations") }}
      <input v-model="operationQuery" type="search" class="min-w-0 rounded-md border bg-background px-3 py-2" />
    </label>
    <p
      v-if="operationQuery && !loading && !loadError && !catalog.length"
      role="status"
      class="text-sm text-muted-foreground"
    >
      {{ t("service_log.no_matching_operations") }}
    </p>
    <div v-if="availablePackages.length" class="space-y-2">
      <label class="grid gap-1 text-sm">
        {{ t("service_log.service_package") }}
        <select v-model="packageId" class="rounded-md border bg-background px-3 py-2">
          <option value="">{{ t("service_log.choose") }}</option>
          <option v-for="entry in availablePackages" :key="entry.id" :value="entry.id">
            {{ entry.name }}
          </option>
        </select>
      </label>
      <template v-if="selectedPackage">
        <ul class="list-inside list-disc text-sm">
          <li v-for="({ step, operation }, index) in packageSteps" :key="index">
            {{ operation ? operationLabel(operation, operation) : step.operation }}
            <span v-if="step.position">({{ step.position }})</span>
            <span v-if="step.optional"> · {{ t("service_log.package_optional") }}</span>
            <span v-if="step.quantity > 1"> × {{ step.quantity }}</span>
            <span v-if="!operation"> · {{ t("service_log.package_unavailable") }}</span>
          </li>
        </ul>
        <Button
          type="button"
          variant="outline"
          :disabled="packageSize === 0 || lines.length + packageSize > 100"
          @click="addPackage"
        >
          {{ t("service_log.add_package") }}
        </Button>
        <p v-if="lines.length + packageSize > 100" role="status" class="text-sm text-muted-foreground">
          {{ t("service_log.package_line_limit") }}
        </p>
      </template>
    </div>
    <p v-if="loading" role="status" class="text-sm text-muted-foreground">
      {{ t("service_log.loading") }}
    </p>
    <p
      v-if="vehicleLookupFailed && packages.some(item => !item.retired && item.kinds?.length)"
      role="status"
      class="text-sm text-muted-foreground"
    >
      {{ t("service_log.package_vehicle_unavailable") }}
    </p>
    <p v-if="loadError" role="alert" class="text-sm text-destructive">
      {{ t("service_log.load_error") }}
    </p>
    <div v-for="(line, index) in lines" :key="line.id" class="min-w-0">
      <component
        :is="compact ? 'details' : 'fieldset'"
        :id="compact ? `service-line-${line.id}` : undefined"
        :open="compact && lines.length === 1 ? true : undefined"
        class="min-w-0 rounded-md border"
        :class="compact ? '' : 'p-3'"
      >
        <summary v-if="compact" class="cursor-pointer break-words px-3 py-2 text-sm font-medium">
          {{ line.definition ? operationLabel(line.definition, line) : t("service_log.line", { number: index + 1 }) }}
          <span v-if="line.roleId && roles.find(role => role.id === line.roleId)" class="text-muted-foreground">
            · {{ roles.find(role => role.id === line.roleId)?.name }}
          </span>
          <span v-if="linePrice(line)" class="text-muted-foreground"> · {{ linePrice(line) }}</span>
        </summary>
        <legend v-else class="px-1 text-sm">
          {{ t("service_log.line", { number: index + 1 }) }}
        </legend>
        <div class="space-y-3" :class="compact ? 'border-t p-3' : ''">
          <div class="grid gap-3 sm:grid-cols-2">
            <label v-if="isReceipt(line)" class="grid min-w-0 gap-1">
              {{ t("service_log.receipt_detail") }}
              <select
                :value="line.definition?.key"
                class="rounded-md border bg-background px-3 py-2"
                @change="selectReceipt(line, ($event.target as HTMLSelectElement).value)"
              >
                <option v-for="detail in receipts" :key="detail.key" :value="detail.key">
                  {{ detail.label }}
                </option>
              </select>
            </label>
            <label v-else class="grid min-w-0 gap-1"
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
                  {{ operationLabel(line.definition, line) }}
                </option>
                <option v-for="operation in catalog" :key="operation.key" :value="operation.key">
                  {{ operationLabel(operation, operation) }}
                </option>
              </select>
            </label>
            <label v-if="line.definition && !isReceipt(line)" class="grid min-w-0 gap-1"
              >{{ t("service_log.role") }}
              <select
                v-model="line.roleId"
                :disabled="loading || !!loadError"
                class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                @change="
                  line.savedId = undefined;
                  line.physicalTarget = undefined;
                  clearAnswerRequest(line);
                "
              >
                <option value="">{{ t("service_log.whole_item") }}</option>
                <option v-for="role in roleOptions(line)" :key="role.id" :value="role.id">
                  {{ role.name }}
                </option>
              </select>
            </label>
            <template v-for="field in line.definition?.fields" :key="field.id">
              <label class="grid min-w-0 gap-1"
                >{{ operationFieldLabel(line.definition?.key ?? "", field) }}
                <select
                  v-if="field.type === 'enum' || field.type === 'boolean'"
                  :required="field.required ?? false"
                  class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                  :value="line.answers[field.id]?.value ?? ''"
                  @change="setAnswer(line, field.id, ($event.target as HTMLSelectElement).value)"
                >
                  <option value="">{{ t("service_log.unknown") }}</option>
                  <option v-for="choice in field.choices ?? ['true', 'false']" :key="choice">
                    {{ choice }}
                  </option>
                </select>
                <input
                  v-else-if="field.id === 'stated_amount'"
                  inputmode="decimal"
                  class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                  :value="
                    line.statedAmount ??
                    decimalAmount(
                      line.answers.stated_amount?.value ? Number(line.answers.stated_amount.value) : undefined,
                      priceExponent
                    )
                  "
                  @input="line.statedAmount = ($event.target as HTMLInputElement).value"
                />
                <input
                  v-else
                  :type="field.type === 'date' ? 'date' : 'text'"
                  :aria-describedby="
                    operationFieldHint(line.definition?.key ?? '', field.id) ? `${line.id}-${field.id}-hint` : undefined
                  "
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
              <p
                v-if="operationFieldHint(line.definition?.key ?? '', field.id)"
                :id="`${line.id}-${field.id}-hint`"
                class="text-xs text-muted-foreground"
              >
                {{ operationFieldHint(line.definition?.key ?? "", field.id) }}
              </p>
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
                  <option v-for="unit in field.units" :key="unit">
                    {{ unit }}
                  </option>
                </select>
              </label>
            </template>
            <template v-if="priceLines">
              <label v-for="field in priceFields(line)" :key="field" class="grid gap-1"
                >{{ t(`service_log.${field}`)
                }}<input
                  v-model="line[field]"
                  class="min-w-0 rounded-md border bg-background px-3 py-2 text-sm text-foreground"
                  inputmode="decimal"
              /></label>
            </template>
          </div>

          <div v-if="line.definition?.fields.length && !isReceipt(line)" class="space-y-2">
            <Button type="button" size="sm" variant="outline" @click="suggestAnswers(line)">{{
              t("service_log.suggest_answers")
            }}</Button>
            <p v-if="answerError === line.id" role="alert" class="text-sm text-destructive">
              {{ t("service_log.load_error") }}
            </p>
            <p v-else-if="line.suggested && !Object.keys(line.suggested).length" class="text-sm">
              {{ t("service_log.no_answers") }}
            </p>
            <ul v-else-if="line.suggested" class="space-y-1 text-sm">
              <li v-for="(answer, id) in line.suggested" :key="id">
                {{
                  operationFieldLabel(
                    line.definition.key,
                    line.definition.fields.find(field => field.id === id) ?? {
                      id,
                      label: id,
                    }
                  )
                }}: {{ answer.value }}
                {{ answer.unit }}
              </li>
            </ul>
            <Button
              v-if="line.suggested && Object.keys(line.suggested).length"
              type="button"
              size="sm"
              variant="outline"
              @click="useAnswers(line)"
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
          <label
            v-if="
              isReceipt(line) ||
              line.relatedId ||
              lines.some(candidate => ['vehicle.service', 'receipt.part_kit'].includes(candidate.definition?.key ?? ''))
            "
            class="grid gap-1"
          >
            {{ t("service_log.related_line") }}
            <select v-model="line.relatedId" class="rounded-md border bg-background px-3 py-2">
              <option :value="undefined">{{ t("service_log.none") }}</option>
              <option
                v-for="target in lines.filter(candidate => candidate.id !== line.id && candidate.definition)"
                :key="target.id"
                :value="target.id"
              >
                {{ lines.indexOf(target) + 1 }}.
                {{ target.definition ? operationLabel(target.definition, target) : "" }}
              </option>
            </select>
          </label>
          <label v-if="!compact && line.packagePending !== undefined" class="flex items-center gap-2">
            <input
              type="checkbox"
              :checked="!line.packagePending"
              @change="line.packagePending = !($event.target as HTMLInputElement).checked"
            />
            {{ t("service_log.confirm_package_step") }}
          </label>
          <label v-if="!isReceipt(line)" class="flex items-center gap-2"
            ><input v-model="line.followUp" type="checkbox" />{{ t("service_log.follow_up") }}</label
          >
          <ServicePartsFields
            v-if="!isReceipt(line)"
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
        </div>
      </component>
      <label v-if="compact && line.packagePending !== undefined" class="flex items-center gap-2 px-3 py-2 text-sm">
        <input
          type="checkbox"
          :checked="!line.packagePending"
          @change="line.packagePending = !($event.target as HTMLInputElement).checked"
        />
        {{ t("service_log.confirm_package_step") }}
      </label>
    </div>
    <Button
      type="button"
      variant="outline"
      :disabled="loading || !!loadError || lines.length >= 100"
      @click="addLine"
      >{{ t("service_log.add_line") }}</Button
    >

    <Button v-if="receipts.length" type="button" variant="outline" :disabled="lines.length >= 100" @click="addReceipt">
      {{ t("service_log.add_receipt_detail") }}
    </Button>
    <section v-if="!compact && effects.length" class="space-y-1 rounded bg-muted p-3" aria-live="polite">
      <h4 class="font-medium">{{ t("service_log.effects") }}</h4>
      <ul class="list-inside list-disc">
        <li v-for="(effect, i) in effects" :key="i">
          {{ effect.replaceAll("_", " ") }}
        </li>
      </ul>
    </section>
  </fieldset>
</template>
