<template>
  <Dialog :dialog-id="DialogID.EditMaintenance">
    <DialogContent class="max-h-[90dvh] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>
          {{ entry.id ? $t("maintenance.modal.edit_title") : $t("maintenance.modal.new_title") }}
        </DialogTitle>
      </DialogHeader>

      <form class="flex min-w-0 flex-col gap-2" @submit.prevent="dispatchFormSubmit">
        <!-- Not again after an unknown outcome: the entry may already exist. -->
        <MaintenanceItemPicker
          v-if="itemCollection"
          :key="itemCollection"
          :collection="itemCollection"
          :disabled="busy || unknownCount > 0"
          @select="id => (entry.itemIds = id ? [id] : [])"
        />
        <FormTextField v-model="entry.name" autofocus :label="$t('maintenance.modal.entry_name')" />
        <DatePicker
          v-model="entry.scheduledDate"
          :label="$t('maintenance.modal.scheduled_date')"
          :describedby="dateNeeded ? dateMessageId : undefined"
        />
        <DatePicker
          v-model="entry.completedDate"
          :label="$t('maintenance.modal.completed_date')"
          :describedby="dateNeeded ? dateMessageId : undefined"
        />
        <p v-if="dateNeeded" :id="dateMessageId" role="alert" class="text-sm text-destructive">
          {{ $t("maintenance.modal.date_needed") }}
        </p>
        <FormTextArea v-model="entry.description" :label="$t('maintenance.modal.notes')" />
        <FormTextField v-model="entry.estimatedCost" :label="$t('maintenance.modal.estimated_cost')" />
        <FormTextField v-model="entry.actualCost" :label="$t('maintenance.modal.actual_cost')" />
        <template v-if="showLegacyCost">
          <FormTextField v-model="entry.cost" :label="$t('maintenance.modal.cost')" :aria-describedby="costHintId" />
          <p :id="costHintId" class="text-sm text-muted-foreground">
            {{ $t(`maintenance.modal.cost_hints.${costHint}`) }}
          </p>
        </template>

        <p v-if="validationError" role="alert" class="text-sm text-destructive">{{ validationError }}</p>
        <p v-if="unknownCount" role="alert" class="text-sm text-destructive">
          {{ $t("maintenance.modal.unknown_outcome", { count: unknownCount }) }}
        </p>
        <DialogFooter>
          <Button v-write-guard type="submit" :disabled="busy || !canSubmit">
            <MdiPost />
            {{ hasRetriedTargets ? $t("components.overview.retry") : entry.id ? $t("global.save") : $t("global.add") }}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { toast } from "@/components/ui/sonner";
  import MdiPost from "~icons/mdi/post";
  import DatePicker from "~~/components/Form/DatePicker.vue";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import FormTextField from "~/components/Form/TextField.vue";
  import MaintenanceItemPicker from "~/components/Maintenance/ItemPicker.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import Button from "@/components/ui/button/Button.vue";

  const { activeDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  const { t } = useI18n();
  const nuxt = useNuxtApp();
  const auth = useAuthContext();
  const { tenant, readOnly } = useGarageContext();
  const busy = ref(false);
  const unknownCount = ref(0);
  const validationError = ref("");
  const dateMessageId = useId();
  const dateAsked = ref(false);
  /** Either date is enough, so one message belongs to both. */
  const dateNeeded = computed(() => dateAsked.value && !entry.completedDate && !entry.scheduledDate);
  const hasRetriedTargets = ref(false);
  /**
   * What is stored now. An amount is sent only when it is another one: to the server even an empty actual cost is an
   * answer, which takes the place of an older amount for good.
   */
  const stored = reactive({ cost: "", estimatedCost: "", actualCost: "" });
  const showLegacyCost = ref(false);
  /** The old amount is known to be money that was spent, not maybe an estimate. */
  const costKnown = ref(false);
  const costHintId = useId();
  const costHint = computed(() => {
    if (entry.actualCost.trim()) return "replaced";
    // Taking an actual cost away does not bring the older amount back.
    if (stored.actualCost) return "uncounted";
    if (!sameCost(entry.cost, stored.cost)) return entry.completedDate ? "judged" : "uncounted";
    return costKnown.value ? "counted" : "uncounted";
  });
  /** The collection to choose an item from; null where the caller has chosen. */
  const itemCollection = ref<string | null>(null);
  let invocation: { controller: AbortController; group: string; sessionVersion: number } | undefined;

  const entry = reactive({
    id: null as string | null,
    name: "",
    completedDate: "",
    scheduledDate: "",
    description: "",
    cost: "",
    estimatedCost: "",
    actualCost: "",
    itemIds: null as string[] | null,
  });

  const canSubmit = computed(() => (entry.id ? !unknownCount.value : Boolean(entry.itemIds?.length)));

  function cancel() {
    invocation?.controller.abort();
    invocation = undefined;
    busy.value = false;
  }

  const scopeCurrent = () => invocation?.group === tenant.value && invocation?.sessionVersion === auth.sessionVersion;

  watch(
    activeDialog,
    active => {
      if (active !== DialogID.EditMaintenance) cancel();
    },
    { flush: "sync" }
  );

  watch(
    [tenant, () => auth.sessionVersion],
    () => {
      if (activeDialog.value === DialogID.EditMaintenance && !scopeCurrent()) {
        cancel();
        closeDialog(DialogID.EditMaintenance);
      }
    },
    { flush: "sync" }
  );

  function decimalCost(raw: string) {
    const value = raw.trim();
    if (!value) return "0";
    if (!/^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$/.test(value) || !Number.isFinite(Number(value))) return null;
    return value.replace(/^\+/, "");
  }

  const sameCost = (a: string, b: string) =>
    a.trim() === b.trim() || (!!a.trim() && !!b.trim() && Number(a) === Number(b));

  async function dispatchFormSubmit() {
    const scope = invocation;
    if (!scope || !scopeCurrent() || busy.value || readOnly.value || !canSubmit.value) return;
    const {
      group,
      controller: { signal },
    } = scope;
    const current = () =>
      invocation === scope && scopeCurrent() && !signal.aborted && activeDialog.value === DialogID.EditMaintenance;
    validationError.value = "";
    dateAsked.value = true;
    const cost = decimalCost(entry.cost);

    function typedCost(raw: string) {
      if (!raw.trim()) return null;
      const valid = decimalCost(raw);
      return valid !== null && Number(valid) >= 0 ? Number(valid) : undefined;
    }
    const estimatedCost = typedCost(entry.estimatedCost);
    const actualCost = typedCost(entry.actualCost);
    const badCost = cost === null || estimatedCost === undefined || actualCost === undefined;
    // Everything that is missing or wrong is named at once.
    validationError.value = [
      !entry.name.trim() && t("maintenance.modal.name_needed"),
      badCost && t("maintenance.modal.invalid_cost"),
    ]
      .filter(Boolean)
      .join(" ");
    if (badCost || validationError.value || dateNeeded.value) return;
    const { id, name, completedDate, scheduledDate, description } = entry;
    const body = {
      name,
      completedDate,
      scheduledDate,
      description,
      cost,
      ...(sameCost(entry.estimatedCost, stored.estimatedCost) ? {} : { estimatedCost }),
      ...(sameCost(entry.actualCost, stored.actualCost) ? {} : { actualCost }),
    };
    const ids = id ? [id] : (entry.itemIds ?? []);
    busy.value = true;
    try {
      const api = await nuxt.runWithContext(() => useUserApi(group));
      if (!current()) return;
      const results = await Promise.allSettled(
        ids.map(target =>
          id
            ? api.maintenance.update(target, body, group, signal)
            : api.items.maintenance.create(target, body, group, signal)
        )
      );
      if (!current()) return;

      const rejected: string[] = [];
      results.forEach((result, index) => {
        if (result.status === "fulfilled") {
          const response = result.value;
          if (!response.error) return;
          if (response.status >= 400 && response.status < 500 && response.status !== 408) {
            const target = ids[index];
            if (target) rejected.push(target);
            return;
          }
        }
        unknownCount.value++;
      });
      if (!id) entry.itemIds = rejected;
      if (rejected.length) {
        hasRetriedTargets.value = true;
        toast.error(t(id ? "maintenance.toast.failed_to_update" : "maintenance.toast.failed_to_create"));
      }
      if (!rejected.length && !unknownCount.value) closeDialog(DialogID.EditMaintenance, true);
    } finally {
      if (current()) busy.value = false;
    }
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.EditMaintenance, params => {
      cancel();
      unknownCount.value = 0;
      validationError.value = "";
      dateAsked.value = false;
      hasRetriedTargets.value = false;
      Object.assign(stored, { cost: "", estimatedCost: "", actualCost: "" });
      showLegacyCost.value = false;
      itemCollection.value = params.type === "create" && params.itemId === undefined ? tenant.value : null;
      entry.estimatedCost = "";
      entry.actualCost = "";
      if (tenant.value)
        invocation = {
          controller: new AbortController(),
          group: tenant.value,
          sessionVersion: auth.sessionVersion,
        };
      switch (params.type) {
        case "create": {
          entry.id = null;
          entry.name = "";
          entry.completedDate = "";
          entry.scheduledDate = "";
          entry.description = "";
          entry.cost = "";
          const items = typeof params.itemId === "string" ? [params.itemId] : (params.itemId ?? []);
          entry.itemIds = [...new Set(items.filter(id => id.trim() !== ""))];
          break;
        }
        case "update":
          entry.id = params.maintenanceEntry.id;
          entry.name = params.maintenanceEntry.name;
          // Backend already returns YYYY-MM-DD via types.Date — keep as string
          // so JSON.stringify never converts to a UTC instant.
          entry.completedDate = (params.maintenanceEntry.completedDate as string) ?? "";
          entry.scheduledDate = (params.maintenanceEntry.scheduledDate as string) ?? "";
          entry.description = params.maintenanceEntry.description;
          entry.cost = params.maintenanceEntry.cost;
          showLegacyCost.value = Number(entry.cost) !== 0;
          costKnown.value = params.maintenanceEntry.legacyCostEligible;
          entry.estimatedCost = params.maintenanceEntry.estimatedCost?.toString() ?? "";
          entry.actualCost = params.maintenanceEntry.actualCost?.toString() ?? "";
          Object.assign(stored, {
            cost: entry.cost,
            estimatedCost: entry.estimatedCost,
            actualCost: entry.actualCost,
          });
          entry.itemIds = null;
          break;
        case "duplicate":
          entry.id = null;
          entry.name = params.maintenanceEntry.name;
          entry.completedDate = "";
          entry.scheduledDate = "";
          entry.description = params.maintenanceEntry.description;
          entry.cost = "";
          entry.estimatedCost = params.maintenanceEntry.estimatedCost?.toString() ?? "";
          entry.itemIds = [params.itemId];
          break;
      }
    });

    onUnmounted(cleanup);
    onBeforeUnmount(cancel);
  });
</script>
