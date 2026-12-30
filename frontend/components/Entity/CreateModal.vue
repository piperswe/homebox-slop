<template>
  <BaseModal :dialog-id="DialogID.CreateEntity">
    <template #title>{{ title }}</template>
    <template #header-actions>
      <div class="flex flex-wrap gap-2">
        <TooltipProvider :delay-duration="0">
          <!-- Template selector button (brings its own tooltip) -->
          <TemplateSelector
            v-if="!selectedEntityType?.isLocation"
            v-model="selectedTemplate"
            compact
            @template-selected="handleTemplateSelected"
          />

          <!-- Locations have no product barcode. -->
          <template v-if="!selectedEntityType?.isLocation">
            <Tooltip>
              <TooltipTrigger as-child>
                <Button variant="outline" :disabled="loading" size="sm" @click="openQrScannerPage()">
                  <MdiBarcodeScan aria-hidden="true" />
                  {{ $t("components.entity.create_modal.scan_barcode") }}
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                <p>
                  {{ $t("components.entity.create_modal.product_tooltip_scan_barcode") }}
                </p>
              </TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger as-child>
                <Button variant="outline" :disabled="loading" size="sm" @click="openBarcodeDialog()">
                  <MdiBarcode aria-hidden="true" />
                  {{ $t("components.entity.create_modal.enter_barcode") }}
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                <p>
                  {{ $t("components.entity.create_modal.product_tooltip_input_barcode") }}
                </p>
              </TooltipContent>
            </Tooltip>
          </template>
        </TooltipProvider>
      </div>
    </template>

    <form class="flex min-w-0 flex-col gap-2" @submit.prevent="submit()" @input="cancelQueued">
      <div class="flex flex-col gap-1">
        <Label :for="typeFieldId" class="px-1">{{ typeLabel }}</Label>
        <EntitySelector
          :id="typeFieldId"
          :label="typeLabel"
          :selected-entity-type="selectedEntityType?.id"
          :entity-types="subItemCreate ? entityTypes.filter(t => !t.isLocation) : entityTypes"
          @entity-type-changed="onEntityTypeChanged"
        />
      </div>
      <LocationSelector
        ref="locationField"
        v-model="form.location"
        :error="locationMissing ? $t('components.entity.create_modal.toast.please_select_location') : undefined"
        @update:model-value="
          cancelQueued();
          locationChosen = !!$event?.id;
        "
      />

      <!-- Template Info Display - Collapsible banner with distinct styling -->
      <div v-if="templateData" class="rounded-lg border-l-4 border-l-primary bg-primary/5 p-3">
        <div class="flex items-start justify-between gap-2">
          <div class="flex flex-1 items-start gap-2">
            <MdiFileDocumentOutline class="mt-0.5 size-4 shrink-0 text-primary" />
            <div class="flex-1">
              <h4 class="text-sm font-medium text-foreground">
                {{
                  $t("components.template.using_template", {
                    name: templateData.name,
                  })
                }}
              </h4>
              <button
                type="button"
                class="mt-1 flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
                @click="showTemplateDetails = !showTemplateDetails"
              >
                <span v-if="!showTemplateDetails">{{ $t("components.template.show_defaults") }}</span>
                <span v-else>{{ $t("components.template.hide_defaults") }}</span>
                <MdiChevronDown class="size-4 transition-transform" :class="{ 'rotate-180': showTemplateDetails }" />
              </button>
            </div>
          </div>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            class="size-7 shrink-0"
            :aria-label="$t('components.entity.create_modal.clear_template')"
            @click="clearTemplate"
          >
            <MdiClose class="size-4" />
          </Button>
        </div>

        <!-- Collapsible details section -->
        <div v-if="showTemplateDetails" class="mt-3 border-t border-primary/20 pt-3">
          <div class="flex flex-col gap-2 text-xs text-muted-foreground">
            <p v-if="templateData.description" class="text-muted-foreground">
              {{ templateData.description }}
            </p>
            <div class="grid grid-cols-2 gap-x-4 gap-y-1">
              <div v-if="templateData.defaultName">
                <span class="font-medium">{{ $t("global.name") }}:</span>
                {{ templateData.defaultName }}
              </div>
              <div>
                <span class="font-medium">{{ $t("global.quantity") }}:</span>
                {{ templateData.defaultQuantity }}
              </div>
              <div>
                <span class="font-medium">{{ $t("global.insured") }}:</span>
                {{ templateData.defaultInsured ? $t("global.yes") : $t("global.no") }}
              </div>
              <div v-if="templateData.defaultManufacturer">
                <span class="font-medium">{{ $t("components.template.form.manufacturer") }}:</span>
                {{ templateData.defaultManufacturer }}
              </div>
              <div v-if="templateData.defaultModelNumber">
                <span class="font-medium">{{ $t("components.template.form.model_number") }}:</span>
                {{ templateData.defaultModelNumber }}
              </div>
              <div v-if="templateData.defaultLifetimeWarranty">
                <span class="font-medium">{{ $t("components.template.form.lifetime_warranty") }}:</span>
                {{ $t("global.yes") }}
              </div>
              <div v-if="templateData.defaultLocation">
                <span class="font-medium">{{ $t("components.template.form.location") }}:</span>
                {{ templateData.defaultLocation.name }}
              </div>
            </div>
            <div v-if="templateData.defaultTags && templateData.defaultTags.length > 0" class="mt-1">
              <span class="font-medium">{{ $t("global.tags") }}:</span>
              {{ templateData.defaultTags.map((t: any) => t.name).join(", ") }}
            </div>
            <div v-if="templateData.defaultDescription" class="mt-1">
              <p class="font-medium">{{ $t("components.template.form.item_description") }}:</p>
              <p class="ml-2">{{ templateData.defaultDescription }}</p>
            </div>
            <div v-if="templateData.fields && templateData.fields.length > 0" class="mt-1">
              <p class="font-medium">{{ $t("components.template.form.custom_fields") }}:</p>
              <ul class="ml-4 flex list-none flex-col gap-1">
                <li v-for="field in templateData.fields" :key="field.id">
                  <span class="font-medium">{{ field.name }}:</span>
                  <span> {{ templateFieldText(field) || $t("components.template.empty_value") }}</span>
                </li>
              </ul>
            </div>
          </div>
        </div>
      </div>

      <ItemSelector
        v-if="subItemCreate"
        v-model="parent"
        v-model:search="query"
        :label="$t('components.entity.create_modal.parent_item')"
        :items="results"
        item-text="name"
        :no-results-text="$t('components.entity.create_modal.item_selector_no_results_text')"
        :is-loading="isLoading"
        :search-outcome="searchOutcome"
        :trigger-search="triggerSearch"
        @update:model-value="cancelQueued"
      />
      <FormTextField
        ref="nameInput"
        v-model="form.name"
        :trigger-focus="focused"
        :autofocus="focused"
        :label="
          $t('components.entity.create_modal.entity_name', {
            type: selectedEntityType?.name ?? '',
          })
        "
        :max-length="255"
        :min-length="1"
        @update:model-value="edits.name++"
      />
      <SameNameNote v-if="selectedEntityType?.isLocation" :name="form.name" :siblings="siblings" />
      <FormTextField
        v-if="!selectedEntityType?.isLocation"
        v-model.number="form.quantity"
        :label="
          $t('components.entity.create_modal.entity_quantity', {
            type: selectedEntityType?.name ?? t('global.entity'),
          })
        "
        type="number"
        step="any"
        :min="0"
        @update:model-value="edits.quantity++"
      />
      <FormTextField
        v-if="!selectedEntityType?.isLocation"
        v-model="form.barcode"
        inputmode="numeric"
        :label="$t('components.entity.create_modal.product_barcode')"
      />
      <FormTextArea
        v-model="form.description"
        :label="
          $t('components.entity.create_modal.entity_description', {
            type: selectedEntityType?.name ?? t('global.entity'),
          })
        "
        :max-length="1000"
        @update:model-value="edits.description++"
      />
      <TagSelector
        :key="draftKey"
        v-model="form.tags"
        :tags="tags ?? []"
        @update:model-value="chooseTags"
        @creating="createTag"
        @created="tagCreated"
      />
      <TagSuggestions
        v-if="activeDialog === DialogID.CreateEntity && selectedEntityType && !selectedEntityType.isLocation"
        v-model="form.tags"
        :item="form"
        :photos="form.photos"
        @update:model-value="chooseTags"
      />
      <PhotoUploader
        :label="
          $t('components.entity.create_modal.entity_photo', {
            type: selectedEntityType?.name ?? t('global.entity'),
          })
        "
        :button-label="$t('components.entity.create_modal.upload_photos')"
        :receive="receivePhotos"
      />
      <div class="mt-4 flex flex-row-reverse">
        <ButtonGroup>
          <Button :disabled="loading || !!queued" type="submit" class="group">
            <MdiLoading v-if="queued" class="mx-2 size-5 animate-spin" aria-hidden="true" />
            <div v-else class="relative mx-2">
              <div
                class="absolute inset-0 flex items-center justify-center transition-transform duration-300 group-hover:rotate-[360deg]"
              >
                <MdiPackageVariant class="size-5 group-hover:hidden" />
                <MdiPackageVariantClosed class="hidden size-5 group-hover:block" />
              </div>
            </div>
            {{ $t("global.add") }}
          </Button>
          <Button variant="outline" :disabled="loading || !!queued" type="button" @click="submit(false)">
            {{ $t("global.create_and_add") }}
          </Button>
        </ButtonGroup>
      </div>
      <p role="status" class="text-right text-sm text-muted-foreground empty:hidden">
        {{ queued ? $t("components.entity.create_modal.preparing") : "" }}
      </p>

      <PhotoUploaderPreview
        :photos="form.photos"
        @delete="
          cancelQueued();
          deletePhotoAt($event);
        "
        @rotate="rotatePhotoAt"
        @set-primary="setPrimaryPhotoAt"
      />
    </form>
  </BaseModal>
