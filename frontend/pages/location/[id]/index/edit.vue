<!-- eslint-disable @typescript-eslint/no-explicit-any -->
<script setup lang="ts">
  import ItemAttachmentFileDetails from "~/components/Item/AttachmentFileDetails.vue";
  import { attachmentCategoryLabel } from "~/lib/attachments/organization";
  import { AUTOMATIC_CATEGORY, linkCategory, uploadCategory } from "~/lib/attachments/upload";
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
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { Switch } from "@/components/ui/switch";
  import { Label } from "@/components/ui/label";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import MarkdownEditor from "~/components/Form/MarkdownEditor.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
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

  const entityTypeStore = useEntityTypeStore();

  const locationId = computed(() => canonicalRecordId(route.params.id as string));
  const pageContext = useItemDetailContext(locationId);
  const viewerDeletedIds = new Set<string>();
  const item = ref<EntityOut & { tagIds: string[] }>(null as never);
  usePageTitle(() => (item.value ? `${t("global.edit")}: ${item.value.name}` : null));
  const parent = ref<EntitySummary | null>(null);
  const saving = ref(false);
  const formToken = shallowRef(Symbol("location-edit"));
  const editingAttachment = shallowRef<ItemAttachment>();
  watch(
    [locationId, pageContext.scopeCurrent],
    () => {
      item.value = null as never;
      parent.value = null;
      saving.value = false;
      editingAttachment.value = undefined;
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
    },
    { immediate: true }
  );

  function saveLocation(redirect: boolean) {
    const target = pageContext.capture(locationId.value);
    return serially(() => putLocation(target, redirect));
  }

  async function putLocation(target: ReturnType<typeof pageContext.capture>, redirect: boolean) {
    if (!target.current() || item.value?.id !== target.id) return;
    const draft = item.value;
    const invalid = invalidNumberField(draft.fields);
    if (invalid) {
      toast.error(t("items.toast.whole_number", { name: invalid.name }));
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

    toast.success(t("locations.toast.location_updated"));
    if (isConvertingToItem) {
      navigateTo("/item/" + target.id);
    } else if (redirect) {
      navigateTo("/location/" + target.id);
    }
  }

  type NonNullableStringKeys<T> = Extract<keyof T, keyof { [K in keyof T as T[K] extends string ? K : never]: any }>;
  type NonNullableNumberKeys<T> = Extract<keyof T, keyof { [K in keyof T as T[K] extends number ? K : never]: any }>;
  type BooleanKeys<T> = Extract<keyof T, keyof { [K in keyof T as T[K] extends boolean ? K : never]: any }>;

  type TextFormField = {
    type: "text" | "textarea" | "markdown";
    label: string;
    ref: NonNullableStringKeys<EntityOut>;
    maxLength?: number;
    minLength?: number;
  };

  type NumberFormField = {
    type: "number";
    label: string;
    ref: NonNullableNumberKeys<EntityOut> | NonNullableStringKeys<EntityOut>;
  };

  interface BoolFormField {
    type: "checkbox";
    label: string;
    ref: BooleanKeys<EntityOut>;
  }

  type FormField = TextFormField | BoolFormField | NumberFormField;

  const mainFields: FormField[] = [
    {
      type: "text",
      label: "items.name",
      ref: "name",
      maxLength: 255,
      minLength: 1,
    },
    {
      type: "markdown",
      label: "items.description",
      ref: "description",
      maxLength: 1000,
    },
    {
      type: "markdown",
      label: "items.notes",
      ref: "notes",
      maxLength: 1000,
    },
    {
      type: "text",
      label: "items.asset_id",
      ref: "assetId",
    },
  ];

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
    if (pageContext.scopeCurrent.value && batch?.itemId === locationId.value && batch.form === formToken.value) {
      await saveLocation(false);
    }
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

  const confirm = useConfirm();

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
        <TooltipProvider :delay-duration="0">
          <Tooltip>
            <TooltipTrigger as-child>
              <Label class="flex cursor-pointer items-center gap-2 backdrop-blur-sm">
                <Switch v-model="preferences.editorAdvancedView" />
                {{ $t("items.advanced") }}
              </Label>
            </TooltipTrigger>
            <TooltipContent>{{ $t("items.show_advanced_view_options") }}</TooltipContent>
          </Tooltip>
        </TooltipProvider>
        <Button v-write-guard size="sm" :disabled="saving" @click="saveLocation(true)">
          <MdiLoading v-if="saving" class="animate-spin" />
          <MdiContentSaveOutline v-else />
          {{ $t("global.save") }}
        </Button>
      </div>
      <div v-if="!requestPending" class="space-y-6">
        <BaseCard class="overflow-visible">
          <template #title> {{ $t("locations.update_location") }} </template>
          <div class="mb-6 grid gap-4 border-t px-5 pt-2 md:grid-cols-2">
            <LocationSelector
              v-model="parent"
              :label="$t('components.location.selector.parent_location')"
              :current-location="item"
            />
            <TagSelector v-model="item.tagIds" :tags="tags" />
            <div class="flex flex-col gap-1">
              <Label class="px-1">{{ $t("global.entity_type") }}</Label>
              <EntitySelector
                :entity-types="entityTypeStore.allTypes"
                :selected-entity-type="item.entityType?.id"
                @entity-type-changed="id => (item.entityType = entityTypeStore.findById(id))"
              />
            </div>
          </div>

          <div class="border-t sm:p-0">
            <div v-for="field in mainFields" :key="field.ref" class="grid grid-cols-1 sm:divide-y">
              <div class="border-b px-4 pb-4 pt-2 sm:px-6">
                <FormTextArea
                  v-if="field.type === 'textarea'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <MarkdownEditor
                  v-else-if="field.type === 'markdown'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'text'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  type="text"
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'number'"
                  v-model.number="item[field.ref]"
                  type="number"
                  step="any"
                  :label="$t(field.label)"
                  inline
                />
                <FormCheckbox
                  v-else-if="field.type === 'checkbox'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                />
              </div>
            </div>
          </div>
        </BaseCard>

        <BaseCard v-if="preferences.editorAdvancedView" class="overflow-visible">
          <template #title> {{ $t("items.custom_fields") }} </template>
          <div class="space-y-4 divide-y border-t px-5">
            <div
              v-for="(field, idx) in item.fields"
              :key="`field-${idx}`"
              role="group"
              :aria-label="field.name"
              class="grid grid-cols-2 gap-2 pt-4 md:grid-cols-4"
            >
              <FormTextField v-model="field.name" :label="$t('global.name')" />
              <div class="col-span-3 flex items-end">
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
        </BaseCard>

        <Card class="overflow-visible shadow-xl" @dragover.prevent @drop.prevent="dropLocationAttachment">
          <div class="px-4 py-5 sm:px-6">
            <h3 class="text-lg font-medium leading-6">
              {{ $t("items.attachments") }}
            </h3>
            <p class="text-xs">
              {{ $t("items.changes_persisted_immediately") }}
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

          <div class="border-t p-4">
            <ul role="list" class="divide-y rounded-md border">
              <li
                v-for="attachment in item.attachments"
                :id="`attachment-${attachment.id}`"
                :key="attachment.id"
                class="grid grid-cols-6 justify-between py-3 pl-3 pr-4 text-sm"
              >
                <p class="col-span-4 my-auto">
                  <span>{{ attachment.title }}</span>
                  <ItemAttachmentFileDetails :attachment="attachment" />
                </p>
                <p class="my-auto">
                  {{ attachmentCategoryLabel(attachment, $t) }}
                </p>
                <div class="flex justify-end gap-2">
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
