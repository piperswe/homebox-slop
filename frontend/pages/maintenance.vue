<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import MdiPlus from "~icons/mdi/plus";
  import { Button } from "~/components/ui/button";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import MaintenanceListView from "~/components/Maintenance/ListView.vue";
  import UpcomingServicePanel from "~/components/Garage/UpcomingServicePanel.vue";

  const { t } = useI18n();
  const { openDialog } = useDialog();
  const { tenant } = useGarageContext();
  const upcoming = ref<InstanceType<typeof UpcomingServicePanel>>();
  const entries = ref<InstanceType<typeof MaintenanceListView>>();

  function createEntry() {
    openDialog(DialogID.EditMaintenance, {
      params: { type: "create" },
      onClose: created => {
        if (created) entries.value?.serviceChanged();
      },
    });
  }

  definePageMeta({
    middleware: ["auth"],
  });
  useHead({
    title: "HomeBox | " + t("menu.maintenance"),
  });
</script>

<template>
  <div>
    <BaseContainer class="flex flex-col gap-4">
      <AppPageHeader :title="$t('menu.maintenance')" class="mb-0">
        <template #actions>
          <Button v-write-guard :disabled="!tenant" @click="createEntry">
            <MdiPlus />
            {{ $t("global.create") }}
          </Button>
        </template>
      </AppPageHeader>
      <UpcomingServicePanel ref="upcoming" />
      <MaintenanceListView ref="entries" @service-changed="upcoming?.refresh()" />
    </BaseContainer>
  </div>
</template>