</template>

<script setup lang="ts">
  import { newUUID } from "~/lib/uuid";
  import { customFieldText } from "~/lib/custom-fields";
  import { useI18n } from "vue-i18n";
  import { DialogID, type DialogParamsMap } from "@/components/ui/dialog-provider/utils";
  import { toast } from "@/components/ui/sonner";
  import { Button, ButtonGroup } from "~/components/ui/button";
  import { Label } from "~/components/ui/label";
  import BaseModal from "@/components/App/CreateModal.vue";
  import type {
    BarcodeProduct,
    EntityCreate,
    EntityFieldData,
    EntityTemplateOut,
    TemplateField,
    EntityTemplateSummary,
    EntityOut,
    EntitySummary,
    EntityTypeSummary,
  } from "~~/lib/api/types/data-contracts";
  import { useTagStore } from "~/stores/tags";
  import { useLocationStore } from "~~/stores/locations";
  import MdiBarcode from "~icons/mdi/barcode";
  import MdiBarcodeScan from "~icons/mdi/barcode-scan";
  import MdiPackageVariant from "~icons/mdi/package-variant";
  import MdiPackageVariantClosed from "~icons/mdi/package-variant-closed";
  import MdiFileDocumentOutline from "~icons/mdi/file-document-outline";
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import MdiClose from "~icons/mdi/close";
  import MdiLoading from "~icons/mdi/loading";
  import { AttachmentTypes } from "~~/lib/api/types/non-generated";
  import { useDialog, useDialogHotkey } from "~/components/ui/dialog-provider";
  import TagSuggestions from "~/components/Tag/Suggestions.vue";
  import TagSelector from "~/components/Tag/Selector.vue";
  import ItemSelector from "~/components/Item/Selector.vue";
  import TemplateSelector from "~/components/Template/Selector.vue";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "~/components/ui/tooltip";
  import LocationSelector from "~/components/Location/Selector.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import SameNameNote from "~/components/Form/SameNameNote.vue";
  import PhotoUploader from "~/components/Form/PhotoUploader.vue";
  import PhotoUploaderPreview from "~/components/Form/PhotoUploaderPreview.vue";
  import {
    deletePhoto,
    dataURLtoFile,
    rotatePhotoPreview,
    setPrimaryPhoto,
    type PhotoPreview,
  } from "~/components/Form/photo-uploader";
  import { useEntityTypeStore } from "~~/stores/entityTypes";
  import {
    barcodesEquivalent,
    displaceTemplateBarcode,
    parseProductBarcode,
    PRODUCT_BARCODE_RAW_FIELD,
    setProductBarcode,
    templateBarcode as barcodeOfTemplate,
    type ProductBarcode,
  } from "~~/lib/product-barcode";
  import { inheritedLocationForChild } from "~~/lib/inherited-location";
  import { mergeBlankOnly, type AutoFilled } from "~~/lib/product-merge";
  import { canonicalRecordId } from "~~/lib/record-state";
  import EntitySelector from "~/components/Entity/Selector.vue";

  const { t } = useI18n();
  const { activeDialog, openDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  useDialogHotkey(DialogID.CreateEntity, { code: "Digit1", shift: true }, () => ({
    baseType: "item",
  }));
  useDialogHotkey(DialogID.CreateEntity, { code: "Digit2", shift: true }, () => ({
    baseType: "location",
  }));

  const entityTypeStore = useEntityTypeStore();

  const api = useUserApi();
  const auth = useAuthContext();
  const uploadWithChoice = useAttachmentUploadWithChoice();

  const locationsStore = useLocationStore();
  const locations = computed(() => locationsStore.allLocations);

  const tagStore = useTagStore();
  const tags = computed(() => tagStore.tags);

  const route = useRoute();

  const parent = ref();
  const { query, results, isLoading, searchOutcome, triggerSearch } = useItemSearch(api, {
    immediate: false,
  });
  const subItemCreate = ref();

  /** The record whose page is open, if it is in that section. A search for such an address is not one. */
  function pageRecordId(section: "tag" | "location") {
    const id = route.params.id;
    return typeof id === "string" && route.path.startsWith(`/${section}/`) ? canonicalRecordId(id) : null;
  }
  const tagId = computed(() => pageRecordId("tag"));
  const locationId = computed(() => pageRecordId("location"));

  const itemId = computed(() => {
    if (route.fullPath.includes("/item/")) {
      return route.params.id;
    }
    return null;
  });

  const nameInput = ref<HTMLInputElement | null>(null);

  // Opening a new dialog invalidates earlier work, even before a template
  // request starts. Within one dialog, the newest template choice wins.
  let dialogGeneration = 0;
  let draftGeneration = 0;
  // Starts the tag field anew with each draft, so that a tag still being created stays out of the next.
  const draftKey = ref(0);
  let locationChosen = false;
  // A subitem starts out where its parent is. Once shown, that place stays, also
  // for another parent, until the user changes it.
  let locationFollowsParent = false;
  // What this draft still waits for: defaults, and photos that are being read.
  const pendingDefaults = ref(0);

  /** Makes the draft wait until the returned function is called. Another draft never does. */
  function wait() {
    const draft = draftGeneration;
    pendingDefaults.value++;
    return () => {
      if (draft === draftGeneration) pendingDefaults.value--;
    };
  }

  let tagsChosen = false;
  // `once` is a template the dialog was opened with, which is not the one to remember.
  let templateIntent: { id: string; explicit: boolean; once?: true } | undefined;
  let templateRequestGeneration = 0;
  const templateLoading = ref(false);
  // Ends the wait for the template that is loading, for when nobody needs it any more.
  let supersede = () => {};
  const initializingParent = ref(false);

  function invalidateTemplateRequest() {
    templateRequestGeneration++;
    templateLoading.value = false;
    supersede();
  }

  watch(
    activeDialog,
    dialog => {
      if (dialog !== DialogID.CreateEntity) {
        dialogGeneration++;
        invalidateTemplateRequest();
        initializingParent.value = false;
        opening.value = false;
        cancelQueued();
      }
    },
    { flush: "sync" }
  );

  /**
   * Loads a template and hands it to `apply`, or null when that failed. Once a newer choice took
   * over, nothing is applied and nobody waits any longer. The form counts as loading until the
   * template is in it.
   */
  async function loadTemplate(templateId: string, apply: (data: EntityTemplateOut | null) => void) {
    supersede();
    const superseded = new Promise<null>(resolve => (supersede = () => resolve(null)));
    const request = ++templateRequestGeneration;
    templateLoading.value = true;
    let data: EntityTemplateOut | null = null;
    try {
      const result = await Promise.race([api.templates.get(templateId), superseded]);
      // An answer that broke off halfway is no template.
      data = result && !result.error && result.data?.id === templateId ? result.data : null;
    } catch (error) {
      if (request === templateRequestGeneration) console.error("Template fetch error:", error);
    }
    if (request !== templateRequestGeneration) return;
    try {
      if (!data) defaultFailed();
      apply(data);
    } finally {
      if (request === templateRequestGeneration) templateLoading.value = false;
    }
  }

  // Entity type selection
  const entityTypes = computed(() => entityTypeStore.allTypes);
  const selectedEntityType = ref<EntityTypeSummary | null>(null);

  const typeFieldId = useId();
  const typeLabel = computed(() => t(selectedEntityType.value?.isLocation ? "global.type" : "global.entity_type"));
  const title = computed(() => {
    if (subItemCreate.value) return t("global.create_subitem");
    return t(
      selectedEntityType.value?.isLocation
        ? "components.entity.create_modal.title_location"
        : "components.entity.create_modal.title_item"
    );
  });

  function onEntityTypeChanged(typeId: string) {
    if (loading.value) return;
    cancelQueued();
    void applyTypeTemplate(typeId);
  }

  /** `before` is what the form held when the user could start to fill it in, if that is not now. */
  async function applyTypeTemplate(typeId: string, before?: FormText) {
    const et = entityTypes.value.find(t => t.id === typeId);
    selectedEntityType.value = et || null;

    // A template the user picked explicitly takes precedence over the entity
    // type's default template, so don't overwrite it when the type changes.
    // (Locations don't use templates, so they still clear it below.)
    if (templateUserSelected.value && !et?.isLocation) {
      return;
    }

    // If the selected type has a default template and is not a location, auto-apply it
    if (et?.isLocation || !et?.defaultTemplateId || !et.defaultTemplate) {
      resetTemplateSelection();
    } else {
      resetTemplateSelection();
      templateIntent = { id: et.defaultTemplateId, explicit: false };
      const start = before ?? formText();
      await loadTemplate(et.defaultTemplateId, data => {
        if (!data) return;
        selectedTemplate.value = {
          id: data.id,
          name: data.name,
          description: data.description,
        } as EntityTemplateSummary;
        templateData.value = data;
        applyTemplateText(data, start);
        applyTemplateBarcode(data);
        applyTemplateContext(data);
        toast.success(t("components.template.toast.applied", { name: data.name }));
      });
    }
  }

  const NO_PRODUCT = {
    item: { name: "", description: "" },
    manufacturer: "",
    modelNumber: "",
    fields: [],
  } as unknown as BarcodeProduct;

  const LAST_TEMPLATE_KEY = "homebox:lastUsedTemplate";

  const loading = ref(false);
  const focused = ref(false);
  const selectedTemplate = ref<EntityTemplateSummary | null>(null);
  const templateData = ref<EntityTemplateOut | null>(null);
  // Tracks whether the current template was chosen explicitly by the user (vs.
  // auto-applied from an entity type's default template). User selections win.
  const templateUserSelected = ref(false);
  const showTemplateDetails = ref(false);
  let importedProduct = false;
  // What a template or a lookup wrote, so a later lookup may replace it.
  let autoFilled: AutoFilled = {};
  // The last barcode a lookup put in the form; it remembers the original scan.
  let appliedBarcode: ProductBarcode | null = null;
  // The barcode text a lookup wrote into a blank field, so a later one may replace it.
  let autoBarcode = "";
  // The quantity the form got from the current template.
  let templateQuantity: number | null = null;
  // The barcode the form got from the current template.
  let templateBarcode = "";
  // The barcode of the product whose details are in the form.
  let importedFor = "";
  // The default parent of a subitem is still to be loaded.
  let parentPending = false;

  function templateFieldText(field: TemplateField) {
    const text = customFieldText(field, t);
    return field.type === "time" ? fmtDate(text) : text;
  }

  /** Shows a template's barcode in the form, where it can be checked or cleared. */
  function applyTemplateBarcode(data: EntityTemplateOut | null) {
    if (form.barcode && form.barcode !== templateBarcode) return;
    form.barcode = templateBarcode = barcodeOfTemplate(data?.fields);
  }

  // How often the user edited these. Setting a field back to what it was is a choice too.
  const edits = { name: 0, description: 0, quantity: 0 };

  const formText = () => ({
    name: form.name,
    description: form.description,
    quantity: form.quantity,
    edits: { ...edits },
  });

  type FormText = ReturnType<typeof formText>;

  /** Fills in what the user did not enter since `before`. */
  function applyTemplateText(data: EntityTemplateOut, before: FormText) {
    const untouched = (field: keyof typeof edits) =>
      form[field] === before[field] && edits[field] === before.edits[field];
    if (untouched("quantity")) form.quantity = templateQuantity = data.defaultQuantity;
    if (importedProduct) return;
    if (data.defaultName && untouched("name")) form.name = autoFilled.name = data.defaultName;
    if (data.defaultDescription && untouched("description")) {
      form.description = autoFilled.description = data.defaultDescription;
    }
  }
  type PhotoDraft = PhotoPreview & { barcodeCover?: true };
  type CreatePhoto = PhotoDraft & { id: string };
  const form = reactive({
    // Empty until there is a reason for a place: the page, a parent or a template.
    location: null as EntitySummary | null,
    parentId: null,
    name: "",
    quantity: 1,
    description: "",
    color: "",
    // Populated by the barcode product-import flow; passed through on create (#1578).
    manufacturer: "",
    modelNumber: "",
    barcode: "",
    fields: [] as EntityFieldData[],
    tags: [] as string[],
    photos: [] as CreatePhoto[],
  });

  const locationField = useTemplateRef("locationField");
  const locationMissing = ref(false);
  /** The locations that are where this one would be. */
  const siblings = computed(() =>
    locations.value.filter(location => (location.parent?.id ?? null) === (form.location?.id ?? null))
  );
  watch([() => form.location?.id, () => form.parentId, () => selectedEntityType.value?.id], () => {
    locationMissing.value = false;
  });

  // A tag that is being created from this form. It has an id once that worked.
  let creatingTag: { id?: string; done: () => void } | undefined;
  const hasCreatedTag = () => !!creatingTag?.id && form.tags.includes(creatingTag.id);

  /** The form waits for a new tag, which belongs to this draft only. */
  function createTag(active: boolean) {
    if (active) {
      cancelQueued();
      creatingTag = { done: wait() };
      return;
    }
    if (!hasCreatedTag()) cancelQueued();
    creatingTag?.done();
    creatingTag = undefined;
  }

  function tagCreated(id: string) {
    if (creatingTag) creatingTag.id = id;
  }

  function chooseTags() {
    if (!hasCreatedTag()) cancelQueued();
    tagsChosen = true;
  }

  // The tag of the page, once an answer of the server had it that may not be in the store yet.
  let foundPageTag: string | undefined;

  function routeTag() {
    const id = tagId.value;
    return id && (id === foundPageTag || tags.value.some(tag => tag.id === id)) ? id : undefined;
  }

  /** Adds the tag whose page this is. The list of tags may come after the dialog. */
  async function applyPageTag() {
    const id = tagId.value;
    if (!id) return;
    const draft = draftGeneration;
    if (!routeTag()) {
      const session = auth.sessionVersion;
      const done = wait();
      try {
        // The list is not here yet, or older than this tag.
        await tagStore.ensureAllTagsFetched();
        if (!routeTag() && session === auth.sessionVersion) {
          const { data, error } = await tagStore.refresh(true);
          if (!error && data.some(tag => tag.id === id)) foundPageTag = id;
        }
      } catch (error) {
        console.error("Tags fetch error:", error);
      } finally {
        done();
      }
    }
    if (draft !== draftGeneration || tagsChosen || tagId.value !== id) return;
    const tag = routeTag();
    if (!tag) defaultFailed();
    else if (!form.tags.includes(tag)) form.tags = [...form.tags, tag];
  }

  /**
   * Fills in a location the user did not choose. The page, a parent or a template
   * can name one before the list is here, so check again that it still applies.
   */
  async function applyDefaultLocation(id: string, applies: () => boolean) {
    const draft = draftGeneration;
    const listed = () => locationsStore.locationsWithArchived.some(location => location.id === id);
    if (!listed()) {
      const session = auth.sessionVersion;
      const done = wait();
      try {
        // The list is not here yet, or older than this location.
        await locationsStore.ensureLocationsFetched();
        if (!listed() && session === auth.sessionVersion) await locationsStore.refreshChildren();
      } catch (error) {
        console.error("Locations fetch error:", error);
      } finally {
        done();
      }
    }
    if (draft !== draftGeneration || locationChosen || !applies()) return;
    const found = locations.value.find(location => location.id === id);
    if (found) form.location = found;
    else defaultFailed();
  }

  function applyTemplateContext(data: EntityTemplateOut) {
    if (data.defaultLocation) {
      void applyDefaultLocation(
        data.defaultLocation.id,
        () => templateData.value?.id === data.id && !locationId.value && !form.parentId && !parentPending
      );
    }
    if (!tagsChosen) {
      const tag = routeTag();
      form.tags = [...new Set([...(data.defaultTags?.map(entry => entry.id) ?? []), ...(tag ? [tag] : [])])];
    }
  }

  async function handleTemplateSelected(template: EntityTemplateSummary | null) {
    if (loading.value) return;
    cancelQueued();
    if (!template) {
      clearTemplate();
      return;
    }

    templateData.value = null;
    templateUserSelected.value = true;
    showTemplateDetails.value = false;

    templateIntent = { id: template.id, explicit: true };
    const before = formText();
    await loadTemplate(template.id, data => {
      if (!data) {
        resetTemplateSelection();
        toast.error(t("components.template.toast.load_failed"));
        return;
      }

      // Store template data for display and item creation.
      templateData.value = data;

      // Pre-fill form with template defaults
      applyTemplateText(data, before);
      applyTemplateBarcode(data);
      applyTemplateContext(data);

      // Save template ID to localStorage for persistence
      localStorage.setItem(LAST_TEMPLATE_KEY, template.id);

      toast.success(t("components.template.toast.applied", { name: data.name }));
    });
  }

  /** Chosen from now on, so that another item type does not bring its own template meanwhile. */
  function intendTemplate(id: string) {
    templateIntent = { id, explicit: true, once: true };
    templateUserSelected.value = true;
  }

  /** Starts with the template the dialog was opened for. */
  async function applyGivenTemplate(id: string, before: FormText) {
    intendTemplate(id);
    await loadTemplate(id, data => {
      if (!data) {
        resetTemplateSelection();
        toast.error(t("components.template.toast.load_failed"));
        return;
      }
      takeTemplate(data, before);
    });
  }

  function takeTemplate(data: EntityTemplateOut, before: FormText) {
    selectedTemplate.value = { id: data.id, name: data.name, description: data.description } as EntityTemplateSummary;
    templateData.value = data;
    templateUserSelected.value = true;
    applyTemplateText(data, before);
    applyTemplateBarcode(data);
    applyTemplateContext(data);
  }

  async function restoreLastTemplate(before: FormText) {
    const lastTemplateId = localStorage.getItem(LAST_TEMPLATE_KEY);
    if (!lastTemplateId) return;

    templateIntent = { id: lastTemplateId, explicit: true };
    await loadTemplate(lastTemplateId, data => {
      if (!data) {
        // Template might have been deleted, clear the stored ID
        templateIntent = undefined;
        if (localStorage.getItem(LAST_TEMPLATE_KEY) === lastTemplateId) localStorage.removeItem(LAST_TEMPLATE_KEY);
        return;
      }

      // Set the template. A restored template reflects the user's last explicit
      // choice, so treat it as user-selected for override purposes.
      takeTemplate(data, before);
    });
  }

  function resetTemplateSelection() {
    invalidateTemplateRequest();
    templateIntent = undefined;
    selectedTemplate.value = null;
    templateData.value = null;
    templateUserSelected.value = false;
    showTemplateDetails.value = false;
    if (form.quantity === templateQuantity) form.quantity = 1;
    templateQuantity = null;
    applyTemplateBarcode(null);
  }

  function clearTemplate() {
    cancelQueued();
    const once = templateIntent?.once;
    resetTemplateSelection();
    if (!once) localStorage.removeItem(LAST_TEMPLATE_KEY);
  }

  // The location belongs to a particular parent. Until the current parent's
  // lookup settles, comparing against the previous parent can drop an override.
  const inheritedLocation = ref<{
    parentId: string;
    locationId: string | null;
  } | null>(null);
  // From opening the dialog until its defaults, and what a lookup brought, are in the form.
  const opening = ref(false);
  const preparingForm = computed(
    () =>
      opening.value ||
      templateLoading.value ||
      initializingParent.value ||
      pendingDefaults.value > 0 ||
      (!!form.parentId && !selectedEntityType.value?.isLocation && inheritedLocation.value?.parentId !== form.parentId)
  );

  // "Add" was pressed before the form was ready: it is done then, once.
  const queued = ref<{ close: boolean } | null>(null);
  watch(
    preparingForm,
    preparing => {
      const add = queued.value;
      if (preparing || !add) return;
      queued.value = null;
      if (activeDialog.value === DialogID.CreateEntity) void create(add.close);
    },
    { flush: "post" }
  );

  /** Something the form should start with did not load: the user has to look before it is added. */
  function defaultFailed() {
    if (!queued.value) return;
    queued.value = null;
    toast.error(t("components.entity.create_modal.toast.defaults_failed"));
  }

  /** The user changed something, so they decide again when to add it. */
  function cancelQueued() {
    queued.value = null;
  }

  /** Where a child of this item is by default. Undefined when that could not be found out. */
  async function childInheritedLocation(details: EntityOut): Promise<string | null | undefined> {
    try {
      const location = await inheritedLocationForChild(details, async id => {
        const result = await api.items.get(id);
        if (result.error || !result.data) throw new Error("Failed to load containment ancestor");
        return result.data;
      });
      return location?.id ?? null;
    } catch (error) {
      console.error("Parent item fetch error:", error);
      return undefined;
    }
  }

  function setInheritedLocation(parentId: string, found: string | null | undefined) {
    // The item could end up with a place of its own that it does not need. The user decides.
    if (found === undefined) defaultFailed();
    const id = found ?? null;
    inheritedLocation.value = { parentId, locationId: id };
    if (id && locationFollowsParent && !form.location?.id) {
      void applyDefaultLocation(id, () => form.parentId === parentId);
    }
  }

  const resolvedParent = shallowRef<EntityOut | null>(null);
  let parentLookup = 0;

  async function resolveParent(newParent: typeof parent.value) {
    const parentId = subItemCreate.value ? newParent?.id : null;
    form.parentId = parentId || null;

    const lookup = ++parentLookup;
    const dialog = dialogGeneration;

    if (!parentId) {
      inheritedLocation.value = null;
      return;
    }

    const cachedParent = resolvedParent.value;
    if (cachedParent && cachedParent.id === parentId) {
      const locationId = await childInheritedLocation(cachedParent);
      if (lookup !== parentLookup || dialog !== dialogGeneration) return;
      setInheritedLocation(parentId, locationId);
      return;
    }

    inheritedLocation.value = null;
    const result = await api.items.get(parentId).catch(error => ({ data: null, error }));
    if (lookup !== parentLookup || dialog !== dialogGeneration) return;

    const data = result.error ? null : result.data;
    if (data) {
      resolvedParent.value = data;
    } else {
      console.error("Parent item fetch error:", result.error);
      // What follows is a guess.
      defaultFailed();
    }
    // On a failed lookup, use only facts about this parent. With no known
    // inherited location, submission keeps the explicitly selected location.
    const locationId = data
      ? await childInheritedLocation(data)
      : newParent?.parent?.entityType?.isLocation
        ? newParent.parent.id
        : undefined;
    if (lookup !== parentLookup || dialog !== dialogGeneration) return;
    setInheritedLocation(parentId, locationId);
  }

  watch(parent, resolveParent, { immediate: true, flush: "sync" });

  const { shift } = useMagicKeys();
  function appendPhotos(photos: PhotoDraft[]) {
    form.photos.push(...photos.map(photo => ({ ...photo, id: newUUID() })));
  }

  /** Photos are read before they are in the form. They belong to the draft they were chosen for. */
  function receivePhotos() {
    cancelQueued();
    const draft = draftGeneration;
    const done = wait();
    return (photos: PhotoPreview[] | null) => {
      if (draft === draftGeneration) {
        const first = form.photos.length === 0;
        if (photos) appendPhotos(photos.map((photo, index) => ({ ...photo, primary: first && index === 0 })));
        else cancelQueued();
      }
      done();
    };
  }

  function deletePhotoAt(index: number) {
    form.photos = deletePhoto(form.photos, index);
  }

  function setPrimaryPhotoAt(index: number) {
    cancelQueued();
    const photo = form.photos[index];
    if (!photo) return;
    form.photos = photo.primary
      ? form.photos.map((entry, position) => (position === index ? { ...entry, primary: false } : entry))
      : setPrimaryPhoto(form.photos, index);
  }

  async function rotatePhotoAt(index: number) {
    cancelQueued();
    const photo = form.photos[index];
    if (!photo) return;

    const done = wait();
    try {
      const rotated = await rotatePhotoPreview(photo);
      const currentIndex = form.photos.findIndex(
        candidate => candidate.id === photo.id && candidate.file === photo.file
      );
      const current = form.photos[currentIndex];
      if (current) form.photos[currentIndex] = { ...current, file: rotated.file, fileBase64: rotated.fileBase64 };
    } catch (error) {
      cancelQueued();
      toast.error(t("components.entity.create_modal.toast.rotate_process_failed"));
      console.error(error);
    } finally {
      done();
    }
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.CreateEntity, async params => {
      const dialog = ++dialogGeneration;
      queued.value = null;
      opening.value = true;
      try {
        await prepare(params, dialog);
      } finally {
        if (dialog === dialogGeneration) opening.value = false;
      }
    });

    onUnmounted(cleanup);
  });

  type OpenParams = DialogParamsMap[DialogID.CreateEntity];

  async function prepare(params: OpenParams, dialog: number) {
    const draft = params.baseType === "item" && !!params.draft;
    const incoming = params.baseType === "item" && !!(params.product || params.barcode);
    const previousTypeId = draft && !selectedEntityType.value?.isLocation ? selectedEntityType.value?.id : null;
    // A lookup started from this form keeps what is in it.
    if (draft) {
      invalidateTemplateRequest();
    } else {
      resetDraft();
      locationChosen = false;
      form.location = null;
      locationMissing.value = false;
      void applyPageTag();
      // From the start, so that leaving for a barcode and coming back keeps it.
      if (params.baseType === "item" && params.templateId) intendTemplate(params.templateId);
    }
    // On a phone the keyboard would cover most of the form.
    focused.value = window.matchMedia("(min-width: 768px)").matches;
    const openingTemplateRequest = templateRequestGeneration;
    // The user can fill in the form while the rest here is loading.
    const before = formText();
    initializingParent.value = false;
    // Coming back from a lookup, the form is still the same subitem, or not one.
    if (!draft) {
      subItemCreate.value = false;
      parent.value = {};
      resolvedParent.value = null;
      form.parentId = null;
      parentPending = params.baseType === "item" && !!params.subItem;
      locationFollowsParent = parentPending;
    }
    importedProduct ||= incoming;
    // A confirmed cover stays with its draft until another product takes over.
    const otherProduct =
      params.baseType === "item" &&
      (!!params.product || (!!params.barcode && !!importedFor && params.barcode.code !== importedFor));
    if (!draft || otherProduct) {
      const oldCover = form.photos.findIndex(photo => photo.barcodeCover);
      if (oldCover !== -1) deletePhotoAt(oldCover);
    }

    // The collection may have just been restored, assigning new type IDs.
    try {
      await entityTypeStore.ensureFetched();
    } catch (error) {
      console.error("Entity types fetch error:", error);
    }
    if (dialog !== dialogGeneration) return;

    // Before any template, whose loading the user may cut short. A draft keeps
    // the location it has.
    const pageLocation = String(locationId.value ?? "");
    if (pageLocation && !(draft && form.location?.id)) {
      void applyDefaultLocation(pageLocation, () => locationId.value === pageLocation);
    }

    if (params.baseType === "item") {
      const keptType = entityTypes.value.find(type => type.id === previousTypeId);
      selectedEntityType.value = keptType || entityTypes.value.find(t => !t.isLocation) || null;

      if (!draft) subItemCreate.value = params.subItem;

      if (parentPending && itemId.value) {
        const itemIdRead = typeof itemId.value === "string" ? (itemId.value as string) : itemId.value[0]!;
        initializingParent.value = true;
        const result = await api.items.get(itemIdRead).catch(error => {
          if (dialog === dialogGeneration) console.error("Parent item fetch error:", error);
          return null;
        });
        if (dialog !== dialogGeneration) return;
        initializingParent.value = false;
        parentPending = false;
        if (!result?.data || result.error) queued.value = null;
        if (!result || result.error || !result.data) {
          toast.error(t("components.entity.create_modal.toast.failed_load_parent"));
          return;
        }

        // Do not replace a parent already chosen while the default was loading.
        if (!parent.value?.id) {
          const { data } = result;
          resolvedParent.value = data;
          // Its location follows in resolveParent.
          parent.value = data;
        }
      } else if (draft && form.parentId && inheritedLocation.value?.parentId !== form.parentId) {
        // Leaving for the lookup dropped the answer about the chosen parent.
        void resolveParent(parent.value);
      }

      // Leaving for the lookup cancelled a template still loading.
      if (draft && templateIntent && !templateData.value) {
        await restoreDraftTemplate(templateIntent);
        if (dialog !== dialogGeneration) return;
      }

      if (params.product) {
        // Only blank fields are filled; manufacturer, model and custom fields
        // travel into the create payload with them (#1578).
        const merged = mergeBlankOnly(form, params.product, autoFilled);
        Object.assign(form, merged.form);
        autoFilled = merged.auto;
        importedFor = params.barcode?.code ?? "";

        if (params.attachImage && params.product.imageBase64) {
          appendPhotos([
            {
              photoName: "product_view.jpg",
              barcodeCover: true,
              fileBase64: params.product.imageBase64,
              primary: form.photos.length === 0,
              file: dataURLtoFile(params.product.imageBase64, "product_view.jpg"),
            },
          ]);
        }
      }

      if (params.barcode && applyBarcode(params.barcode) && !params.product) {
        // Another product's details must not travel under this barcode.
        if (importedFor && importedFor !== params.barcode.code) {
          const cleared = mergeBlankOnly(form, NO_PRODUCT, autoFilled);
          Object.assign(form, cleared.form);
          autoFilled = cleared.auto;
          importedFor = "";
        }
      }

      if (!params.product && !draft && openingTemplateRequest === templateRequestGeneration) {
        // A saved template must not override a newer deliberate choice.
        const restoring = params.templateId
          ? applyGivenTemplate(params.templateId, before)
          : restoreLastTemplate(before);
        const restoreRequest = templateRequestGeneration;
        await restoring;
        if (dialog !== dialogGeneration || restoreRequest !== templateRequestGeneration) return;

        // The first item type is already selected by the time the picker opens.
        // Selecting that same option doesn't fire a change event, so initialize
        // its default template here when no explicit saved template was restored.
        const initialType = selectedEntityType.value;
        if (!templateUserSelected.value && initialType?.defaultTemplateId) {
          const applying = applyTypeTemplate(initialType.id, before);
          const applyRequest = templateRequestGeneration;
          await applying;
          if (dialog !== dialogGeneration || applyRequest !== templateRequestGeneration) return;
        }
      }
    } else {
      selectedEntityType.value = entityTypes.value.find(t => t.isLocation) || null;
    }
  }

  function applyBarcode(barcode: ProductBarcode) {
    const replaceable = !form.barcode.trim() || form.barcode === autoBarcode || form.barcode === templateBarcode;
    if (!replaceable && !barcodesEquivalent(form.barcode, barcode.code)) {
      toast.warning(t("components.entity.create_modal.toast.kept_barcode"));
      return false;
    }
    templateBarcode = "";
    autoBarcode = barcode.code;
    form.barcode = barcode.code;
    appliedBarcode = barcode;
    return true;
  }

  /** Reloads a template for a kept draft, without undoing anything the user did. */
  async function restoreDraftTemplate(intent: NonNullable<typeof templateIntent>) {
    await loadTemplate(intent.id, data => {
      if (!data) {
        // It was asked for with this form, so say that it is not coming.
        if (intent.once) {
          resetTemplateSelection();
          toast.error(t("components.template.toast.load_failed"));
          return;
        }
        selectedTemplate.value = null;
        templateData.value = null;
        templateUserSelected.value = false;
        return;
      }
      selectedTemplate.value = { id: data.id, name: data.name, description: data.description } as EntityTemplateSummary;
      templateUserSelected.value = intent.explicit;
      templateData.value = data;
      if (intent.explicit && !intent.once) localStorage.setItem(LAST_TEMPLATE_KEY, data.id);
      applyTemplateContext(data);
      if (form.quantity === 1 && !edits.quantity) form.quantity = templateQuantity = data.defaultQuantity;
      applyTemplateBarcode(data);
      if (!form.name.trim() && !edits.name && data.defaultName) form.name = autoFilled.name = data.defaultName;
      if (!form.description.trim() && !edits.description && data.defaultDescription) {
        form.description = autoFilled.description = data.defaultDescription;
      }
    });
  }

  function submit(close = true) {
    if (shift?.value) close = false;
    if (preparingForm.value) queued.value = { close };
    else void create(close);
  }

  async function create(close: boolean) {
    // An empty entityTypeId serializes to "" and fails UUID unmarshalling on the
    // backend, so block creation up front rather than firing a doomed request.
    if (!selectedEntityType.value?.id || !entityTypes.value.some(type => type.id === selectedEntityType.value?.id)) {
      toast.error(t("components.entity.create_modal.toast.please_select_entity_type"));
      return;
    }

    // Items must live somewhere, but a top-level location has no parent, and a
    // subitem is wherever its parent is, if that has a place.
    const inherited = form.parentId && inheritedLocation.value?.locationId;
    if (!selectedEntityType.value?.isLocation && !form.location?.id && !inherited) {
      locationMissing.value = true;
      await nextTick();
      locationField.value?.focus();
      return;
    }

    if (loading.value) {
      toast.error(
        t("components.entity.create_modal.toast.already_creating", {
          type: selectedEntityType.value?.name ?? t("global.entity"),
        })
      );
      return;
    }

    let fields = form.fields;
    // Sent even when empty: an empty barcode tells the server not to use the template's.
    let productBarcode = "";
    if (!selectedEntityType.value.isLocation && form.barcode.trim()) {
      const parsed = parseProductBarcode(form.barcode);
      if (!parsed) {
        toast.error(t("components.item.product_import.error_invalid_barcode"));
        return;
      }
      const templateRaw = templateData.value?.fields?.find(f => f.name === PRODUCT_BARCODE_RAW_FIELD)?.textValue ?? "";
      let raw = parsed.raw;
      if (appliedBarcode?.code === parsed.code) raw = appliedBarcode.raw;
      else if (parseProductBarcode(templateRaw)?.code === parsed.code) raw = templateRaw;
      ({ fields, productBarcode } = setProductBarcode({ productBarcode: "", fields }, parsed.code, raw));
    }

    loading.value = true;

    const dialog = dialogGeneration;
    const draft = draftGeneration;
    const chosenType = selectedEntityType.value;
    const typeName = chosenType?.name ?? t("global.entity");
    const photos = [...form.photos];
    const isLocation = !!selectedEntityType.value?.isLocation;
    const chosenLocationId = form.location?.id || null;
    const parentId = form.parentId || chosenLocationId;
    // Keep an explicit override only when it differs from the parent's
    // inherited location, both with and without a template (#1688).
    const locationOverride =
      form.parentId && chosenLocationId !== inheritedLocation.value?.locationId ? chosenLocationId : null;

    try {
      let error, data;

      // If the selected entity type is a location, use the location creation endpoint
      if (isLocation) {
        const result = await api.items.createLocation({
          name: form.name,
          description: form.description,
          parentId: form.location?.id || null,
          entityTypeId: selectedEntityType.value?.id || "",
          quantity: 1,
          tagIds: form.tags,
          fields,
        });
        error = result.error;
        data = result.data;
      } else if (templateData.value) {
        // If a template is selected, use the template creation endpoint
        const templateRequest = {
          name: form.name,
          description: form.description,
          manufacturer: form.manufacturer,
          modelNumber: form.modelNumber,
          fields: displaceTemplateBarcode(fields, templateData.value.fields),
          productBarcode,
          parentId: parentId as string,
          locationId: locationOverride,
          tagIds: form.tags,
          quantity: form.quantity,
          entityTypeId: selectedEntityType.value?.id || "",
        };

        const result = await api.templates.createItem(templateData.value.id, templateRequest);
        error = result.error;
        data = result.data;
      } else {
        const out: EntityCreate = {
          parentId,
          locationId: locationOverride,
          name: form.name,
          quantity: form.quantity,
          description: form.description,
          manufacturer: form.manufacturer,
          modelNumber: form.modelNumber,
          productBarcode,
          fields,
          tagIds: form.tags,
          entityTypeId: selectedEntityType.value?.id || "",
        };

        const result = await api.items.create(out);
        error = result.error;
        data = result.data;
      }

      if (error) {
        loading.value = false;
        toast.error(
          t("components.entity.create_modal.toast.create_failed", {
            type: typeName,
          })
        );
        return;
      }

      toast.success(
        t("components.entity.create_modal.toast.create_success", {
          type: typeName,
        })
      );

      if (photos.length > 0) {
        toast.info(
          t("components.entity.create_modal.toast.uploading_photos", {
            count: photos.length,
          })
        );
        let failedPhotos = 0;
        let createdPhotos = 0;
        for (const photo of photos) {
          const upload = await uploadWithChoice(data.id, photo.file, AttachmentTypes.Photo, {
            filename: photo.photoName,
            kind: isLocation ? "location" : "item",
            primary: photo.primary || undefined,
          }).catch(() => undefined);

          if (!upload || upload.error || !upload.data) {
            failedPhotos++;
            toast.error(
              t("components.entity.create_modal.toast.upload_failed", {
                photoName: photo.photoName,
              })
            );
          } else if (upload.data.deduplicated) {
            toast.info(t("attachment_catalog.already_attached"));
          } else {
            createdPhotos++;
          }
        }
        if (failedPhotos) {
          toast.warning(
            t("components.entity.create_modal.toast.some_photos_failed", {
              count: failedPhotos,
            })
          );
        } else if (createdPhotos) {
          toast.success(
            t("components.entity.create_modal.toast.upload_success", {
              count: createdPhotos,
            })
          );
        }
      }

      if (draft !== draftGeneration) return;
      const given = templateIntent?.once && templateIntent.id;
      resetDraft();
      const before = formText();
      if (dialog !== dialogGeneration) return;
      if (close) {
        closeDialog(DialogID.CreateEntity);
        await navigateTo(isLocation ? `/location/${data.id}` : `/item/${data.id}`);
      } else if (!isLocation && chosenType) {
        await applyPageTag();
        await (given ? applyGivenTemplate(given, before) : restoreLastTemplate(before));
        if (dialog === dialogGeneration && !templateUserSelected.value && chosenType.defaultTemplateId) {
          await applyTypeTemplate(chosenType.id, before);
        }
      }
    } catch (error) {
      toast.error(t("components.entity.create_modal.toast.create_failed", { type: typeName }));
      console.error(error);
    } finally {
      loading.value = false;
    }
  }

  function resetDraft() {
    draftGeneration++;
    draftKey.value++;
    creatingTag = undefined;
    pendingDefaults.value = 0;
    Object.assign(edits, { name: 0, description: 0, quantity: 0 });
    importedProduct = false;
    form.name = "";
    form.description = "";
    form.color = "";
    form.manufacturer = "";
    form.modelNumber = "";
    form.barcode = "";
    appliedBarcode = null;
    autoBarcode = "";
    autoFilled = {};
    importedFor = "";
    form.fields = [];
    form.photos = [];
    form.tags = [];
    tagsChosen = false;
    resetTemplateSelection();
    form.quantity = 1;
    focused.value = false;
  }

  function openQrScannerPage() {
    openDialog(DialogID.Scanner, { params: { draft: true } });
  }

  function openBarcodeDialog() {
    const barcode = appliedBarcode?.code === form.barcode ? appliedBarcode : undefined;
    openDialog(DialogID.ProductImport, {
      params: { draft: true, barcode, input: form.barcode },
    });
  }
</script>
