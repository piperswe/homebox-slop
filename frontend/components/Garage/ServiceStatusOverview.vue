<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiChevronRight from "~icons/mdi/chevron-right";
  import type {
    GarageServiceOccurrenceKey,
    GarageServicePlanProgress,
    GarageServiceUpcomingGroup,
  } from "~/lib/api/types/data-contracts";
  import FormSelect from "~/components/Form/Select.vue";
  import ScheduleStatusList from "~/components/Garage/ScheduleStatusList.vue";
  import { Button } from "~/components/ui/button";
  import { focusLost } from "~/lib/focus-form";
  import { groupServiceStatuses, serviceStatusKey, shownServices } from "~/lib/garage-service-status";

  /**
   * The services of an item. First the few that need attention, in a line each, with a
   * summary of the rest. All of them, also in a line each, are a button away.
   */
  const props = defineProps<{
    itemId: string;
    statuses: GarageServicePlanProgress[];
    /** The server's list of what still has to be done. */
    upcoming: GarageServiceUpcomingGroup[];
    /** Lets the full list be limited to one plan. */
    planOptions?: { value: string; label: string }[];
    planNames?: Record<string, string>;
    ruleNames?: Record<string, string>;
    roleNames?: Record<string, string>;
    contextNames?: Record<string, string>;
    canWrite?: boolean;
    /** Shows the details of a service that is the only one. */
    openSingle?: boolean;
    /** The service that the editor slot is about. */
    selected?: string;
    /** That service is being saved, so no other one can take its editor. */
    saving?: boolean;
  }>();
  const emit = defineEmits<{
    select: [status: GarageServicePlanProgress];
    undo: [occurrence: GarageServiceOccurrenceKey];
  }>();
  const slots = defineSlots<{ editor?: () => unknown }>();
  const { t } = useI18n();
  const { reasonText } = useServiceDue();
  const id = useId();

  const all = ref(false);
  const plan = ref("");
  // A plan can be deleted while the list is limited to it.
  watch(
    () => props.planOptions,
    options => {
      if (plan.value && !options?.some(option => option.value === plan.value)) plan.value = "";
    }
  );
  const toggled = ref(new Set<string>());
  function toggleAll() {
    all.value = !all.value;
    plan.value = "";
  }
  const toggle = ref<InstanceType<typeof Button>>();
  /** The line that opens the list is not in the full list, so the focus goes to the button that closes it. */
  function showAll() {
    toggleAll();
    (toggle.value?.$el as HTMLElement | undefined)?.focus({ preventScroll: true });
  }

  const total = computed(() => props.statuses.length);
  const plans = computed(() => new Set(props.statuses.map(status => status.planId)).size);
  const short = computed(() => total.value <= shownServices);
  const everything = computed(() => groupServiceStatuses(props.statuses, props.upcoming));
  // An editor is not taken away with its service, neither by the filter nor by the short list.
  const isSelected = (status: GarageServicePlanProgress) => serviceStatusKey(status) === props.selected;
  const listed = computed(() =>
    plan.value
      ? groupServiceStatuses(
          props.statuses.filter(status => status.planId === plan.value || isSelected(status)),
          props.upcoming
        )
      : everything.value
  );
  /** The lines of the short list. */
  const first = computed(() => {
    const shown = everything.value.attention.slice(0, shownServices);
    return [...shown, ...props.statuses.filter(status => isSelected(status) && !shown.includes(status))];
  });

  const summary = computed(() => {
    const { counts, reviewCount } = everything.value;
    const parts = [
      [counts.overdue, "count_overdue"],
      [counts.due, "count_due"],
      [counts.dueSoon, "count_due_soon"],
      [reviewCount, "count_review"],
    ] as const;
    const asks = parts.filter(([count]) => count).map(([count, key]) => t(`garage.schedules.${key}`, { count }, count));
    return [
      t("garage.schedules.count_services", {
        services: t("garage.schedules.services_number", total.value),
        plans: t("garage.schedules.plans_number", plans.value),
      }),
      ...(asks.length ? asks : [t("garage.schedules.nothing_due")]),
    ].join(" · ");
  });

  type Section = {
    id: string;
    heading?: string;
    statuses: GarageServicePlanProgress[];
    reasonSaid?: boolean;
  };
  const sections = computed<Section[]>(() => {
    const { attention, reviews, later, inactive } = listed.value;
    if (!all.value && !short.value) return [{ id: "attention", statuses: first.value }];
    const single = reviews.filter(review => review.statuses.length === 1).flatMap(review => review.statuses);
    const parts: Section[] = [
      { id: "attention", heading: t("garage.schedules.group_attention"), statuses: attention },
      ...reviews
        .filter(review => review.statuses.length > 1)
        .map(review => ({
          id: review.reasons.join(),
          heading: reviewText(review.statuses.length, review.reasons),
          statuses: review.statuses,
          reasonSaid: true,
        })),
      { id: "review", heading: t("garage.schedules.group_review"), statuses: single },
      { id: "later", heading: t("garage.schedules.group_later"), statuses: later },
      { id: "inactive", heading: t("garage.schedules.group_inactive"), statuses: inactive },
    ].filter(section => section.statuses.length);
    if (!short.value) return parts;
    // A few lines need no headings, except the one that says what several of them miss.
    const plain = (rows: Section[]) => ({ id: rows[0]!.id, statuses: rows.flatMap(row => row.statuses) });
    const alone = parts.filter(part => !part.reasonSaid);
    const urgent = alone.filter(part => part.id === "attention");
    const others = alone.filter(part => part.id !== "attention");
    const missing = parts.filter(part => part.reasonSaid);
    if (!missing.length) return alone.length ? [plain(alone)] : [];
    return [...urgent.map(part => plain([part])), ...missing, ...(others.length ? [plain(others)] : [])];
  });

  function reviewText(count: number, reasons: string[]) {
    return t("garage.schedules.review_same", {
      services: t("garage.schedules.services_number", count),
      reason: reasonText(reasons),
    });
  }
  /** What the short list leaves out although it asks for something. */
  const hidden = computed(() => {
    if (all.value || short.value) return [];
    const { attention, reviews, reviewCount } = groupServiceStatuses(
      props.statuses.filter(status => !first.value.includes(status)),
      props.upcoming
    );
    return [
      attention.length && t("garage.schedules.more_due", attention.length),
      reviewCount &&
        (reviews.length === 1
          ? reviewText(reviewCount, reviews[0]!.reasons)
          : t("garage.schedules.review_several", reviewCount)),
    ].filter(text => !!text) as string[];
  });

  // A line can go when its editor closes or its service is done. The focus that was in it
  // goes to the button that shows all services, unless the line itself is still there.
  const root = ref<HTMLElement>();
  let edited = props.selected;
  let held = false;
  onBeforeUpdate(() => {
    const closed = !!edited && !props.selected;
    edited = props.selected;
    held = !!root.value?.contains(document.activeElement) || (closed && focusLost(root.value));
  });
  onUpdated(async () => {
    if (!held) return;
    held = false;
    await nextTick();
    if (focusLost(root.value)) (toggle.value?.$el as HTMLElement | undefined)?.focus({ preventScroll: true });
  });
