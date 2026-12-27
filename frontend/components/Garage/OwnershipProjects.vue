<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import OwnershipAmounts from "~/components/Garage/OwnershipAmounts.vue";
  import type { OwnershipReport } from "~/lib/api/types/data-contracts";
  import { formattedServiceAmount } from "~/lib/garage-service";

  defineProps<{ report: OwnershipReport }>();
  const { t } = useI18n();
</script>

<template>
  <section v-if="report.projects.length" class="space-y-3 rounded-lg border p-3">
    <h3 class="font-medium">{{ t("ownership.projects.title") }}</h3>
    <p v-if="report.projectAllocationGaps" class="text-sm text-muted-foreground">
      {{ t("ownership.projects.shared_actual", { count: report.projectAllocationGaps }) }}
    </p>
    <p v-if="report.projectionGaps" class="text-sm text-muted-foreground">
      {{ t("ownership.projects.unpriced", { count: report.projectionGaps }) }}
    </p>
    <ul class="divide-y">
      <li v-for="project in report.projects" :key="project.id" class="space-y-2 py-2">
        <h4 class="break-words font-medium">
          <NuxtLink v-if="!report.itemId" :to="`/garage/${project.itemId}`" class="underline">{{
            project.name
          }}</NuxtLink>
          <template v-else>{{ project.name }}</template>
        </h4>
        <dl class="grid gap-2 text-sm sm:grid-cols-2 lg:grid-cols-5">
          <div>
            <dt class="text-muted-foreground">{{ t("ownership.projects.budget") }}</dt>
            <dd v-if="project.budget">
              {{
                formattedServiceAmount(
                  project.budget.amountMinor,
                  project.budget.currencyExponent,
                  project.budget.currency,
                  getLocaleCode()
                )
              }}
            </dd>
            <dd v-else>{{ t("ownership.missing_amount") }}</dd>
          </div>
          <div>
            <dt class="text-muted-foreground">{{ t("ownership.projects.estimate") }}</dt>
            <dd><OwnershipAmounts :amounts="project.estimates" /></dd>
          </div>
          <div>
            <dt class="text-muted-foreground">{{ t("ownership.projects.commitment") }}</dt>
            <dd><OwnershipAmounts :amounts="project.commitments" /></dd>
          </div>
          <div>
            <dt class="text-muted-foreground">{{ t("ownership.projects.actual") }}</dt>
            <dd><OwnershipAmounts :amounts="project.actual.amounts" /></dd>
          </div>
          <div>
            <dt class="text-muted-foreground">{{ t("ownership.projects.projected") }}</dt>
            <dd><OwnershipAmounts :amounts="project.projected" /></dd>
          </div>
        </dl>
      </li>
    </ul>
  </section>
</template>
