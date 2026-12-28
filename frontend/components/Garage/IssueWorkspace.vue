<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  import IssueInspectionsPanel from "~/components/Garage/IssueInspectionsPanel.vue";
  import IssuePanel from "~/components/Garage/IssuePanel.vue";
  import RestorationPanel from "~/components/Garage/RestorationPanel.vue";

  defineProps<{ groupId: string; itemId: string; currency: string; canWrite: boolean }>();
  const emit = defineEmits<{ count: [n: number] }>();
  const sections = ["issues", "inspections", "restoration"] as const;
  const section = ref<(typeof sections)[number]>("issues");
  const opened = reactive(new Set<(typeof sections)[number]>(["issues"]));
  watch(section, value => opened.add(value));
  const issuePanel = ref<InstanceType<typeof IssuePanel>>();
  const heading = useId();
  function showIssue(id: string) {
    section.value = "issues";
    void issuePanel.value?.openIssue(id);
  }

  defineExpose({
    refreshObservation: (issueId: string) => issuePanel.value?.refreshObservation(issueId),
    refreshSnapshots: () => issuePanel.value?.refreshSnapshots(),
  });
</script>

<template>
  <section :aria-labelledby="heading" class="space-y-4 rounded-lg border bg-card p-4 sm:p-5">
    <h2 :id="heading" class="text-lg font-semibold">{{ $t("garage.issues.workspace") }}</h2>
    <div class="flex flex-wrap gap-2">
      <Button
        v-for="name in sections"
        :key="name"
        type="button"
        :aria-pressed="section === name"
        :variant="section === name ? 'default' : 'outline'"
        @click="section = name"
      >
        {{ $t(`garage.issues.section.${name}`) }}
      </Button>
    </div>
    <IssuePanel
      v-show="section === 'issues'"
      ref="issuePanel"
      :group-id="groupId"
      :item-id="itemId"
      :can-write="canWrite"
      @count="value => emit('count', value)"
    />
    <IssueInspectionsPanel
      v-if="opened.has('inspections')"
      v-show="section === 'inspections'"
      :group-id="groupId"
      :item-id="itemId"
      :can-write="canWrite"
      @issue="showIssue"
    />
    <RestorationPanel
      v-if="opened.has('restoration')"
      v-show="section === 'restoration'"
      :group-id="groupId"
      :item-id="itemId"
      :can-write="canWrite"
      :currency="currency"
    />
  </section>
</template>
