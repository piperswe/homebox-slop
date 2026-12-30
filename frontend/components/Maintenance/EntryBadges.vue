<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { MaintenanceEntryWithDetails } from "~~/lib/api/types/data-contracts";
  import MdiCheck from "~icons/mdi/check";
  import MdiCalendar from "~icons/mdi/calendar";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { Badge } from "@/components/ui/badge";
  import DateTime from "~/components/global/DateTime.vue";
  import { OLD_COST_LABELS, oldCost } from "~~/lib/overview/maintenance";
  import Currency from "~/components/global/Currency.vue";

  /** The date, provider and cost of a maintenance entry. */
  const props = defineProps<{ entry: MaintenanceEntryWithDetails; overdue?: boolean; completed?: boolean }>();
  const old = computed(() => oldCost(props.entry));
  const { t } = useI18n();
</script>

<template>
  <div class="flex flex-wrap gap-2">
    <Badge v-if="overdue" variant="destructive">{{ $t("maintenance.urgency.overdue") }}</Badge>
    <Badge v-if="completed" variant="outline">
      <MdiCheck class="mr-2" />
      <DateTime :date="entry.completedDate" format="human" datetime-type="date" />
    </Badge>
    <Badge v-else-if="validDate(entry.scheduledDate)" variant="outline">
      <MdiCalendar class="mr-2" />
      <DateTime :date="entry.scheduledDate" format="human" datetime-type="date" />
    </Badge>
    <Badge v-if="entry.providerName" variant="outline">{{ entry.providerName }}</Badge>
    <Badge v-if="entry.legacyCostOmitted" variant="outline">{{ t("ownership.foreign_omitted") }}</Badge>
    <Badge v-if="entry.serviceCost && !entry.countsAsSpend" variant="outline">
      {{ t(`service_log.payers.${entry.serviceCost.payer}`) }} ·
      {{ t(`service_log.costs.${entry.serviceCost.costKind}`) }}
      <span v-if="entry.serviceCost.totalMinor != null">
        &nbsp;{{
          fmtMinorMoney(entry.serviceCost.totalMinor, entry.currencyExponent ?? 0, entry.serviceCost.currency || "USD")
        }}
      </span>
    </Badge>
    <Badge v-if="!entry.serviceCost && entry.estimatedCost != null" variant="outline">
      {{ t("maintenance.modal.estimated_cost") }} · <Currency :amount="entry.estimatedCost" />
    </Badge>
    <Badge v-if="old && old !== 'counted'" variant="outline">
      {{ t(OLD_COST_LABELS[old]) }} · <Currency :amount="entry.cost" />
    </Badge>
    <TooltipProvider v-if="entry.countsAsSpend" :delay-duration="0">
      <Tooltip>
        <TooltipTrigger>
          <Badge>
            <span v-if="entry.serviceCost?.totalMinor != null && entry.serviceCost.currency">{{
              fmtMinorMoney(entry.serviceCost.totalMinor, entry.currencyExponent ?? 0, entry.serviceCost.currency)
            }}</span>
            <span v-else>
              {{ t(entry.actualCost != null ? "maintenance.modal.actual_cost" : "maintenance.modal.cost") }}
              · <Currency :amount="entry.spendAmount ?? entry.cost" />
            </span>
          </Badge>
        </TooltipTrigger>
        <TooltipContent> {{ $t("maintenance.modal.cost") }} </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  </div>
</template>
