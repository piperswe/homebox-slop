<script setup lang="ts">
  import ItemAttachmentFileDetails from "~/components/Item/AttachmentFileDetails.vue";
  import { attachmentCategoryLabel } from "~/lib/attachments/organization";
  import { AUTOMATIC_CATEGORY, linkCategory, uploadCategory, withAdded } from "~/lib/attachments/upload";
  import ItemVideoUploadDialog from "~/components/Item/VideoUploadDialog.vue";
  import ItemAttachmentUploadControls from "~/components/Item/AttachmentUploadControls.vue";
  import ItemAttachmentMetadataEditor from "~/components/Item/AttachmentMetadataEditor.vue";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import type {
    ItemAttachment,
    EntityFieldData,
    EntityOut,
    EntitySummary,
    EntityUpdate,
  } from "~~/lib/api/types/data-contracts";
  import { useTagStore } from "~/stores/tags";
  import MdiLoading from "~icons/mdi/loading";
  import MdiDelete from "~icons/mdi/delete";
  import MdiPencil from "~icons/mdi/pencil";
  import MdiContentSaveOutline from "~icons/mdi/content-save-outline";
  import ItemDocumentPreviewButton from "~/components/Item/DocumentPreviewButton.vue";
  import ItemVideoDialog from "~/components/Item/VideoDialog.vue";
  import ItemImageDialog from "~/components/Item/ImageDialog.vue";
  import ItemDocumentDialog from "~/components/Item/DocumentDialog.vue";
  import { Button } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
  import { Label } from "@/components/ui/label";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import SameNameNote from "~/components/Form/SameNameNote.vue";
  import ItemEditField from "~/components/Item/EditField.vue";
  import ItemEditSection from "~/components/Item/EditSection.vue";
  import FormCustomFieldValue from "~/components/Form/CustomFieldValue.vue";
  import LocationSelector from "~/components/Location/Selector.vue";
  import TagSelector from "~/components/Tag/Selector.vue";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import { Card } from "~/components/ui/card";
  import PasteImageButton from "~/components/Form/PasteImageButton.vue";
  import EntitySelector from "~/components/Entity/Selector.vue";
  import { useEntityTypeStore } from "~/stores/entityTypes";
  import { useLocationStore } from "~/stores/locations";
  import type { ItemFormField } from "~/lib/item-form";
  import { canonicalRecordId, isEntityRecord } from "~~/lib/record-state";
  import { itemWrites } from "~~/lib/serial-queue";
  import { invalidNumberField } from "~/lib/custom-fields";

  const { t } = useI18n();

  const { openDialog, activeDialog, activeAlerts } = useDialog();

  definePageMeta({
    middleware: ["auth"],
  });

  const route = useRoute();
  const api = useUserApi();
  const preferences = useViewPreferences();
  const confirm = useConfirm();

  const entityTypeStore = useEntityTypeStore();

  const locationId = computed(() => canonicalRecordId(route.params.id as string));
  const pageContext = useItemDetailContext(locationId);
  const viewerDeletedIds = new Set<string>();
  const item = ref<EntityOut & { tagIds: string[] }>(null as never);
  usePageTitle(() => (item.value ? `${t("global.edit")}: ${item.value.name}` : null));
  const parent = ref<EntitySummary | null>(null);
  const saving = ref(false);
  let pristine = "";
  const fieldsOpen = ref(false);
  const formToken = shallowRef(Symbol("location-edit"));
  const editingAttachment = shallowRef<ItemAttachment>();
  const unsaved = useUnsavedChanges({
    changed: () => !!item.value && pageContext.sameScope() && draftSnapshot() !== pristine,
    busy: () => saving.value && pageContext.sameScope(),
  });
  watch(
    [locationId, pageContext.scopeCurrent],
    () => {
      item.value = null as never;
      parent.value = null;
      saving.value = false;
      editingAttachment.value = undefined;
      unsaved.reset();
      fieldsOpen.value = false;
      formToken.value = Symbol("location-edit");
    },
    { flush: "sync" }
  );

  const tagStore = useTagStore();
  const tags = computed(() => tagStore.tags);

  const { readOnly } = useConnectivity();
  const unavailable = useUnavailableOffline(
    () => {
      // Never over a form that has loaded meanwhile.
      if (!item.value) void refresh();
    },
    () => requestPending.value
  );
  const { state, loading, read, lost, retry } = useRecordState({
    scopeCurrent: pageContext.scopeCurrent,
    isRecord: isEntityRecord,
  });
  const {
    data: nullableItem,
    refresh,
    pending: requestPending,
  } = useAsyncData(
    () => `location-edit:${pageContext.scopeKey}:${locationId.value}`,
    async (_nuxt, { signal }) => {
      const target = pageContext.capture(locationId.value);
      loading();
      await itemWrites.idle();
      if (!target.current() || signal.aborted) return;
      const result = await read(target.id, () => api.items.get(target.id), signal);
      if (!target.current() || signal.aborted) return;
      if (result) unavailable(result);
      if (!result || result.error || !isEntityRecord(result.data, target.id)) {
        lost(target.id, result);
        return;
      }
      return { ...result.data, attachments: result.data.attachments.filter(a => !viewerDeletedIds.has(a.id)) };
    }
  );

  const serially = useSerialEntitySave();
  onViewerAttachmentDeleted(target => {
    if (!pageContext.scopeCurrent.value || locationId.value !== target.itemId) return;
    viewerDeletedIds.add(target.attachmentId);
    if (item.value?.id === target.itemId) {
      item.value.attachments = item.value.attachments.filter(a => a.id !== target.attachmentId);
    }
  });

  watch(
    nullableItem,
    fetched => {
      if (!fetched || !pageContext.scopeCurrent.value || fetched.id !== locationId.value) return;
      parent.value = fetched.parent ?? null;
      item.value = {
        ...fetched,
        fields: fetched.fields ?? [],
        tagIds: fetched.tags?.map(tag => tag.id) ?? [],
      };
      fieldsOpen.value = item.value.fields.length > 0;
      pristine = draftSnapshot();
    },
    { immediate: true }
  );

  /** What the form holds. Attachments are stored on their own, so they are not part of it. */
  function draftSnapshot() {
    const { name, description, notes, assetId, entityType, tagIds, fields } = item.value;
    // A cleared Markdown field is null.
    const texts = [name, description, notes, assetId].map(text => text ?? "");
    return JSON.stringify([texts, entityType?.id, [...tagIds].sort(), parent.value?.id ?? null, fields]);
  }

  function saveLocation(redirect: boolean) {
    if (saving.value || uploader.busy.value || creatingTag.value) return;
    const target = pageContext.capture(locationId.value);
    return serially(() => putLocation(target, redirect));
  }

  async function putLocation(target: ReturnType<typeof pageContext.capture>, redirect: boolean) {
    if (!target.current() || item.value?.id !== target.id) return;
    const draft = item.value;
    const sent = draftSnapshot();
    const invalid = invalidNumberField(draft.fields);
    if (invalid) {
      toast.error(t("items.toast.whole_number", { name: invalid.name }));
      fieldsOpen.value = true;
      return;
    }
    const isConvertingToItem = !draft.entityType?.isLocation;
    const payload: EntityUpdate = {
      ...draft,
      parentId: parent.value?.id || null,
      tagIds: draft.tagIds,
      assetId: draft.assetId,
      purchasePrice: draft.purchasePrice || 0,
      estimatedMarketValue: draft.estimatedMarketValue ?? null,
      soldPrice: draft.soldPrice || 0,
      syncChildEntityLocations: draft.syncChildEntityLocations,
      entityTypeId: draft.entityType!.id,
      fields: draft.fields,
    };

    saving.value = true;
    const result = await api.items.update(target.id, payload).catch(() => null);
    if (!target.current()) return;
    saving.value = false;
    if (!result || result.error || result.data?.id !== target.id) {
      toast.error(t("locations.toast.failed_update_location"));
      return;
    }

    pristine = sent;
    toast.success(t("locations.toast.location_updated"));
    if (isConvertingToItem || redirect) {
      unsaved.settled();
      await navigateTo((isConvertingToItem ? "/item/" : "/location/") + target.id);
    }
  }

  const nameField: ItemFormField = { type: "text", label: "items.name", ref: "name", maxLength: 255, minLength: 1 };
  const mainFields = [
    { type: "markdown", label: "items.description", ref: "description", maxLength: 1000 },
    { type: "markdown", label: "items.notes", ref: "notes", maxLength: 1000 },
    { type: "text", label: "items.asset_id", ref: "assetId" },
  ] satisfies ItemFormField[];

  const typeFieldId = useId();
  const typeLabel = computed(() =>
    t(item.value?.entityType?.isLocation === false ? "global.entity_type" : "global.type")
  );
  const creatingTag = ref(false);

  /** The locations that are where this one would be. */
  const locationStore = useLocationStore();
  const siblings = computed(() =>
    locationStore.allLocations.filter(location => (location.parent?.id ?? null) === (parent.value?.id ?? null))
  );

  // - Attachments
  const uploader = useAttachmentUploader(locationId, "location");
  const attachmentCategory = ref<string>(AUTOMATIC_CATEGORY);

  async function pastePhotos(files: File[]) {
    if (pageContext.scopeCurrent.value && item.value?.id === locationId.value) {
      const { type, customCategoryId } = uploadCategory(attachmentCategory.value);
      await uploader.upload(files, type, { customCategoryId, form: formToken.value });
    }
  }

  usePasteImage(pastePhotos, () => !activeDialog.value && activeAlerts.value.length === 0);

  watch(uploader.stored, upload => {
    if (
      pageContext.scopeCurrent.value &&
      upload?.itemId === locationId.value &&
      item.value?.id === upload.itemId &&
      !item.value.attachments.some(entry => entry.id === upload.attachment.id)
    ) {
      item.value.attachments.push(upload.attachment);
    }
  });
  watch(uploader.finished, async batch => {
    // Files are stored on their own. What is typed in the form waits for Save.
    if (!batch?.needsRefresh || batch.itemId !== locationId.value) return;
    const target = pageContext.capture(batch.itemId);
    const seq = uploader.stored.value?.seq ?? 0;
    const result = await api.items.get(target.id).catch(() => null);
    if (!target.current() || item.value?.id !== target.id) return;
    if (!result || result.error || !isEntityRecord(result.data, target.id)) {
      toast.error(t("locations.load_error"));
      return;
    }
    item.value.attachments = withAdded(result.data.attachments, uploader.storedSince(seq, target.id)).filter(
      entry => !viewerDeletedIds.has(entry.id)
    );
  });

  async function dropLocationAttachment(event: DragEvent) {
    const transfer = event.dataTransfer;
    const target = pageContext.capture(locationId.value);
    if (!transfer || !target.current() || item.value?.id !== target.id) return;
    const choice = attachmentCategory.value;
    if (transfer.files.length > 0) {
      const { type, customCategoryId } = uploadCategory(choice);
      await uploader.upload(Array.from(transfer.files), type, { customCategoryId, form: formToken.value });
      return;
    }
    const dropped =
      transfer
        .getData("text/uri-list")
        .split("\n")
        .find(line => line && !line.startsWith("#")) ?? transfer.getData("text/plain");
    const url = URL.parse(dropped.trim());
    if (!url || !["http:", "https:"].includes(url.protocol) || readOnly.value) return;
    const { type, customCategoryId } = linkCategory(choice);
    const result = await api.items.attachments
      .addExternalLink(
        target.id,
        "link",
        url.href,
        url.hostname + url.pathname,
        type,
        customCategoryId ? { customCategoryId } : undefined
      )
      .catch(() => null);
    if (!target.current() || item.value?.id !== target.id) return;
    if (!result || result.error) toast.error(t("items.toast.failed_upload_attachment"));
    else item.value.attachments = result.data.attachments;
  }

  async function deleteAttachment(attachmentId: string) {
    const target = pageContext.capture(locationId.value);
    const confirmed = await confirm.open({
      title: t("confirm.delete_attachment"),
      message: t("items.delete_attachment_confirm"),
      tone: "destructive",
    });
    if (confirmed.isCanceled || !target.current() || item.value?.id !== target.id) return;

    const result = await api.items.attachments.delete(target.id, attachmentId).catch(() => null);
    if (!target.current() || item.value?.id !== target.id) return;
    if (!result || result.status !== 204) {
      toast.error(t("items.toast.failed_delete_attachment"));
      return;
    }

    toast.success(t("items.toast.attachment_deleted"));
    viewerDeletedIds.add(attachmentId);
    uploader.remove(attachmentId);
    item.value.attachments = item.value.attachments.filter(a => a.id !== attachmentId);
  }

  function openAttachmentEditDialog(attachment: ItemAttachment) {
    editingAttachment.value = attachment;
    openDialog(DialogID.AttachmentEdit);
  }

  function addField() {
    item.value.fields.push({
      id: null,
      name: t("components.template.form.field_name"),
      type: "text",
      textValue: "",
      numberValue: 0,
      booleanValue: false,
      timeValue: null,
    } as unknown as EntityFieldData);
  }

  async function keyboardSave(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s" && !e.repeat) {
      e.preventDefault();
      await saveLocation(!e.shiftKey);
    }
  }

  onMounted(() => {
    window.addEventListener("keydown", keyboardSave);
  });

  onUnmounted(() => {
    window.removeEventListener("keydown", keyboardSave);
  });
