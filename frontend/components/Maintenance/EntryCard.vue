<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { MaintenanceEntryWithDetails } from "~~/lib/api/types/data-contracts";
  import MdiCheck from "~icons/mdi/check";
  import MdiDelete from "~icons/mdi/delete";
  import MdiEdit from "~icons/mdi/edit";
  import MdiCalendar from "~icons/mdi/calendar";
  import MdiContentDuplicate from "~icons/mdi/content-duplicate";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { Badge } from "@/components/ui/badge";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import Currency from "~/components/global/Currency.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import { formattedServiceAmount } from "~/lib/garage-service";

  defineProps<{
    entry: MaintenanceEntryWithDetails;
    /** Shown on the item's own page, so the item is not named again. */
    onItem?: boolean;
    overdue?: boolean;
    completed?: boolean;
    canEnrich?: boolean;
    /** The service panel can open a record. */
    serviceReady?: boolean;
    /** The booking cannot be completed until its schedule is recovered. */
    hideComplete?: boolean;
  }>();
  const emit = defineEmits<{
    complete: [];
    details: [event: MouseEvent];
    enrich: [];
    edit: [];
    duplicate: [];
    delete: [];
  }>();
  const { t } = useI18n();
</script>

<template>
  <BaseCard :data-testid="`maintenance-entry-${entry.id}`" :class="{ 'border-destructive': overdue }">
    <BaseSectionHeader class="border-b p-6">
      <span class="mb-2">
        <span v-if="!onItem">
          <NuxtLink class="hover:underline" :to="`/item/${entry.itemID}/maintenance`">
            {{ entry.itemName }}
          </NuxtLink>
          -
        </span>
        {{ entry.name }}
      </span>
      <template #description>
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
                formattedServiceAmount(
                  entry.serviceCost.totalMinor,
                  entry.currencyExponent ?? 0,
                  entry.serviceCost.currency || "USD",
                  getLocaleCode()
                )
              }}
            </span>
          </Badge>
          <Badge v-if="!entry.serviceCost && entry.estimatedCost != null" variant="outline">
            {{ t("maintenance.modal.estimated_cost") }} · <Currency :amount="entry.estimatedCost" />
          </Badge>
          <Badge v-if="!entry.serviceCost && Number(entry.cost) && !entry.legacyCostEligible" variant="outline">
            {{ t("maintenance.modal.legacy_cost") }} · <Currency :amount="entry.cost" />
          </Badge>
          <TooltipProvider v-if="entry.countsAsSpend" :delay-duration="0">
            <Tooltip>
              <TooltipTrigger>
                <Badge>
                  <span v-if="entry.serviceCost?.totalMinor != null && entry.serviceCost.currency">{{
                    formattedServiceAmount(
                      entry.serviceCost.totalMinor,
                      entry.currencyExponent ?? 0,
                      entry.serviceCost.currency,
                      getLocaleCode()
                    )
                  }}</span>
                  <span v-else>
                    {{
                      t(entry.actualCost != null ? "maintenance.modal.actual_cost" : "maintenance.modal.legacy_cost")
                    }}
                    · <Currency :amount="entry.spendAmount ?? entry.cost" />
                  </span>
                </Badge>
              </TooltipTrigger>
              <TooltipContent> {{ $t("maintenance.modal.cost") }} </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        </div>
      </template>
    </BaseSectionHeader>
    <div :class="{ 'p-6': entry.description }">
      <Markdown :source="entry.description" />
    </div>
    <ButtonGroup class="flex flex-wrap justify-end p-4">
      <template v-if="entry.appointmentId">
        <Button
          v-if="!hideComplete"
          v-write-guard
          size="sm"
          :disabled="onItem && !serviceReady"
          @click="emit('complete')"
        >
          <MdiCheck />
          {{ $t("maintenance.list.complete") }}
        </Button>
      </template>
      <template v-else-if="entry.serviceVisitId">
        <Button v-if="onItem" size="sm" :disabled="!serviceReady" @click="emit('details', $event)">{{
          t("service_log.details")
        }}</Button>
        <Button v-else as-child size="sm">
          <NuxtLink :to="{ path: `/item/${entry.itemID}/maintenance`, query: { visit: entry.serviceVisitId } }">{{
            t("service_log.details")
          }}</NuxtLink>
        </Button>
      </template>
      <template v-else>
        <Button
          v-if="canEnrich"
          v-write-guard
          size="sm"
          variant="outline"
          :disabled="!serviceReady"
          @click="emit('enrich')"
          >{{ t("service_log.enrich") }}</Button
        >
        <Button size="sm" @click="emit('edit')">
          <MdiEdit />
          {{ $t("maintenance.list.edit") }}
        </Button>
        <Button v-if="!completed" v-write-guard size="sm" variant="outline" @click="emit('complete')">
          <MdiCheck />
          {{ $t("maintenance.list.complete") }}
        </Button>
        <Button v-write-guard size="sm" variant="outline" @click="emit('duplicate')">
          <MdiContentDuplicate />
          {{ $t("maintenance.list.duplicate") }}
        </Button>
        <Button v-write-guard size="sm" variant="destructive" @click="emit('delete')">
          <MdiDelete />
          {{ $t("maintenance.list.delete") }}
        </Button>
      </template>
    </ButtonGroup>
  </BaseCard>
</template>
