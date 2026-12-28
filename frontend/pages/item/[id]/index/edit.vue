<!-- eslint-disable @typescript-eslint/no-explicit-any -->
<script setup lang="ts">
  import { attachmentFilename, attachmentCategoryLabel } from "~/lib/attachments/organization";
  import ItemAttachmentMetadataEditor from "~/components/Item/AttachmentMetadataEditor.vue";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import type { ItemAttachment, EntityFieldData, EntityOut, EntityUpdate } from "~~/lib/api/types/data-contracts";
  import { AttachmentTypes } from "~~/lib/api/types/non-generated";
  import { useTagStore } from "~/stores/tags";
  import MdiLoading from "~icons/mdi/loading";
  import MdiDelete from "~icons/mdi/delete";
  import MdiPencil from "~icons/mdi/pencil";
  import MdiContentSaveOutline from "~icons/mdi/content-save-outline";
  import { inheritedLocationForChild } from "~~/lib/inherited-location";
  import ItemDocumentPreviewButton from "~/components/Item/DocumentPreviewButton.vue";
  import { withAdded } from "~/lib/attachments/upload";
  import ItemAttachmentUploadControls from "~/components/Item/AttachmentUploadControls.vue";
  import MdiOpenInNew from "~icons/mdi/open-in-new";
  import { Button } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { Switch } from "@/components/ui/switch";
  import { Label } from "@/components/ui/label";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import MarkdownEditor from "~/components/Form/MarkdownEditor.vue";
  import FormDatePicker from "~/components/Form/DatePicker.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import LocationSelector from "~/components/Location/Selector.vue";
  import ItemSelector from "~/components/Item/Selector.vue";
  import TagSelector from "~/components/Tag/Selector.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import { Card } from "~/components/ui/card";
  import PasteImageButton from "~/components/Form/PasteImageButton.vue";
  import EntitySelector from "~/components/Entity/Selector.vue";
  import { useEntityTypeStore } from "~/stores/entityTypes";
  import MdiBarcodeScan from "~icons/mdi/barcode-scan";
  import { dataURLtoFile } from "~/components/Form/photo-uploader";
  import {
    fieldValue,
    hasAddedDuplicate,
    normalizeProductBarcodeFields,
    PRODUCT_BARCODE_FIELD,
    reconcileSavedBarcode,
    snapshotProductBarcode,
    upsertTextField,
    type ProductBarcode,
  } from "~~/lib/product-barcode";
  import { applyDiff, type DiffRow } from "~~/lib/product-merge";
  import { itemWrites } from "~~/lib/serial-queue";

  const { t } = useI18n();
  const confirmGarageResume = useConfirmGarageResume();
  const confirmGarageSale = useConfirmGarageSale();

  const { openDialog, activeDialog, activeAlerts } = useDialog();

  definePageMeta({
    middleware: ["auth"],
  });

  const route = useRoute();
  const api = useUserApi();
  const preferences = useViewPreferences();

  const entityTypeStore = useEntityTypeStore();

  const itemId = computed<string>(() => route.params.id as string);
  const pageContext = useItemDetailContext(itemId);

  // The stored barcode as last loaded or saved, and the last one a lookup put in.
  let savedBarcode = snapshotProductBarcode([]);
  let appliedBarcode: ProductBarcode | null = null;
  let committedSyncChildren = false;
  let syncIntent = 0;

  const tagStore = useTagStore();
  const tags = computed(() => tagStore.tags);

  const uploader = useInjectedAttachmentUploader();
  // Identifies this mounted form: an upload started by an earlier one must not save it.
  const formToken = Symbol("edit-form");
  // The last upload finished before each fetch of the item began.
  const uploadSeqAtFetch = new WeakMap<EntityOut, number>();
  const unavailable = useUnavailableOffline(() => refresh());
  const {
    data: nullableItem,
    refresh,
    pending: requestPending,
  } = useAsyncData(async () => {
    const target = pageContext.capture(itemId.value);
    await itemWrites.idle();
    if (!target.current()) return;
    const uploadSeq = uploader.stored.value?.seq ?? 0;
    const result = await api.items.get(target.id);
    if (!target.current()) return;
    if (unavailable(result)) return;
    const { data, error } = result;
    if (error || data?.id !== target.id) {
      toast.error(t("items.toast.failed_load_item"));
      navigateTo("/home");
      return;
    }

    parent.value = data.parent?.entityType && !data.parent.entityType.isLocation ? data.parent : null;

    // The "Location" selector shows the resolved location (nearest ancestor
    // that is a location-type entity), not the direct parent — when the item
    // sits inside another item, the parent is shown in "Parent Item" and the
    // location stays e.g. "Attic" (#1589).
    location.value = data.location ?? (data.parent?.entityType?.isLocation ? data.parent : null);
    // locationId is only set when the item has its own location, so it tells us
    // whether to keep sending it back or let the item follow its parent (#1688).
    locationExplicit.value = !!data.locationId;
    savedBarcode = snapshotProductBarcode(data.fields);

    uploadSeqAtFetch.set(data, uploadSeq);
    return data;
  });

  const item = ref<EntityOut & { tagIds: string[] }>(null as never);
  const serially = useSerialEntitySave(itemWrites);

  // A watch, not a watchEffect: an upload finishing must not copy the fetched
  // item over the form again.
  watch(
    nullableItem,
    fetched => {
      if (!fetched || !pageContext.sameScope() || fetched.id !== itemId.value) {
        return;
      }
      committedSyncChildren = fetched.syncChildEntityLocations;
      syncIntent++;
      item.value = {
        ...fetched,
        fields: fetched.fields ?? [],
        tagIds: fetched.tags.map(l => l.id) ?? [],
      };

      // Files stored while this was loading may be missing from it.
      const missed = uploader.storedSince(uploadSeqAtFetch.get(fetched) ?? 0, fetched.id);
      item.value.attachments = uploader.withoutRemoved(withAdded(item.value.attachments, missed));
    },
    { immediate: true }
  );

  // Only a mounted form reacts, so an upload that outlasts it never writes its
  // stale fields back.
  watch(uploader.stored, upload => {
    if (upload && pageContext.sameScope() && item.value && upload.itemId === item.value.id) {
      item.value.attachments = uploader.withoutRemoved(withAdded(item.value.attachments, [upload.attachment]));
    }
  });

  watch(uploader.finished, async batch => {
    if (!batch || batch.itemId !== item.value?.id) return;
    const target = pageContext.capture(batch.itemId);
    if (!target.current()) return;
    if (batch.form === formToken) await saveItem(false);
    if (batch.needsRefresh && target.current() && batch.itemId === item.value?.id) {
      try {
        const seq = uploader.stored.value?.seq ?? 0;
        const res = await api.items.get(batch.itemId);
        if (target.current() && batch.itemId === item.value?.id && !res.error && res.data.id === batch.itemId) {
          const missed = uploader.storedSince(seq, batch.itemId);
          item.value.attachments = uploader.withoutRemoved(withAdded(res.data.attachments, missed));
        }
      } catch {
        if (target.current()) toast.error(t("items.toast.failed_load_item"));
      }
    }
  });

  watch(uploader.removed, () => {
    if (pageContext.sameScope() && item.value) {
      item.value.attachments = uploader.withoutRemoved(item.value.attachments);
    }
  });

  onMounted(() => {
    refresh();
  });

  const saving = ref(false);

  /** The fields to send, or null when the product barcode was changed to an invalid one. */
  function fieldsToSave() {
    const fields = normalizeProductBarcodeFields(item.value.fields, savedBarcode, appliedBarcode);
    if (!fields) {
      toast.error(
        hasAddedDuplicate(item.value.fields, savedBarcode)
          ? t("components.item.product_lookup.duplicate_field")
          : t("components.item.product_import.error_invalid_barcode")
      );
      return null;
    }
    return {
      fields,
      entered: snapshotProductBarcode(item.value.fields),
      applied: appliedBarcode,
    };
  }

  function fieldsSaved(sent: NonNullable<ReturnType<typeof fieldsToSave>>, stored: EntityOut) {
    // Assign only server IDs; drafts can still change while a request is in flight.
    for (const field of item.value.fields) {
      const id = field.clientRef && stored.createdFieldIds?.[field.clientRef];
      if (!field.id && id) field.id = id;
    }
    item.value.fields = reconcileSavedBarcode(item.value.fields, sent.entered, stored.fields);
    savedBarcode = snapshotProductBarcode(stored.fields);
    if (appliedBarcode === sent.applied) appliedBarcode = null;
  }

  function saveItem(redirect: boolean) {
    const id = item.value?.id;
    if (!id) return;
    const target = pageContext.capture(id);
    if (!target.current()) return;
    // Queue synchronously, before leaving Edit can enqueue a detail reload.
    return serially(() => putItem(redirect, target));
  }

  async function putItem(redirect: boolean, target: ReturnType<typeof pageContext.capture>) {
    const id = target.id;
    if (!target.sameScope() || item.value?.id !== id) return;
    if (!location.value?.id && !parent.value?.id) {
      toast.error(t("items.toast.failed_save_no_location"));
      return;
    }
    const barcode = fieldsToSave();
    if (!barcode) return;

    saving.value = true;
    const isConvertingToLocation = item.value.entityType?.isLocation;
    if (isConvertingToLocation) {
      if (!target.current()) {
        saving.value = false;
        return;
      }
      const { isCanceled } = await confirm.open(t("items.edit.change_entity_type_confirm"));
      if (isCanceled || !target.current()) {
        saving.value = false;
        return;
      }
    }

    let purchasePrice = 0;
    let soldPrice = 0;
    if (item.value.purchasePrice) {
      purchasePrice = item.value.purchasePrice;
    }
    if (item.value.soldPrice) {
      soldPrice = item.value.soldPrice;
    }
    const rawMarketVal = item.value.estimatedMarketValue as number | string | null | undefined;
    const estimatedMarketValue =
      rawMarketVal === "" || rawMarketVal === null || rawMarketVal === undefined ? null : Number(rawMarketVal);

    const payload: EntityUpdate = {
      ...item.value,
      // A selected parent item is the entity's real parent; otherwise the
      // item hangs directly off the chosen location.
      parentId: parent.value?.id || location.value?.id || null,
      // Only when it's inside another item and the user picked a location —
      // echoing back an inherited one would pin it (#1688).
      locationId: parent.value?.id && locationExplicit.value ? location.value?.id || null : null,
      tagIds: item.value.tagIds,
      assetId: item.value.assetId,
      purchasePrice,
      estimatedMarketValue,
      soldPrice,
      // Date-only fields stay as YYYY-MM-DD strings — see types.Date on the
      // backend. The form/picker hold strings; sending the spread above is
      // sufficient.
      syncChildEntityLocations: item.value.syncChildEntityLocations,
      entityTypeId: item.value.entityType!.id,
    };

    payload.fields = barcode.fields;

    // fetch rejects when the connection drops; Save must work again afterwards.
    if (!target.sameScope() || item.value?.id !== id) {
      saving.value = false;
      return;
    }
    let response = await api.items.update(id, payload).catch(() => null);
    if (target.current() && (await confirmGarageResume(id, response)) && target.current()) {
      response = await api.items.update(id, { ...payload, confirmGarageResume: true }).catch(() => null);
    }
    if (target.current()) {
      const sale = await confirmGarageSale(id, String(payload.soldDate ?? ""), response, () => target.current());
      if (sale.status === "confirmed" && target.current()) {
        response = await api.items.update(id, { ...payload, ...sale.parts }).catch(() => null);
      } else if (sale.status === "canceled" || sale.status === "stale") {
        saving.value = false;
        return;
      }
    }

    saving.value = false;

    if (!target.current() || item.value?.id !== id) return;
    if (!response || response.error || response.data?.id !== id) {
      toast.error(t("items.toast.failed_save"));
      return;
    }
    fieldsSaved(barcode, response.data);
    committedSyncChildren = response.data.syncChildEntityLocations;

    toast.success(t("items.toast.item_saved"));
    if (isConvertingToLocation) {
      navigateTo("/location/" + id);
    } else if (redirect) {
      navigateTo("/item/" + id);
    }
  }

  type NonNullableStringKeys<T> = Extract<keyof T, keyof { [K in keyof T as T[K] extends string ? K : never]: any }>;
  type NonNullableNumberKeys<T> = Extract<keyof T, keyof { [K in keyof T as T[K] extends number ? K : never]: any }>;
  type BooleanKeys<T> = Extract<keyof T, keyof { [K in keyof T as T[K] extends boolean ? K : never]: any }>;
  type DateKeys<T> = Extract<keyof T, keyof { [K in keyof T as T[K] extends Date | string ? K : never]: any }>;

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
    min?: number;
  };

  interface BoolFormField {
    type: "checkbox";
    label: string;
    ref: BooleanKeys<EntityOut>;
  }

  type DateFormField = {
    type: "date";
    label: string;
    ref: DateKeys<EntityOut>;
  };

  type FormField = TextFormField | BoolFormField | DateFormField | NumberFormField;

  const mainFields: FormField[] = [
    {
      type: "text",
      label: "items.name",
      ref: "name",
      maxLength: 255,
      minLength: 1,
    },
    {
      type: "number",
      label: "items.quantity",
      ref: "quantity",
      min: 0,
    },
    {
      type: "markdown",
      label: "items.description",
      ref: "description",
      maxLength: 1000,
    },
    {
      type: "text",
      label: "items.serial_number",
      ref: "serialNumber",
      maxLength: 255,
    },
    {
      type: "text",
      label: "items.model_number",
      ref: "modelNumber",
      maxLength: 255,
    },
    {
      type: "text",
      label: "items.manufacturer",
      ref: "manufacturer",
      maxLength: 255,
    },
    {
      type: "markdown",
      label: "items.notes",
      ref: "notes",
      maxLength: 1000,
    },
    {
      type: "checkbox",
      label: "items.insured",
      ref: "insured",
    },
    {
      type: "checkbox",
      label: "items.archived",
      ref: "archived",
    },
    {
      type: "text",
      label: "items.asset_id",
      ref: "assetId",
    },
  ];

  const purchaseFields: FormField[] = [
    {
      type: "text",
      label: "items.purchased_from",
      ref: "purchaseFrom",
      maxLength: 255,
    },
    {
      type: "number",
      label: "items.purchase_price",
      ref: "purchasePrice",
    },
    {
      type: "date",
      label: "items.purchase_date",
      ref: "purchaseDate",
    },
  ];

  const estimatedMarketValueInput = computed<number | string | undefined>({
    get: () => item.value?.estimatedMarketValue ?? undefined,
    set: val => {
      if (!item.value) return;
      item.value.estimatedMarketValue = val === "" || val === undefined ? null : Number(val);
    },
  });

  const estimatedMarketValueFields: FormField[] = [
    {
      type: "date",
      label: "items.estimated_market_value_date",
      ref: "estimatedMarketValueDate",
    },
    {
      type: "textarea",
      label: "items.estimated_market_value_justification",
      ref: "estimatedMarketValueJustification",
      maxLength: 1000,
    },
  ];

  const warrantyFields: FormField[] = [
    {
      type: "checkbox",
      label: "items.lifetime_warranty",
      ref: "lifetimeWarranty",
    },
    {
      type: "date",
      label: "items.warranty_expires",
      ref: "warrantyExpires",
    },
    {
      type: "textarea",
      label: "items.warranty_details",
      ref: "warrantyDetails",
      maxLength: 1000,
    },
    {
      type: "checkbox",
      label: "items.notify_warranty_expiration",
      ref: "notifyWarrantyExpiration",
    },
  ];

  const canNotifyWarrantyExpiration = computed(
    () => !!item.value && !item.value.lifetimeWarranty && !!item.value.warrantyExpires
  );

  watchEffect(() => {
    if (!item.value) {
      return;
    }

    if (!canNotifyWarrantyExpiration.value && item.value.notifyWarrantyExpiration) {
      item.value.notifyWarrantyExpiration = false;
    }
  });

  const soldFields: FormField[] = [
    {
      type: "text",
      label: "items.sold_to",
      ref: "soldTo",
      maxLength: 255,
    },
    {
      type: "number",
      label: "items.sold_price",
      ref: "soldPrice",
    },
    {
      type: "date",
      label: "items.sold_at",
      ref: "soldDate",
    },
    {
      type: "textarea",
      label: "items.sold_notes",
      ref: "soldNotes",
      maxLength: 1000,
    },
  ];

  // - Attachments
  const attachmentCategory = ref<string>(AttachmentTypes.Attachment);
  const builtinCategories = new Set<string>(Object.values(AttachmentTypes));
  async function pastePhotos(files: File[]) {
    await uploadAttachment(files, AttachmentTypes.Photo);
  }
  usePasteImage(pastePhotos, () => !activeDialog.value && activeAlerts.value.length === 0);

  function getDroppedURL(event: DragEvent): string {
    const dt = event.dataTransfer;
    if (!dt) return "";

    const mozUrl = dt.getData("text/x-moz-url").split("\n")[0]?.trim() || "";
    const uriList = dt
      .getData("text/uri-list")
      .split("\n")
      .find(u => u.trim() && !u.startsWith("#"))
      ?.trim();

    return (mozUrl || uriList || dt.getData("text/plain").trim()).trim();
  }

  function isValidHttpURL(value: string): boolean {
    try {
      const parsed = new URL(value);
      return parsed.protocol === "http:" || parsed.protocol === "https:";
    } catch {
      return false;
    }
  }

  function fallbackLinkTitle(value: string): string {
    try {
      const parsed = new URL(value);
      return parsed.hostname + parsed.pathname;
    } catch {
      return value;
    }
  }

  async function handleAttachmentCardDrop(event: DragEvent) {
    event.preventDefault();
    const dt = event.dataTransfer;
    if (!dt) return;

    const customCategoryId = builtinCategories.has(attachmentCategory.value) ? undefined : attachmentCategory.value;
    const attachmentType = customCategoryId
      ? AttachmentTypes.Attachment
      : (attachmentCategory.value as AttachmentTypes);
    if (dt.files && dt.files.length > 0) {
      await uploader.upload(Array.from(dt.files), attachmentType, { form: formToken, customCategoryId });
      return;
    }

    const droppedURL = getDroppedURL(event);
    if (!droppedURL) return;

    if (!isValidHttpURL(droppedURL)) {
      toast.error(t("items.toast.failed_upload_attachment"));
      return;
    }

    const title = fallbackLinkTitle(droppedURL);
    const { data, error } = await api.items.attachments.addExternalLink(
      itemId.value,
      "link",
      droppedURL,
      title,
      attachmentType,
      customCategoryId ? { customCategoryId } : undefined
    );

    if (error) {
      toast.error(t("items.toast.failed_upload_attachment"));
      return;
    }

    toast.success(t("items.toast.attachment_uploaded"));
    if (item.value?.id === data.id) item.value.attachments = uploader.withoutRemoved(data.attachments);
  }

  async function uploadAttachment(files: File[] | null, type: AttachmentTypes) {
    await uploader.upload(files, type, { form: formToken });
  }

  const confirm = useConfirm();

  async function deleteAttachment(attachmentId: string) {
    const id = item.value?.id;
    if (!id || !item.value.attachments.some(a => a.id === attachmentId)) return;
    const target = pageContext.capture(id);
    if (!target.current()) return;
    const confirmed = await confirm.open(t("items.delete_attachment_confirm"));
    if (confirmed.isCanceled || !confirmed.data || !target.current()) return;

    const response = await api.items.attachments.delete(id, attachmentId).catch(() => null);
    if (!response || response.error || response.status !== 204) {
      if (target.current()) toast.error(t("items.toast.failed_delete_attachment"));
      return;
    }
    if (!target.sameScope()) return;
    // Propagate the deletion to the mounted parent and any pending whole-item
    // response even if this edit tab was left after the request was dispatched.
    uploader.remove(attachmentId);
    if (target.current() && item.value?.id === id) {
      toast.success(t("items.toast.attachment_deleted"));
      item.value.attachments = uploader.withoutRemoved(item.value.attachments);
    }
  }

  // - Product barcode
  const productBarcode = computed({
    get: () => fieldValue(item.value?.fields ?? [], PRODUCT_BARCODE_FIELD),
    set: value => (item.value.fields = upsertTextField(item.value.fields, PRODUCT_BARCODE_FIELD, value)),
  });

  function lookupBarcode() {
    // A result that arrives after moving to another item is dropped.
    const id = item.value.id;
    openDialog(DialogID.ProductImport, {
      params: {
        input: productBarcode.value,
        edit: {
          current: {
            name: item.value.name,
            description: item.value.description,
            manufacturer: item.value.manufacturer,
            modelNumber: item.value.modelNumber,
            barcode: productBarcode.value,
            fields: item.value.fields,
          },
          onApply: result => {
            if (item.value?.id === id) void applyLookup(result);
          },
        },
      },
    });
  }

  const uploadWithChoice = useAttachmentUploadWithChoice();

  async function applyLookup(result: { rows: DiffRow[]; barcode: ProductBarcode; image?: string }) {
    item.value = applyDiff(item.value, result.rows, result.barcode);
    if (result.rows.some(r => r.kind === "barcode" && r.selected)) appliedBarcode = result.barcode;
    if (result.rows.some(r => r.selected)) toast.info(t("items.edit.lookup_applied"));
    if (!result.image) return;

    // Added directly: uploadAttachment would also save the unreviewed form.
    const hasPhoto = item.value.attachments.some(a => a.type === "photo");
    const { data, error } = await uploadWithChoice(
      item.value.id,
      dataURLtoFile(result.image, "product_view.jpg"),
      AttachmentTypes.Photo,
      { primary: hasPhoto ? undefined : true }
    );
    if (error) {
      toast.error(t("items.toast.failed_upload_attachment"));
      return;
    }
    if (item.value?.id === data.id) item.value.attachments = uploader.withoutRemoved(data.attachments);
    if (data.deduplicated) toast.info(t("attachment_catalog.already_attached"));
    else toast.success(t("items.toast.attachment_uploaded"));
  }

  const editingAttachment = shallowRef<ItemAttachment>();

  function openAttachmentEditDialog(attachment: ItemAttachment) {
    editingAttachment.value = attachment;
    openDialog(DialogID.AttachmentEdit);
  }

  function addField() {
    item.value.fields.push({
      id: null,
      clientRef: crypto.randomUUID(),
      name: "Field Name",
      type: "text",
      textValue: "",
      numberValue: 0,
      booleanValue: false,
      timeValue: null,
    } as unknown as EntityFieldData);
  }

  const { query, results, isLoading, searchOutcome, triggerSearch } = useItemSearch(api, {
    immediate: false,
  });
  const parent = ref();
  // Resolved location shown in the "Location" selector. Kept separate from
  // `parent` (the "Parent Item" selector): when a parent item is chosen it
  // becomes the entity's real parent, while this stays the location the item
  // ultimately lives in (#1589).
  const location = ref();
  // True when `location` is the user's own choice, not inherited. Only explicit
  // choices are written back, so nested items follow their parent by default.
  const locationExplicit = ref(false);

  async function keyboardSave(e: KeyboardEvent) {
    if ((!e.metaKey && !e.ctrlKey) || e.key.toLowerCase() !== "s" || e.repeat) return;
    e.preventDefault();
    await saveItem(!e.shiftKey);
  }

  let locationPreviewRequest = 0;
  async function maybeSyncWithParentLocation() {
    const request = ++locationPreviewRequest;
    const target = pageContext.capture(itemId.value);
    if (parent.value && parent.value.id) {
      const parentId = parent.value.id;
      const current = () => target.current() && request === locationPreviewRequest && parent.value?.id === parentId;
      const result = await api.items.get(parentId).catch(() => null);

      if (!current()) return;
      if (!result || result.error) {
        toast.error(t("items.toast.error_loading_parent_data"));
        return;
      }

      const data = result.data;
      let parentLocation;
      try {
        parentLocation = await inheritedLocationForChild(data, async id => {
          const ancestor = await api.items.get(id);
          if (ancestor.error || !ancestor.data) throw new Error("Failed to load containment ancestor");
          return ancestor.data;
        });
      } catch {
        if (current()) {
          toast.error(t("items.toast.error_loading_parent_data"));
        }
        return;
      }
      if (!current()) return;

      // A syncing parent clears its children's own locations whenever it is
      // saved, so an own location picked here wouldn't stick.
      if (data.syncChildEntityLocations) {
        location.value = parentLocation;
        locationExplicit.value = false;
        toast.info(t("items.toast.sync_child_location"));
        return;
      }

      // Show where it lands by default, i.e. the parent's location (#1589).
      // Leave a location the user picked alone — overwriting it here is what
      // made "child of X, stored in Y" impossible (#1688). Say so when the
      // location changes, so an accessory stored elsewhere isn't moved silently.
      if (!locationExplicit.value) {
        const previousId = location.value?.id;
        location.value = parentLocation;
        if (previousId && parentLocation && previousId !== parentLocation.id) {
          toast.info(
            t("items.toast.location_follows_parent", {
              location: parentLocation.name,
            })
          );
        }
      }
    }
  }

  function onLocationChanged() {
    // Location says where the item is stored, not what it belongs to, so the
    // parent stays selected (#1688).
    locationExplicit.value = !!location.value?.id;
  }

  async function syncChildEntityLocations(value: boolean) {
    const target = pageContext.capture(itemId.value);
    if (!target.current() || item.value?.id !== target.id) return;
    const intent = ++syncIntent;
    item.value.syncChildEntityLocations = value;
    const saved = await serially(() => putSyncChildEntityLocations(target, value));
    if (!saved && target.current() && item.value?.id === target.id && intent === syncIntent) {
      item.value.syncChildEntityLocations = committedSyncChildren;
    }
  }

  async function putSyncChildEntityLocations(target: ReturnType<typeof pageContext.capture>, value: boolean) {
    if (!target.current() || item.value?.id !== target.id) return false;
    if (!location.value?.id && !parent.value?.id) {
      toast.error(t("items.toast.failed_save_no_location"));
      return false;
    }

    const barcode = fieldsToSave();
    if (!barcode) return false;

    const payload: EntityUpdate = {
      ...item.value,
      parentId: parent.value?.id || location.value?.id || null,
      locationId: parent.value?.id && locationExplicit.value ? location.value?.id || null : null,
      tagIds: item.value.tagIds,
      assetId: item.value.assetId,
      syncChildEntityLocations: value,
      fields: barcode.fields,
    };

    const result = await api.items.update(target.id, payload).catch(() => null);
    if (!target.current() || item.value?.id !== target.id) return false;
    if (!result || result.error || result.data?.id !== target.id) {
      toast.error(t("items.toast.failed_save"));
      return false;
    }

    fieldsSaved(barcode, result.data);
    committedSyncChildren = result.data.syncChildEntityLocations;
    toast.success(
      t(value ? "items.toast.child_items_location_synced" : "items.toast.child_items_location_no_longer_synced")
    );
    return true;
  }

  onMounted(() => {
    window.addEventListener("keydown", keyboardSave);
  });

  onUnmounted(() => {
    window.removeEventListener("keydown", keyboardSave);
  });
