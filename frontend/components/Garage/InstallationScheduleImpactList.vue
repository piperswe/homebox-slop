<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { baseRoute } from "~/lib/api/base";
  import type { InstallationScheduleImpact } from "~/lib/api/types/data-contracts";

  defineProps<{ impact?: InstallationScheduleImpact[] | null }>();
  const { t } = useI18n();
</script>

<template>
  <ul v-if="impact?.length" class="mt-2 space-y-2">
    <li v-for="item in impact" :key="item.itemId">
      <NuxtLink :to="baseRoute(`/item/${item.itemId}/maintenance`)" class="font-medium underline">{{
        item.itemName
      }}</NuxtLink>
      <p v-if="item.projectionLimited">
        {{ t("garage_parts.deadline_impact_unavailable") }}
      </p>
      <ul class="list-inside list-disc">
        <li v-for="deadline in item.deadlines" :key="JSON.stringify(deadline.occurrence)">
          {{ deadline.ruleName }} ·
          {{
            deadline.after?.due ||
            t(deadline.after?.review ? "garage_parts.schedule_review" : "garage_parts.deadline_changed")
          }}
        </li>
        <li v-for="booking in item.appointments" :key="booking.targetId">
          {{ booking.name }} · {{ booking.targetName }} · {{ fmtDate(booking.date) }}
          <span v-if="!item.projectionLimited && booking.wasAvailable && !booking.available"
            >· {{ t("garage_parts.booking_review") }}</span
          >
        </li>
      </ul>
    </li>
  </ul>
</template>
