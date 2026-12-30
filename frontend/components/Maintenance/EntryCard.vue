<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type { MaintenanceEntryWithDetails } from "~~/lib/api/types/data-contracts";
  import MdiCheck from "~icons/mdi/check";
  import MdiDelete from "~icons/mdi/delete";
  import MdiEdit from "~icons/mdi/edit";
  import MdiContentDuplicate from "~icons/mdi/content-duplicate";
  import { Button } from "@/components/ui/button";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import EntryBadges from "~/components/Maintenance/EntryBadges.vue";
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
        <EntryBadges :entry="entry" :overdue="overdue" :completed="completed" />
      </template>
    </BaseSectionHeader>
    <div :class="{ 'p-6': entry.description }">
      <Markdown :source="entry.description" />
    </div>
    <div class="grid grid-cols-2 gap-2 p-4 sm:flex sm:flex-wrap sm:justify-end">
      <template v-if="entry.appointmentId">
        <Button
          v-if="!hideComplete"
          v-write-guard
          variant="outline"
          size="sm"
          :disabled="onItem && !serviceReady"
          @click="emit('complete')"
        >
          <MdiCheck />
          {{ $t("maintenance.list.complete") }}
        </Button>
      </template>
      <template v-else-if="entry.serviceVisitId">
        <Button v-if="onItem" variant="outline" size="sm" :disabled="!serviceReady" @click="emit('details', $event)">{{
          t("service_log.details")
        }}</Button>
        <Button v-else variant="outline" as-child size="sm">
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
        <Button variant="outline" size="sm" @click="emit('edit')">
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
        <Button v-write-guard size="sm" variant="destructive-outline" @click="emit('delete')">
          <MdiDelete />
          {{ $t("maintenance.list.delete") }}
        </Button>
      </template>
    </div>
  </BaseCard>
</template>
