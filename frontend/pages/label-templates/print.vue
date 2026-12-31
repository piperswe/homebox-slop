<script setup lang="ts">
  import { TabsContent, TabsRoot } from "reka-ui";
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import DetailTabList from "~/components/Detail/TabList.vue";
  import PrintAssetRange from "~/components/LabelTemplate/Print/AssetRange.vue";
  import PrintItems from "~/components/LabelTemplate/Print/Items.vue";
  import PrintQueue from "~/components/LabelTemplate/Print/Queue.vue";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  usePageTitle(() => t("pages.label_templates.print.title"));

  const { count } = useLabelQueue();
  const tabs = computed(() => [
    { id: "items", label: "pages.label_templates.print.tabs.items" },
    { id: "assets", label: "pages.label_templates.print.tabs.assets" },
    { id: "queue", label: "pages.label_templates.print.tabs.queue", count: count.value },
  ]);
  const { selectedTab, selectTab } = useDetailTabs(tabs, "items");
  const bodies = { items: PrintItems, assets: PrintAssetRange, queue: PrintQueue };

  // A selection, a range or a running print outlives a look at another tab. It belongs to one collection and one
  // session, though: when either changes, everything starts anew.
  const auth = useAuthContext();
  const { tenant } = useGarageContext();
  const scope = computed(() => `${tenant.value}|${auth.sessionVersion}`);
  // Until the collection is known nothing can be picked, because it would be lost at that moment.
  const pending = collectionPending();
  const ready = ref(!pending);
  pending?.catch(() => false).then(() => (ready.value = true));
  const opened = ref(new Set([selectedTab.value]));
  watch(selectedTab, tab => opened.value.add(tab));
  watch(scope, () => (opened.value = new Set([selectedTab.value])), { flush: "sync" });
</script>

<template>
  <BaseContainer class="max-w-none">
    <AppPageHeader
      :title="$t('pages.label_templates.print.title')"
      :back="{ to: '/label-templates', label: $t('menu.label_templates') }"
    />
    <TabsRoot
      :key="scope"
      :model-value="selectedTab"
      :unmount-on-hide="false"
      activation-mode="manual"
      class="space-y-4"
      @update:model-value="selectTab"
    >
      <DetailTabList
        :tabs="tabs"
        :selected="selectedTab"
        :label="$t('pages.label_templates.print.title')"
        @select="selectTab"
      />
      <p v-if="!ready" role="status" class="text-sm text-muted-foreground">{{ $t("global.loading") }}</p>
      <TabsContent v-for="(body, id) in bodies" :key="id" :value="id">
        <component
          :is="body"
          v-if="ready && opened.has(id)"
          :visible="selectedTab === id"
          @attention="selectTab(id)"
          @queue="selectTab('queue')"
        />
      </TabsContent>
    </TabsRoot>
  </BaseContainer>
</template>
