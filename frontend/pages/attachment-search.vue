<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import ItemAttachmentFileDetails from "~/components/Item/AttachmentFileDetails.vue";
  import BaseContainer from "~/components/Base/Container.vue";
  import ItemImageDialog from "~/components/Item/ImageDialog.vue";
  import ItemVideoDialog from "~/components/Item/VideoDialog.vue";
  import ItemDocumentDialog from "~/components/Item/DocumentDialog.vue";
  import ItemDocumentPreviewButton from "~/components/Item/DocumentPreviewButton.vue";
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import { attachmentCategoryLabel, attachmentFilename, type AttachmentCatalog } from "~/lib/attachments/organization";
  import type { ItemAttachment } from "~/lib/api/types/data-contracts";

  definePageMeta({ middleware: ["auth"] });
  const api = useUserApi();
  const { t } = useI18n();
  usePageTitle(() => t("attachment_catalog.search_attachments"));
  const auth = useAuthContext();
  let scope = 0;
  const tenant = useViewPreferences();
  const catalog = shallowRef<AttachmentCatalog>();
  const form = reactive({
    query: "",
    category: "",
    description: "",
    dateFrom: "",
    dateTo: "",
    version: "",
    vendor: "",
    platform: "",
    os: "",
    osVersion: "",
    architecture: "",
  });
  const items = ref<(ItemAttachment & { entityId: string; isLocation: boolean })[]>([]);
  const counts = ref<Record<string, number>>({});
  const total = ref(0);
  const offset = ref(0);
  const pending = ref(false);
  const error = ref(false);
  const limit = 25;
  let generation = 0;

  async function search(next = 0) {
    const ticket = ++generation;
    pending.value = true;
    error.value = false;
    try {
      const result = await api.items.attachments.search({ ...form, offset: next, limit });
      if (ticket !== generation) return;
      if (result.error) {
        error.value = true;
        return;
      }
      offset.value = next;
      total.value = result.data.total;
      counts.value = result.data.categories;
      items.value = result.data.items;
    } finally {
      if (ticket === generation) pending.value = false;
    }
  }

  watch(
    [() => tenant.value.collectionId, () => auth.sessionVersion],
    async () => {
      const ticket = ++scope;
      generation++;
      pending.value = false;
      counts.value = {};
      total.value = 0;
      offset.value = 0;
      items.value = [];
      catalog.value = undefined;
      form.category = "";
      const result = await api.items.attachments.catalog(true);
      if (ticket !== scope) return;
      if (!result.error) catalog.value = result.data;
      await search();
    },
    { immediate: true }
  );
  onViewerAttachmentDeleted(({ attachmentId }) => {
    if (items.value.some(entry => entry.id === attachmentId)) void search(offset.value);
  });
</script>

<template>
  <ItemImageDialog />
  <ItemVideoDialog />
  <ItemDocumentDialog />
  <BaseContainer>
    <AppPageHeader
      :title="$t('attachment_catalog.search_attachments')"
      :back="{ to: '/search', label: $t('menu.search') }"
    />
    <form class="mb-4 grid gap-3 md:grid-cols-3" @submit.prevent="search()">
      <Label class="grid gap-1"
        >{{ $t("attachment_catalog.search_attachments") }}<Input v-model="form.query" type="search"
      /></Label>
      <Label class="grid gap-1"
        >{{ $t("components.item.upload_controls.category") }}
        <FormSelect
          v-model="form.category"
          :options="[
            { value: '', label: $t('attachment_catalog.show_all') },
            ...(catalog?.builtins ?? []).map(entry => ({
              value: entry.id,
              label: `${$t(`attachment_catalog.labels.${entry.id}`)} (${counts[entry.id] ?? 0})`,
            })),
            ...(catalog?.custom ?? []).map(entry => ({
              value: entry.id,
              label: `${entry.name} (${counts[entry.id] ?? 0})`,
            })),
          ]"
        />
      </Label>
      <Label
        v-for="[field, label] in [
          ['description', 'description'],
          ['dateFrom', 'date_from'],
          ['dateTo', 'date_to'],
          ['version', 'version'],
          ['vendor', 'fields.vendor'],
          ['osVersion', 'os_version'],
        ] as const"
        :key="field"
        class="grid gap-1"
      >
        {{ $t(`attachment_catalog.${label}`) }}
        <Input v-model="form[field]" :type="field.startsWith('date') ? 'date' : 'text'" />
      </Label>
      <Label
        v-for="[field, options] in [
          ['platform', catalog?.platforms],
          ['os', catalog?.operatingSystems],
          ['architecture', catalog?.architectures],
        ] as const"
        :key="field"
        class="grid gap-1"
      >
        {{ $t(`attachment_catalog.${field}`) }}
        <FormSelect
          v-model="form[field]"
          :options="[
            { value: '', label: $t('attachment_catalog.show_all') },
            ...(options ?? []).map(option => ({
              value: option,
              label: $t(`attachment_catalog.target_values.${option}`),
            })),
          ]"
        />
      </Label>
      <Button :disabled="pending" type="submit">{{ $t("attachment_catalog.search_attachments") }}</Button>
    </form>
    <p v-if="error" role="alert">{{ $t("items.toast.failed_load_items") }}</p>
    <p v-else-if="!pending && items.length === 0">{{ $t("items.no_attachments") }}</p>
    <ul v-else class="divide-y rounded border">
      <li v-for="entry in items" :key="entry.id" class="flex flex-wrap items-center gap-3 p-3">
        <div class="mr-auto min-w-0">
          <p>{{ entry.title }}</p>
          <NuxtLink
            class="text-sm underline"
            :to="`/${entry.isLocation ? 'location' : 'item'}/${entry.entityId}?tab=attachments`"
            >{{ $t("attachment_catalog.open_owner") }}</NuxtLink
          >
          <p class="text-sm text-muted-foreground">{{ attachmentCategoryLabel(entry, t) }}</p>
          <ItemAttachmentFileDetails :attachment="entry" />
        </div>
        <ItemDocumentPreviewButton :item-id="entry.entityId" :attachment="entry" />
        <Button v-if="entry.mimeType === 'link/url'" as-child variant="outline">
          <a
            :href="api.authURL(`/entities/${entry.entityId}/attachments/${entry.id}`)"
            target="_blank"
            rel="noopener noreferrer"
            >{{ $t("attachment_catalog.open_link") }}</a
          >
        </Button>
        <Button v-else as-child variant="outline">
          <a
            :href="api.authURL(`/entities/${entry.entityId}/attachments/${entry.id}`)"
            :download="attachmentFilename(entry)"
            >{{ $t("global.download") }}</a
          >
        </Button>
      </li>
    </ul>
    <div class="mt-4 flex gap-2">
      <Button :disabled="pending || offset === 0" variant="outline" @click="search(Math.max(0, offset - limit))">{{
        $t("attachment_catalog.previous")
      }}</Button>
      <Button :disabled="pending || offset + limit >= total" variant="outline" @click="search(offset + limit)">{{
        $t("attachment_catalog.next")
      }}</Button>
    </div>
  </BaseContainer>
</template>
