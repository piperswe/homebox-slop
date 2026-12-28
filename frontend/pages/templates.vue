<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { ServerEvent, onServerEvent } from "@/composables/use-server-events";
  import MdiPlus from "~icons/mdi/plus";
  import { Button } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import TemplateCard from "~/components/Template/Card.vue";
  import TemplateCreateModal from "~/components/Template/CreateModal.vue";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  useHead({
    title: computed(() => `HomeBox | ${t("pages.templates.title")}`),
  });

  const api = useUserApi();
  const { openDialog } = useDialog();

  const loadTemplates = async () => unwrap(await api.templates.getAll());
  const { data: templates, pending, error } = useAsyncData("templates", loadTemplates);
  const refreshFailed = ref(false);
  const refresh = onDataRefresh(templates, pending, async () => {
    try {
      const data = await loadTemplates();
      refreshFailed.value = false;
      return data;
    } catch (error) {
      refreshFailed.value = true;
      throw error;
    }
  });
  const handleRefresh = () => void refresh().catch(() => {});
  onServerEvent(ServerEvent.EntityMutation, handleRefresh);
</script>
<template>
  <BaseContainer>
    <div class="mb-4 flex justify-between">
      <BaseSectionHeader as="h1">{{ $t("pages.templates.title") }}</BaseSectionHeader>
      <Button v-write-guard @click="openDialog(DialogID.CreateTemplate)">
        <MdiPlus class="mr-2" />
        {{ $t("global.create") }}
      </Button>
    </div>

    <TemplateCreateModal @created="handleRefresh" />

    <p v-if="(error && !templates) || refreshFailed" role="alert">{{ $t("components.template.toast.load_failed") }}</p>
    <div v-if="templates && templates.length > 0" class="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
      <TemplateCard
        v-for="tpl in templates"
        :key="tpl.id"
        :template="tpl"
        @deleted="handleRefresh"
        @duplicated="handleRefresh"
      />
    </div>

    <div v-else-if="templates && !pending" class="flex flex-col items-center justify-center py-12 text-center">
      <p class="mb-4 text-muted-foreground">{{ $t("pages.templates.no_templates") }}</p>
      <Button v-write-guard @click="openDialog(DialogID.CreateTemplate)">
        <MdiPlus class="mr-2" />
        {{ $t("components.template.create_modal.title") }}
      </Button>
    </div>
  </BaseContainer>
</template>