</script>

<template>
  <div ref="root" class="space-y-1">
    <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
      <h3 :id="id" class="font-semibold">{{ t("garage.schedules.component_status") }}</h3>
      <Button
        v-if="!short"
        ref="toggle"
        type="button"
        size="sm"
        variant="outline"
        :aria-expanded="all"
        :aria-controls="`${id}-list`"
        @click="toggleAll"
        >{{ all ? t("garage.schedules.show_fewer") : t("garage.schedules.show_all", { count: total }) }}</Button
      >
    </div>
    <p v-if="!short" class="text-sm text-muted-foreground" data-testid="service-summary">{{ summary }}</p>
    <label v-if="all && (planOptions?.length ?? 0) > 1" class="flex flex-wrap items-center gap-2 py-1 text-sm">
      {{ t("garage.schedules.filter_plans") }}
      <FormSelect v-model="plan" :options="[{ value: '', label: t('garage.schedules.all_plans') }, ...planOptions!]" />
    </label>
    <div :id="`${id}-list`" :aria-labelledby="id" role="group" class="space-y-3">
      <div v-for="section in sections" :key="section.id">
        <p v-if="section.heading" class="pt-1 text-sm font-medium">{{ section.heading }}</p>
        <ScheduleStatusList
          v-model:toggled="toggled"
          :item-id="itemId"
          :statuses="section.statuses"
          :plan-names="planNames"
          :rule-names="ruleNames"
          :role-names="roleNames"
          :context-names="contextNames"
          :can-write="canWrite"
          :show-plan="plans > 1"
          :reason-said="section.reasonSaid"
          :open="openSingle && total === 1"
          :selected="selected"
          :saving="saving"
          @select="emit('select', $event)"
          @undo="emit('undo', $event)"
        >
          <template v-if="slots.editor" #editor><slot name="editor" /></template>
        </ScheduleStatusList>
      </div>
      <p v-if="!sections.length && plan" class="text-sm text-muted-foreground">
        {{ t("garage.schedules.no_plan_status") }}
      </p>
    </div>
    <button
      v-for="text in hidden"
      :key="text"
      type="button"
      class="flex w-full items-start gap-1 border-t py-2 text-left text-sm hover:bg-muted coarse:min-h-11"
      @click="showAll"
    >
      <MdiChevronRight class="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
      {{ text }}
    </button>
  </div>
</template>