</script>

<template>
  <div v-if="item" class="pb-8">
    <ItemAttachmentMetadataEditor
      :entity-id="itemId"
      :attachment="editingAttachment"
      @updated="item.attachments = uploader.withoutRemoved($event)"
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
        <Button v-write-guard size="sm" :disabled="saving" @click="saveItem(true)">
          <MdiLoading v-if="saving" class="animate-spin" />
          <MdiContentSaveOutline v-else />
          {{ $t("global.save") }}
        </Button>
      </div>
      <div v-if="!requestPending" class="space-y-6">
        <BaseCard class="overflow-visible">
          <template #title> {{ $t("items.edit_details") }} </template>
          <div class="mb-6 grid gap-4 border-t px-5 pt-2 md:grid-cols-2">
            <div class="flex flex-col gap-1">
              <LocationSelector v-model="location" @update:model-value="onLocationChanged()" />
              <p v-if="parent?.id && location?.id" class="px-1 text-xs text-muted-foreground">
                {{ locationExplicit ? $t("items.location_hint_own") : $t("items.location_hint_inherited") }}
              </p>
            </div>
            <ItemSelector
              v-model="parent"
              v-model:search="query"
              :items="results"
              item-text="name"
              :label="$t('items.parent_item')"
              no-results-text="Type to search..."
              :exclude-items="[item]"
              :is-loading="isLoading"
              :search-outcome="searchOutcome"
              :trigger-search="triggerSearch"
              @update:model-value="maybeSyncWithParentLocation()"
            />
            <div class="flex flex-col gap-2">
              <Label for="sync-child-locations" class="px-1">{{ $t("items.sync_child_locations") }}</Label>
              <Switch
                id="sync-child-locations"
                v-write-guard
                :model-value="item.syncChildEntityLocations"
                @update:model-value="syncChildEntityLocations"
              />
            </div>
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
            <div class="flex flex-col gap-2 border-b px-4 pb-4 pt-2 sm:px-6">
              <FormTextField
                v-model="productBarcode"
                inputmode="numeric"
                :label="$t('components.item.product_lookup.product_barcode')"
                inline
              />
              <Button
                v-write-guard
                type="button"
                variant="outline"
                class="w-full sm:w-auto sm:self-end"
                @click="lookupBarcode"
              >
                <MdiBarcodeScan class="mr-2 size-5" aria-hidden="true" />
                {{ $t("items.edit.lookup_barcode") }}
              </Button>
            </div>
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
                  :min="field.min"
                  :label="$t(field.label)"
                  inline
                />
                <FormDatePicker
                  v-else-if="field.type === 'date'"
                  v-model="item[field.ref]"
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

        <BaseCard v-if="preferences.editorAdvancedView">
          <template #title> {{ $t("items.custom_fields") }} </template>
          <div class="space-y-4 divide-y border-t px-5">
            <div
              v-for="(field, idx) in item.fields"
              :key="field.clientRef || field.id || `field-${idx}`"
              class="grid grid-cols-2 gap-2 pt-4 md:grid-cols-4"
            >
              <!-- <FormSelect v-model:value="field.type" label="Field Type" :items="fieldTypes" value-key="value" /> -->
              <FormTextField v-model="field.name" :label="$t('global.name')" />
              <div class="col-span-3 flex items-end">
                <FormTextField v-model="field.textValue" :label="$t('global.value')" :max-length="500" />
                <Tooltip>
                  <TooltipTrigger as-child>
                    <Button
                      size="icon"
                      variant="destructive"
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
            <Button size="sm" @click="addField">
              {{ $t("global.add") }}
            </Button>
          </div>
        </BaseCard>

        <Card class="overflow-visible shadow-xl" @dragover.prevent @drop.prevent="handleAttachmentCardDrop">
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
              <ItemAttachmentUploadControls v-model="attachmentCategory" dropzone :form="formToken" />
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
                class="flex flex-wrap items-center justify-end gap-2 py-3 pl-3 pr-4 text-sm"
              >
                <!-- On a phone the name takes its own line, so the buttons never crowd it. -->
                <p class="min-w-0 basis-full break-words sm:flex-1 sm:basis-0">
                  {{ attachment.title }}
                  <span
                    v-if="attachmentFilename(attachment) !== attachment.title"
                    class="block text-sm text-muted-foreground"
                    >{{ attachmentFilename(attachment) }}</span
                  >
                </p>
                <p class="mr-auto sm:mr-2">
                  {{ attachmentCategoryLabel(attachment, $t) }}
                </p>
                <div class="flex shrink-0 justify-end gap-2">
                  <ItemDocumentPreviewButton :item-id="item.id" :attachment="attachment" variant="outline" />
                  <Tooltip
                    v-if="
                      attachment.mimeType === 'link/url' ||
                      (attachment.path ?? '').startsWith('http://') ||
                      (attachment.path ?? '').startsWith('https://')
                    "
                  >
                    <TooltipTrigger as-child>
                      <Button variant="outline" size="icon" as-child>
                        <a
                          :href="attachment.path"
                          target="_blank"
                          rel="noopener noreferrer"
                          :aria-label="$t('items.edit.open_link')"
                        >
                          <MdiOpenInNew aria-hidden="true" />
                        </a>
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>
                      {{ $t("components.item.attachments_list.open_new_tab") }}
                    </TooltipContent>
                  </Tooltip>
                  <Tooltip>
                    <TooltipTrigger as-child>
                      <Button
                        v-write-guard
                        variant="destructive"
                        size="icon"
                        :aria-label="$t('global.delete')"
                        @click="deleteAttachment(attachment.id)"
                      >
                        <MdiDelete />
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>{{ $t("global.delete") }}</TooltipContent>
                  </Tooltip>
                  <Tooltip>
                    <TooltipTrigger as-child>
                      <Button
                        v-write-guard
                        size="icon"
                        :aria-label="$t('global.edit')"
                        @click="openAttachmentEditDialog(attachment)"
                      >
                        <MdiPencil />
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>{{ $t("global.edit") }}</TooltipContent>
                  </Tooltip>
                </div>
              </li>
            </ul>
          </div>
        </Card>

        <Card v-if="preferences.editorAdvancedView" class="overflow-visible shadow-xl">
          <div class="px-4 py-5 sm:px-6">
            <h3 class="text-lg font-medium leading-6">
              {{ $t("items.purchase_details") }}
            </h3>
          </div>
          <div class="border-t sm:p-0">
            <div v-for="field in purchaseFields" :key="field.ref" class="grid grid-cols-1 sm:divide-y">
              <div class="border-b px-4 pb-4 pt-2 sm:px-6">
                <FormTextArea
                  v-if="field.type === 'textarea'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'text'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'number'"
                  v-model.number="item[field.ref]"
                  type="number"
                  step="any"
                  :min="field.min"
                  :label="$t(field.label)"
                  inline
                />
                <FormDatePicker
                  v-else-if="field.type === 'date'"
                  v-model="item[field.ref]"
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
        </Card>

        <Card v-if="preferences.editorAdvancedView" class="overflow-visible shadow-xl">
          <div class="px-4 py-5 sm:px-6">
            <h3 class="text-lg font-medium leading-6">
              {{ $t("items.estimated_market_value_details") }}
            </h3>
          </div>
          <div class="border-t sm:p-0">
            <div class="grid grid-cols-1 sm:divide-y">
              <div class="border-b px-4 pb-4 pt-2 sm:px-6">
                <FormTextField
                  v-model.number="estimatedMarketValueInput"
                  type="number"
                  step="any"
                  :label="$t('items.estimated_market_value')"
                  inline
                />
              </div>
            </div>
            <div v-for="field in estimatedMarketValueFields" :key="field.ref" class="grid grid-cols-1 sm:divide-y">
              <div class="border-b px-4 pb-4 pt-2 sm:px-6">
                <FormTextArea
                  v-if="field.type === 'textarea'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'text'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'number'"
                  v-model.number="item[field.ref]"
                  type="number"
                  step="any"
                  :min="field.min"
                  :label="$t(field.label)"
                  inline
                />
                <FormDatePicker
                  v-else-if="field.type === 'date'"
                  v-model="item[field.ref]"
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
        </Card>

        <Card v-if="preferences.editorAdvancedView" class="overflow-visible shadow-xl">
          <div class="px-4 py-5 sm:px-6">
            <h3 class="text-lg font-medium leading-6">
              {{ $t("items.warranty_details") }}
            </h3>
          </div>
          <div class="border-t sm:p-0">
            <div v-for="field in warrantyFields" :key="field.ref" class="grid grid-cols-1 sm:divide-y">
              <div
                v-if="field.ref !== 'notifyWarrantyExpiration' || canNotifyWarrantyExpiration"
                class="border-b px-4 pb-4 pt-2 sm:px-6"
              >
                <FormTextArea
                  v-if="field.type === 'textarea'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'text'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'number'"
                  v-model.number="item[field.ref]"
                  type="number"
                  step="any"
                  :min="field.min"
                  :label="$t(field.label)"
                  inline
                />
                <FormDatePicker
                  v-else-if="field.type === 'date'"
                  v-model="item[field.ref]"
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
        </Card>

        <Card v-if="preferences.editorAdvancedView" class="overflow-visible shadow-xl">
          <div class="px-4 py-5 sm:px-6">
            <h3 class="text-lg font-medium leading-6">
              {{ $t("items.sold_details") }}
            </h3>
          </div>
          <div class="border-t sm:p-0">
            <div v-for="field in soldFields" :key="field.ref" class="grid grid-cols-1 sm:divide-y">
              <div class="border-b px-4 pb-4 pt-2 sm:px-6">
                <FormTextArea
                  v-if="field.type === 'textarea'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'text'"
                  v-model="item[field.ref]"
                  :label="$t(field.label)"
                  inline
                  :max-length="field.maxLength"
                  :min-length="field.minLength"
                />
                <FormTextField
                  v-else-if="field.type === 'number'"
                  v-model.number="item[field.ref]"
                  type="number"
                  step="any"
                  :min="field.min"
                  :label="$t(field.label)"
                  inline
                />
                <FormDatePicker
                  v-else-if="field.type === 'date'"
                  v-model="item[field.ref]"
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
        </Card>
      </div>
    </section>
  </div>
</template>
