<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { MaintenanceEntryWithDetails } from "~~/lib/api/types/data-contracts";
  import MdiCheck from "~icons/mdi/check";
  import MdiContentDuplicate from "~icons/mdi/content-duplicate";
  import MdiDelete from "~icons/mdi/delete";
  import MdiEdit from "~icons/mdi/edit";
  import MdiPlus from "~icons/mdi/plus";
  import MoreActions from "~/components/App/MoreActions.vue";
  import ShortText from "~/components/Maintenance/ShortText.vue";
  import EntryBadges from "~/components/Maintenance/EntryBadges.vue";
  import { Button } from "@/components/ui/button";
  import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu";

  /** A planned task on the page of its vehicle, in as little height as it can take. */
  defineProps<{
    entry: MaintenanceEntryWithDetails;
    overdue?: boolean;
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
  <article
    :data-testid="`maintenance-entry-${entry.id}`"
    class="rounded-md border px-3 py-2"
    :class="{ 'border-destructive': overdue }"
  >
    <div class="flex items-start justify-between gap-2">
      <div class="min-w-0 space-y-1">
        <h3 class="break-words font-medium">{{ entry.name }}</h3>
        <EntryBadges :entry="entry" :overdue="overdue" />
      </div>
      <div class="flex shrink-0 gap-1">
        <Button
          v-if="entry.appointmentId ? !hideComplete : !entry.serviceVisitId"
          v-write-guard
          size="sm"
          variant="outline"
          :disabled="!!entry.appointmentId && !serviceReady"
          @click="emit('complete')"
        >
          <MdiCheck />
          {{ t("maintenance.list.complete") }}
        </Button>
        <Button
          v-else-if="entry.serviceVisitId"
          variant="outline"
          size="sm"
          :disabled="!serviceReady"
          @click="emit('details', $event)"
          >{{ t("service_log.details") }}</Button
        >
        <MoreActions v-if="!entry.appointmentId && !entry.serviceVisitId" class="size-8">
          <DropdownMenuItem v-if="canEnrich" v-write-guard :disabled="!serviceReady" @select="emit('enrich')">
            <MdiPlus />{{ t("service_log.enrich") }}
          </DropdownMenuItem>
          <DropdownMenuItem @select="emit('edit')"><MdiEdit />{{ t("maintenance.list.edit") }}</DropdownMenuItem>
          <DropdownMenuItem v-write-guard @select="emit('duplicate')">
            <MdiContentDuplicate />{{ t("maintenance.list.duplicate") }}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem v-write-guard variant="destructive" @select="emit('delete')">
            <MdiDelete />{{ t("maintenance.list.delete") }}
          </DropdownMenuItem>
        </MoreActions>
      </div>
    </div>
    <ShortText v-if="entry.description" :source="entry.description" :label="t('maintenance.modal.notes')" />
  </article>
</template>