</script>

<template>
  <DetailStatus v-if="!item" record="location" :state="state" @retry="retry(refresh)" />
  <div v-else class="pb-8">
    <ItemImageDialog />
    <ItemDocumentDialog />
    <ItemVideoDialog />
    <AppPageHeader
      :title="`${$t('global.edit')}: ${item.name}`"
      :back="{ to: `/location/${locationId}`, label: nullableItem?.name ?? item.name }"
    />
    <ItemAttachmentMetadataEditor
      :entity-id="locationId"
      :attachment="editingAttachment"
      @updated="item.attachments = $event"
    />

    <section class="relative">
      <div
        class="sticky z-10 my-4 flex items-center justify-between gap-2"
        :class="{
          'top-[calc(var(--header-height-mobile)+0.25rem)] sm:top-[calc(var(--header-height)+0.25rem)]':
            !preferences.displayLegacyHeader,
          'top-1': preferences.displayLegacyHeader,
        }"
      >
        <span class="grow" />
        <Button size="sm" variant="outline" :disabled="saving" @click="navigateTo(`/location/${locationId}`)">
          {{ $t("global.cancel") }}
        </Button>
        <Button
          v-write-guard
          size="sm"
          :disabled="saving || readOnly || uploader.busy.value || creatingTag"
          @click="saveLocation(true)"
        >
          <MdiLoading v-if="saving" class="animate-spin" />
          <MdiContentSaveOutline v-else />
          {{ $t("global.save") }}
        </Button>
      </div>
      <div v-if="!requestPending" class="space-y-6" :inert="saving">
        <BaseCard class="overflow-visible">
          <template #title> {{ $t("locations.update_location") }} </template>
          <div class="grid gap-x-6 gap-y-5 border-t px-4 py-5 sm:px-6 md:grid-cols-2">
            <div class="min-w-0 md:col-span-2">
              <ItemEditField v-model="item.name" :field="nameField" />
              <SameNameNote :name="item.name" :siblings="siblings" :self="item.id" />
            </div>
            <LocationSelector
              v-model="parent"
              :label="$t('components.location.selector.parent_location')"
              :current-location="item"
            />
            <div class="flex min-w-0 flex-col gap-1.5">
              <Label :for="typeFieldId" class="px-1">{{ typeLabel }}</Label>
              <EntitySelector
                :id="typeFieldId"
                :label="typeLabel"
                :entity-types="entityTypeStore.allTypes"
                :selected-entity-type="item.entityType?.id"
                @entity-type-changed="id => (item.entityType = entityTypeStore.findById(id))"
              />
            </div>
            <TagSelector v-model="item.tagIds" class="md:col-span-2" :tags="tags" @creating="creatingTag = $event" />
            <ItemEditField v-for="field in mainFields" :key="field.ref" v-model="item[field.ref]" :field="field" />
          </div>
        </BaseCard>

        <ItemEditSection
          v-model:open="fieldsOpen"
          section="custom-fields"
          :title="$t('items.custom_fields')"
          :filled="item.fields.length > 0"
        >
          <div class="space-y-4 divide-y px-5">
            <div
              v-for="(field, idx) in item.fields"
              :key="`field-${idx}`"
              role="group"
              :aria-label="field.name"
              class="grid gap-2 pt-4 md:grid-cols-4"
            >
              <FormTextField v-model="field.name" :label="$t('global.name')" />
              <div class="flex items-end md:col-span-3">
                <FormCustomFieldValue v-model="item.fields[idx]!" />
                <Tooltip>
                  <TooltipTrigger as-child>
                    <Button
                      size="icon"
                      variant="outline"
                      class="ml-2"
                      :aria-label="$t('global.remove')"
                      @click="item.fields.splice(idx, 1)"
                    >
                      <MdiDelete />
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>{{ $t("global.delete") }}</TooltipContent>
                </Tooltip>
              </div>
            </div>
          </div>
          <div class="mt-4 flex justify-end px-5 pb-4">
            <Button variant="outline" size="sm" @click="addField">
              {{ $t("components.template.form.add_field") }}
            </Button>
          </div>
        </ItemEditSection>

        <Card class="overflow-visible shadow-xl" @dragover.prevent @drop.prevent="dropLocationAttachment">
          <div class="px-4 py-5 sm:px-6">
            <h3 class="text-lg font-medium leading-6">
              {{ $t("items.attachments") }}
            </h3>
            <p class="text-xs">
              {{ $t("items.edit.attachments_saved") }}
            </p>
          </div>
          <div class="border-t p-4">
            <div class="flex flex-col items-center gap-2">
              <ItemAttachmentUploadControls :key="item.id" v-model="attachmentCategory" :form="formToken" dropzone />
              <div v-write-guard class="contents">
                <PasteImageButton @paste="pastePhotos" />
              </div>
            </div>
          </div>

          <div v-if="item.attachments.length" class="border-t p-4">
            <ul role="list" class="divide-y rounded-md border">
              <li
                v-for="attachment in item.attachments"
                :id="`attachment-${attachment.id}`"
                :key="attachment.id"
                class="flex flex-wrap items-center justify-end gap-2 py-3 pl-3 pr-4 text-sm"
              >
                <!-- On a phone the name takes its own line, so the buttons never crowd it. -->
                <p class="min-w-0 basis-full break-words sm:flex-1 sm:basis-0">
                  <span>{{ attachment.title }}</span>
                  <ItemAttachmentFileDetails :attachment="attachment" />
                </p>
                <p class="mr-auto sm:mr-2">
                  {{ attachmentCategoryLabel(attachment, $t) }}
                </p>
                <div class="flex shrink-0 justify-end gap-2">
                  <ItemDocumentPreviewButton :item-id="item.id" :attachment="attachment" />
                  <Tooltip>
                    <TooltipTrigger as-child>
                      <Button
                        v-write-guard
                        variant="outline"
                        size="icon"
                        :aria-label="$t('global.edit')"
                        @click="openAttachmentEditDialog(attachment)"
                      >
                        <MdiPencil />
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>{{ $t("global.edit") }}</TooltipContent>
                  </Tooltip>
                  <Tooltip>
                    <TooltipTrigger as-child>
                      <Button
                        v-write-guard
                        variant="destructive-outline"
                        size="icon"
                        :aria-label="$t('global.delete')"
                        @click="deleteAttachment(attachment.id)"
                      >
                        <MdiDelete />
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>{{ $t("global.delete") }}</TooltipContent>
                  </Tooltip>
                </div>
              </li>
            </ul>
          </div>
        </Card>
      </div>
    </section>
    <ItemVideoUploadDialog />
  </div>
</template>
