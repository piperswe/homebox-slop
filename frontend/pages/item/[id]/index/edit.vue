<script setup lang="ts">
  import CablePanel from "~/components/Item/CablePanel.vue";
  import ProfileForm from "~/components/Garage/ProfileForm.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import { usageRequestKey } from "~/lib/garage-usage";
  import type {
    DetailDraft,
    DetailEdit,
    GarageVehicleDefinitions,
    ItemDetailContext,
  } from "~/lib/api/types/data-contracts";
  import { newUUID } from "~/lib/uuid";
  import { invalidNumberField } from "~/lib/custom-fields";
  import {
    itemFormFields,
    priceToSave,
    sectionForHash,
    shownPrice,
    type ItemFormField,
    type ItemFormSection,
  } from "~/lib/item-form";
  import ItemEditField from "~/components/Item/EditField.vue";
  import ItemEditSection from "~/components/Item/EditSection.vue";
  import ItemAttachmentFileDetails from "~/components/Item/AttachmentFileDetails.vue";
  import { attachmentCategoryLabel } from "~/lib/attachments/organization";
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
  import { AUTOMATIC_CATEGORY, linkCategory, uploadCategory, withAdded } from "~/lib/attachments/upload";
  import ItemAttachmentUploadControls from "~/components/Item/AttachmentUploadControls.vue";
  import MdiOpenInNew from "~icons/mdi/open-in-new";
  import { Button } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
  import Currency from "~/components/global/Currency.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import { Switch } from "@/components/ui/switch";
  import { Label } from "@/components/ui/label";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormCustomFieldValue from "~/components/Form/CustomFieldValue.vue";
  import LocationSelector from "~/components/Location/Selector.vue";
  import ItemSelector from "~/components/Item/Selector.vue";
  import TagSuggestions from "~/components/Tag/Suggestions.vue";
  import TagSelector from "~/components/Tag/Selector.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import { Card } from "~/components/ui/card";
  import PasteImageButton from "~/components/Form/PasteImageButton.vue";
  import EntitySelector from "~/components/Entity/Selector.vue";
  import { useEntityTypeStore } from "~/stores/entityTypes";
  import MdiBarcodeScan from "~icons/mdi/barcode-scan";
  import { dataURLtoFile } from "~/components/Form/photo-uploader";
  import {
    hasAddedDuplicate,
    normalizeProductBarcode,
    snapshotProductBarcode,
    type ProductBarcode,
  } from "~~/lib/product-barcode";
  import { applyDiff, type DiffRow } from "~~/lib/product-merge";
  import { asRecordError, isRecordId, recordFailure, RecordError } from "~~/lib/record-state";
  import { itemWrites } from "~~/lib/serial-queue";
  import { cableHistoryMessage, withReason } from "~/lib/request-error";

  const { t } = useI18n();
  const confirmGarageResume = useConfirmGarageResume();
  const confirmGarageSale = useConfirmGarageSale();

  const { openDialog, activeDialog, activeAlerts } = useDialog();

  definePageMeta({
    middleware: ["auth"],
  });

  const props = defineProps<{ adaptiveContext: ItemDetailContext }>();
  const emit = defineEmits<{ missing: [] }>();
  const { readOnly } = useGarageContext();
  let pristine = "";
  let originalSerial = "";
  const route = useRoute();
  const router = useRouter();
  const groupId = props.adaptiveContext.garage.groupId;
  const draft = shallowRef<DetailDraft>();
  const definitions = shallowRef<GarageVehicleDefinitions>();
  const profileForm = ref<InstanceType<typeof ProfileForm>>();
  const cableForm = ref<InstanceType<typeof CablePanel>>();
  const setupCable = route.query.setup === "cable" && !!props.adaptiveContext.canSetupCable;
  const editingCable = computed(() => draft.value?.canEditCable || setupCable);
  const setupVehicle =
    route.query.setup === "vehicle" &&
    !!props.adaptiveContext.garage.canEnable &&
    props.adaptiveContext.garage.canWrite;
  const editorRequest = new AbortController();
  const saveError = ref("");
  const serialVisible = ref(false);
  const editingVehicle = computed(() => {
    if (!draft.value || !(draft.value.canEditVehicle || setupVehicle)) return;
    return { ...props.adaptiveContext.garage, profile: draft.value.vehicle, itemSerial: draft.value.item.serialNumber };
  });
  const destination = () => {
    const base = "/item/" + itemId.value;
    const prior = window.history.state?.itemReturn;
    if (typeof prior === "string" && router.resolve(prior).path === base) return prior;
    return base;
  };
  onScopeDispose(() => editorRequest.abort());
  const api = useUserApi();
  const preferences = useViewPreferences();

  const entityTypeStore = useEntityTypeStore();

  const itemId = computed<string>(() => route.params.id as string);
  const pageContext = useItemDetailContext(itemId);

  // The stored barcode as last loaded or saved, and the last one a lookup put in.
  let savedBarcode = snapshotProductBarcode({ productBarcode: "", fields: [] });
  let appliedBarcode: ProductBarcode | null = null;

  const tagStore = useTagStore();
  const tags = computed(() => tagStore.tags);

  const uploader = useInjectedAttachmentUploader();
  // Identifies this mounted form: an upload started by an earlier one must not save it.
  const formToken = Symbol("edit-form");
  // The last upload finished before each fetch of the item began.
  const uploadSeqAtFetch = new WeakMap<EntityOut, number>();
  async function loadDraft(signal: AbortSignal) {
    const result = await api.items.editDraft(itemId.value, groupId, signal);
    if (result.error || result.data.item.id !== itemId.value || signal.aborted)
      throw new RecordError(t("items.toast.failed_load_item"), result);
    if (result.data.canEditVehicle || setupVehicle) {
      const options = await api.garage.definitions(groupId, signal);
      if (options.error || signal.aborted) throw new RecordError(t("garage.load_error"), { ...options, status: 0 });
      definitions.value = options.data;
    }
    draft.value = result.data;
    return { ...result, data: { ...result.data.item, serialNumber: result.data.item.serialNumber ?? "" } };
  }
  const unavailable = useUnavailableOffline(
    () => {
      // Never over a form that has loaded meanwhile.
      if (!item.value) void refresh();
    },
    () => requestPending.value
  );
  const {
    data: nullableItem,
    refresh,
    pending: requestPending,
    error: draftError,
  } = useAsyncData(async (_nuxt, request) => {
    const target = pageContext.capture(itemId.value);
    // Also once a newer load, by hand or by itself, has taken this one's place.
    const signal = AbortSignal.any([editorRequest.signal, request.signal]);
    await itemWrites.idle();
    if (!target.current() || signal.aborted) return;
    const uploadSeq = uploader.stored.value?.seq ?? 0;
    const result = await loadDraft(signal).catch(error => {
      if (error instanceof RecordError && target.current() && !signal.aborted) {
        unavailable(error);
        // The page around this form still shows the item, which was deleted meanwhile.
        if (recordFailure(error, true) === "missing") emit("missing");
      }
      throw error;
    });
    if (!target.current() || signal.aborted) return;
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
    savedBarcode = snapshotProductBarcode(data);

    uploadSeqAtFetch.set(data, uploadSeq);
    return data;
  });

  const draftFailure = computed(() => recordFailure(asRecordError(draftError.value), isRecordId(itemId.value)));

  const item = ref<EntityOut & { tagIds: string[] }>(null as never);
  usePageTitle(() => (item.value ? `${t("global.edit")}: ${item.value.name}` : null));

  // A reminder only goes when its owner removes the date it counts to, and comes
  // back with that date. Opening the form must not change what is stored.
  const reminder = (() => {
    type Terms = Pick<EntityOut, "lifetimeWarranty" | "warrantyExpires" | "notifyWarrantyExpiration">;
    let loaded: Terms | undefined;
    let cleared = false;
    watch(
      () => [item.value?.lifetimeWarranty, item.value?.warrantyExpires],
      ([lifetime, expires]) => {
        if (!item.value || !loaded) return;
        if (lifetime === loaded.lifetimeWarranty && expires === loaded.warrantyExpires) {
          if (cleared) item.value.notifyWarrantyExpiration = loaded.notifyWarrantyExpiration;
          cleared = false;
        } else if (!canNotifyWarrantyExpiration.value && item.value.notifyWarrantyExpiration) {
          item.value.notifyWarrantyExpiration = false;
          cleared = true;
        }
      },
      { flush: "sync" }
    );
    return {
      load(terms: Terms) {
        loaded = { ...terms };
        cleared = false;
      },
    };
  })();
  const serially = useSerialEntitySave(itemWrites);

  // A watch, not a watchEffect: an upload finishing must not copy the fetched
  // item over the form again.
  watch(
    nullableItem,
    fetched => {
      if (!fetched || !pageContext.sameScope() || fetched.id !== itemId.value) {
        return;
      }
      item.value = {
        ...fetched,
        fields: fetched.fields ?? [],
        tagIds: fetched.tags.map(l => l.id) ?? [],
        // An unknown price reads as empty instead of as a price of zero.
        purchasePrice: shownPrice(fetched.purchasePrice, fetched.purchasePriceKnown) as number,
        soldPrice: shownPrice(fetched.soldPrice, fetched.soldPriceKnown) as number,
      };
      reminder.load(fetched);

      pristine = fieldSnapshot();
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
    if (batch.needsRefresh && target.current() && batch.itemId === item.value?.id) {
      try {
        const seq = uploader.stored.value?.seq ?? 0;
        const res = await api.items.garageInventory(batch.itemId, groupId);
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

  const saving = ref(false);

  /** The barcode and fields to send, or null when the product barcode was changed to an invalid one. */
  function fieldsToSave() {
    const holder = normalizeProductBarcode(
      { productBarcode: item.value.productBarcode, fields: item.value.fields },
      savedBarcode,
      appliedBarcode
    );
    if (!holder) {
      toast.error(
        hasAddedDuplicate(item.value.fields, savedBarcode)
          ? t("components.item.product_lookup.duplicate_field")
          : t("components.item.product_import.error_invalid_barcode")
      );
      return null;
    }
    return {
      fields: holder.fields,
      productBarcode: holder.productBarcode ?? "",
      entered: snapshotProductBarcode(item.value),
      applied: appliedBarcode,
    };
  }

  function fieldSnapshot() {
    const { attachments, serialNumber, tagIds, ...fields } = item.value;
    return JSON.stringify([
      fields,
      [...tagIds].sort(),
      draft.value?.vehicle ? undefined : serialNumber,
      parent.value?.id,
      location.value?.id,
      locationExplicit.value,
    ]);
  }
  const dirty = computed(
    () =>
      !!item.value &&
      (fieldSnapshot() !== pristine ||
        profileForm.value?.changed() ||
        cableForm.value?.changed() ||
        cableForm.value?.added() ||
        (serialVisible.value && item.value.serialNumber !== originalSerial))
  );
  const unsaved = useUnsavedChanges({
    changed: () => pageContext.sameScope() && !!dirty.value,
    busy: () => saving.value && pageContext.sameScope(),
  });

  async function showSerial() {
    if (!groupId || !draft.value?.vehicle) return;
    const result = await api.garage.get(groupId, itemId.value, true, editorRequest.signal).catch(() => null);
    if (
      !result ||
      result.error ||
      result.data.groupId !== groupId ||
      result.data.entityId !== itemId.value ||
      result.data.profile?.revision !== draft.value.vehicle.revision ||
      editorRequest.signal.aborted
    ) {
      saveError.value = t("detail_tabs.review");
      return;
    }
    item.value.serialNumber = result.data.itemSerial ?? "";
    originalSerial = item.value.serialNumber;
    serialVisible.value = true;
    // The button that had the focus is gone.
    await reveal("edit-serialNumber");
  }

  const errorNotice = ref<HTMLElement>();
  watch(saveError, async message => {
    if (message) {
      await nextTick();
      errorNotice.value?.focus();
    }
  });
  const uncertain = ref<string>();
  let intent = "",
    lastBody = "";
  async function checkSavedVersion() {
    if (!groupId || !draft.value || !uncertain.value || saving.value || readOnly.value) return;
    saving.value = true;
    try {
      const result = await api.items.editDraft(itemId.value, groupId, editorRequest.signal).catch(() => null);
      if (!result || result.error || editorRequest.signal.aborted || result.data.item.id !== itemId.value) return;
      if (result.data.fieldToken !== draft.value.fieldToken) {
        saveError.value = t("detail_tabs.review");
        return;
      }
      // The stored state still matches the original draft. Changing the payload
      // now creates a fresh intent, with the original stale-field guard intact.
      uncertain.value = undefined;
      saveError.value = t("detail_tabs.unchanged");
    } finally {
      saving.value = false;
    }
  }
  // Connectors that a save of this form already added to the collection.
  const keptConnectors: string[] = [];
  function withKept(message: string) {
    if (!keptConnectors.length) return message;
    return message + " " + t("cables.ui.connectors_kept", { names: fmtList(keptConnectors) });
  }
  async function saveAdaptive(payload: EntityUpdate) {
    if (!draft.value || !groupId || editorRequest.signal.aborted) return;
    const id = itemId.value;
    const cable = editingCable.value ? cableForm.value?.command() : undefined;
    if ((setupCable || cableForm.value?.changed()) && !cable) {
      saveError.value = t("cables.ui.load_details");
      return;
    }
    const profile = profileForm.value?.draft();
    if (setupVehicle && !profile) {
      saveError.value = t("garage.save_error");
      return;
    }
    // Only send fields accepted by the inventory writer. Attachment rows and
    // nested summaries are independently owned, never part of this draft.
    const fields: EntityUpdate = {
      id,
      name: payload.name,
      description: payload.description,
      assetId: payload.assetId,
      quantity: payload.quantity,
      insured: payload.insured,
      archived: payload.archived,
      parentId: payload.parentId,
      locationId: payload.locationId,
      entityTypeId: payload.entityTypeId,
      tagIds: payload.tagIds,
      fields: payload.fields,
      syncChildEntityLocations: payload.syncChildEntityLocations,
      manufacturer: payload.manufacturer,
      modelNumber: payload.modelNumber,
      productBarcode: payload.productBarcode,
      serialNumber: payload.serialNumber,
      warrantyDetails: payload.warrantyDetails,
      warrantyExpires: payload.warrantyExpires,
      lifetimeWarranty: payload.lifetimeWarranty,
      notifyWarrantyExpiration: payload.notifyWarrantyExpiration,
      purchasePrice: payload.purchasePrice,
      purchaseFrom: payload.purchaseFrom,
      purchaseDate: payload.purchaseDate,
      estimatedMarketValue: payload.estimatedMarketValue,
      estimatedMarketValueDate: payload.estimatedMarketValueDate,
      estimatedMarketValueJustification: payload.estimatedMarketValueJustification,
      soldDate: payload.soldDate,
      soldPrice: payload.soldPrice,
      soldTo: payload.soldTo,
      soldNotes: payload.soldNotes,
      notes: payload.notes,
      setPurchasePriceKnown: payload.setPurchasePriceKnown,
      setSoldPriceKnown: payload.setSoldPriceKnown,
    };
    let command: DetailEdit = {
      item: fields,
      fieldToken: draft.value.fieldToken,
      requestKey: "",
      changeSerial: !draft.value.vehicle || serialVisible.value,
      changeVin: false,
      changeFrame: false,
      ...(setupCable || cableForm.value?.changed() ? { cable } : {}),
      ...profile,
    };
    const fingerprint = JSON.stringify(command);
    // Retry the exact accepted payload, including any warning acknowledgements.
    // Switching intent after a lost response requires first reviewing persisted data.
    if (uncertain.value && lastBody !== fingerprint) {
      saveError.value = t("detail_tabs.unknown_save");
      return;
    }
    if (lastBody !== fingerprint) {
      intent = usageRequestKey();
      lastBody = fingerprint;
    }
    command.requestKey = intent;
    if (command.cable) command.cable.requestKey = intent;
    if (command.vehicle) command.vehicle.requestKey = intent;
    if (uncertain.value) command = JSON.parse(uncertain.value) as DetailEdit;
    saveError.value = "";
    const send = async () => {
      if (editorRequest.signal.aborted || !pageContext.sameScope()) return null;
      const response = await api.items.saveDetail(id, groupId, command, editorRequest.signal).catch(() => null);
      if (response && response.status > 0 && response.status < 500) uncertain.value = undefined;
      return response;
    };
    // What the profile names must exist before it. This is all that a failed save can leave behind.
    const connectors = await cableForm.value?.saveConnectors(
      () => !editorRequest.signal.aborted && pageContext.sameScope()
    );
    if (editorRequest.signal.aborted || !pageContext.sameScope()) return;
    keptConnectors.push(...(connectors?.names ?? []));
    if (connectors && !connectors.ok) {
      saveError.value = withKept(
        t("cables.ui." + (connectors.problem ?? "connector_failed"), {
          name: connectors.failed ?? "",
        })
      );
      return;
    }
    let result = await send();
    if (editorRequest.signal.aborted) return;
    if (await confirmGarageResume(id, result)) {
      command.item!.confirmGarageResume = true;
      result = await send();
    }
    const target = pageContext.capture(id);
    if (!target.current() || editorRequest.signal.aborted) return;
    const sale = await confirmGarageSale(id, String(fields.soldDate ?? ""), result, target.current);
    if (!target.current() || sale.status === "stale" || sale.status === "canceled") return;
    if (sale.status === "confirmed") {
      Object.assign(command.item!, sale.parts);
      result = await send();
    }
    if (
      command.vehicle &&
      result?.status === 409 &&
      (result.data as { error?: string }).error === "review the identifier warnings before saving"
    ) {
      if (
        !(
          await confirm.open({
            title: t("confirm.save_identifiers"),
            message: t("detail_tabs.review_identifiers"),
            tone: "default",
          })
        ).data
      )
        return;
      command.vehicle.reviewIdentifiers = true;
      result = await send();
    }
    if (editorRequest.signal.aborted) return;
    const unknown = !result || result.networkError || result.status === 0 || result.status >= 500;
    uncertain.value = unknown ? JSON.stringify(command) : undefined;
    if (!result || result.error) {
      const reason = result?.data as { error?: string; fields?: string | Record<string, string> } | undefined;
      const messages =
        typeof reason?.fields === "string" ? reason.fields : Object.values(reason?.fields ?? {}).join(" ");
      const history = cableHistoryMessage(reason);
      const conflict = result?.status === 409 && /revision|concurrent|changed/i.test(reason?.error ?? "");
      const failure = unknown
        ? t("detail_tabs.unknown_save")
        : history
          ? t(history)
          : conflict
            ? t("detail_tabs.review")
            : messages || withReason(t("items.toast.failed_save"), reason);
      saveError.value = withKept(failure);
      return;
    }
    unsaved.settled();
    toast.success(t("items.toast.item_saved"));
    await navigateTo(
      payload.entityTypeId && item.value.entityType?.isLocation
        ? "/location/" + id
        : setupCable
          ? "/item/" + id + "?tab=specifications"
          : setupVehicle
            ? "/item/" + id
            : destination()
    );
  }

  function saveItem() {
    if (saving.value || readOnly.value || uploader.busy.value || creatingTag.value || cableForm.value?.loading) return;
    const id = item.value?.id;
    if (!id) return;
    const target = pageContext.capture(id);
    if (!target.current()) return;
    // Queue synchronously, before leaving Edit can enqueue a detail reload.
    return serially(() => putItem(target));
  }

  async function putItem(target: ReturnType<typeof pageContext.capture>) {
    const id = target.id;
    if (!target.sameScope() || item.value?.id !== id) return;
    if (!location.value?.id && !parent.value?.id && (nullableItem.value?.parent || nullableItem.value?.location)) {
      toast.error(t("items.toast.failed_save_no_location"));
      return;
    }
    const invalid = invalidNumberField(item.value.fields);
    if (invalid) {
      toast.error(t("items.toast.whole_number", { name: invalid.name }));
      void reveal("custom-fields");
      return;
    }
    const barcode = fieldsToSave();
    if (!barcode) {
      // The barcode shows above; a second field for it only among the custom fields.
      void reveal(hasAddedDuplicate(item.value.fields, savedBarcode) ? "custom-fields" : "edit-barcode");
      return;
    }

    saving.value = true;
    const isConvertingToLocation = item.value.entityType?.isLocation;
    if (isConvertingToLocation) {
      if (!target.current()) {
        saving.value = false;
        return;
      }
      const { isCanceled } = await confirm.open({
        title: t("confirm.change_entity_type"),
        message: t("items.edit.change_entity_type_confirm"),
        tone: "destructive",
      });
      if (isCanceled || !target.current()) {
        saving.value = false;
        return;
      }
    }

    const stored = draft.value?.item;
    const purchase = priceToSave(item.value.purchasePrice, {
      price: stored?.purchasePrice,
      known: stored?.purchasePriceKnown,
    });
    const sale = priceToSave(item.value.soldPrice, { price: stored?.soldPrice, known: stored?.soldPriceKnown });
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
      purchasePrice: purchase.price,
      setPurchasePriceKnown: purchase.known,
      estimatedMarketValue,
      soldPrice: sale.price,
      setSoldPriceKnown: sale.known,
      // Date-only fields stay as YYYY-MM-DD strings — see types.Date on the
      // backend. The form/picker hold strings; sending the spread above is
      // sufficient.
      syncChildEntityLocations: item.value.syncChildEntityLocations,
      entityTypeId: item.value.entityType!.id,
    };

    payload.fields = barcode.fields;
    payload.productBarcode = barcode.productBarcode;
    try {
      await saveAdaptive(payload);
    } finally {
      saving.value = false;
    }
  }

  const typeFieldId = useId();
  const fieldGrid = "grid gap-x-6 gap-y-5 px-4 py-5 sm:px-6 md:grid-cols-2";
  const serialHidden = computed(() => !!draft.value?.vehicle && !serialVisible.value);
  // What the item is called and how many there are come first, then where it belongs.
  const mainFields = computed(() => {
    const fields = itemFormFields.main.filter(
      field => !(field.ref === "quantity" && props.adaptiveContext.identityLocked)
    );
    const isHead = (field: ItemFormField) => field.ref === "name" || field.ref === "quantity";
    return { head: fields.filter(isHead), rest: fields.filter(field => !isHead(field)) };
  });

  const canNotifyWarrantyExpiration = computed(
    () => !!item.value && !item.value.lifetimeWarranty && !!item.value.warrantyExpires
  );

  // Garage records when and how a vehicle left, so those facts have one editor.
  // The buyer and sale notes always belong to the item.
  const saleInGarage = computed(() => {
    if (!draft.value?.vehicle) return false;
    return props.adaptiveContext.garage.canWrite || !!draft.value.item.dispositionRecorded;
  });
  const saleRecorded = computed(
    () => !!draft.value && (validDate(draft.value.item.soldDate) || !!draft.value.item.dispositionRecorded)
  );
  const disposal = computed(() => props.adaptiveContext.garage.disposition);

  const sections = computed(() => {
    const has = (fields: ItemFormField[]) =>
      fields.some(field => {
        const value = item.value?.[field.ref];
        if (field.type === "date") return validDate(value as string);
        if (field.type === "number") return value != null && (value as unknown) !== "";
        return typeof value === "string" ? !!value.trim() : !!value;
      });
    const { purchase, warranty, sale } = itemFormFields;
    return [
      {
        id: "purchase",
        title: "items.purchase_details",
        fields: purchase as ItemFormField[],
        filled: has(purchase),
      },
      {
        id: "market-value",
        title: "items.estimated_market_value_details",
        fields: itemFormFields["market-value"] as ItemFormField[],
        filled: has(itemFormFields["market-value"]),
      },
      {
        id: "warranty",
        title: "items.warranty",
        fields: (warranty as ItemFormField[]).filter(
          field => field.ref !== "notifyWarrantyExpiration" || canNotifyWarrantyExpiration.value
        ),
        filled: has(warranty.filter(field => field.ref !== "notifyWarrantyExpiration")),
      },
      {
        id: "sale",
        title: "items.sold_details",
        fields: (sale as ItemFormField[]).filter(field => {
          if (!saleInGarage.value) return true;
          if (field.ref === "soldDate") return false;
          // A price without a sale has no place in Garage yet.
          return field.ref !== "soldPrice" || (!saleRecorded.value && storedSalePrice.value);
        }),
        filled: has(sale) || saleRecorded.value,
      },
    ] satisfies { id: ItemFormSection; title: string; fields: ItemFormField[]; filled: boolean }[];
  });
  const storedSalePrice = computed(
    () => !!draft.value && (!!draft.value.item.soldPrice || draft.value.item.soldPriceKnown)
  );

  // Closed sections still name themselves; the preference opens them all.
  const openSections = reactive<Record<ItemFormSection, boolean>>({
    "custom-fields": false,
    purchase: false,
    "market-value": false,
    warranty: false,
    sale: false,
  });
  const sectionIds = Object.keys(openSections) as ItemFormSection[];
  const allOpen = computed(() => sectionIds.every(id => openSections[id]));
  function setAllOpen(open: boolean) {
    for (const id of sectionIds) openSections[id] = open;
  }
  watch(
    () => preferences.value.editorAdvancedView,
    open => {
      if (open) setAllOpen(true);
    },
    { immediate: true }
  );
  function toggleAll() {
    const open = !allOpen.value;
    preferences.value.editorAdvancedView = open;
    setAllOpen(open);
  }

  /** Shows a section or a field a link or a failed save points at, and focuses its input. */
  async function reveal(id: string) {
    const section = sectionForHash("#" + id);
    if (section) openSections[section] = true;
    await nextTick();
    const element = document.getElementById(id);
    if (!element) return;
    element.scrollIntoView({ block: section === id || id.startsWith("attachment-") ? "start" : "center" });
    if (id.startsWith("attachment-")) return;
    const inputs = "input:not([type=hidden]), textarea, select, [contenteditable=true], [role=combobox], [role=switch]";
    (element.querySelector<HTMLElement>(inputs) ?? element.querySelector<HTMLElement>("button"))?.focus({
      preventScroll: true,
    });
  }
  const form = useTemplateRef("form");
  watch(
    [() => route.hash, form],
    ([hash, mounted]) => {
      if (hash && mounted) void reveal(hash.slice(1));
    },
    { flush: "post" }
  );
  const creatingTag = ref(false);

  // - Attachments
  const attachmentCategory = ref<string>(AUTOMATIC_CATEGORY);
  async function pastePhotos(files: File[]) {
    await uploadFiles(files);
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

    if (dt.files && dt.files.length > 0) {
      await uploadFiles(Array.from(dt.files));
      return;
    }

    const droppedURL = getDroppedURL(event);
    if (!droppedURL) return;

    if (!isValidHttpURL(droppedURL)) {
      toast.error(t("items.toast.failed_upload_attachment"));
      return;
    }

    const title = fallbackLinkTitle(droppedURL);
    const { type, customCategoryId } = linkCategory(attachmentCategory.value);
    const { data, error } = await api.items.attachments.addExternalLink(
      itemId.value,
      "link",
      droppedURL,
      title,
      type,
      customCategoryId ? { customCategoryId } : undefined
    );

    if (error) {
      toast.error(t("items.toast.failed_upload_attachment"));
      return;
    }

    toast.success(t("items.toast.attachment_uploaded"));
    if (item.value?.id === data.id) item.value.attachments = uploader.withoutRemoved(data.attachments);
  }

  async function uploadFiles(files: File[]) {
    const { type, customCategoryId } = uploadCategory(attachmentCategory.value);
    await uploader.upload(files, type, { form: formToken, customCategoryId });
  }

  const confirm = useConfirm();

  async function deleteAttachment(attachmentId: string) {
    const id = item.value?.id;
    if (!id || !item.value.attachments.some(a => a.id === attachmentId)) return;
    const target = pageContext.capture(id);
    if (!target.current()) return;
    const confirmed = await confirm.open({
      title: t("confirm.delete_attachment"),
      message: t("items.delete_attachment_confirm"),
      tone: "destructive",
    });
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
    get: () => item.value?.productBarcode ?? "",
    set: value => (item.value.productBarcode = value),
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
      clientRef: newUUID(),
      name: t("components.template.form.field_name"),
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
    await saveItem();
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

  function syncChildEntityLocations(value: boolean) {
    const target = pageContext.capture(itemId.value);
    if (!target.current() || item.value?.id !== target.id) return;
    item.value.syncChildEntityLocations = value;
  }

  onMounted(() => {
    window.addEventListener("keydown", keyboardSave);
  });

  onUnmounted(() => {
    window.removeEventListener("keydown", keyboardSave);
  });
</script>

<template>
  <DetailStatus
    v-if="!item || draftError"
    record="item"
    :state="draftError ? draftFailure : 'loading'"
    @retry="refresh()"
  />
  <div v-else-if="item" class="pb-8">
    <ItemAttachmentMetadataEditor
      :entity-id="itemId"
      :attachment="editingAttachment"
      @updated="item.attachments = uploader.withoutRemoved($event)"
    />

    <section class="relative" :aria-label="t('items.edit_details')">
      <div
        class="sticky z-10 my-4 flex items-center justify-between gap-2"
        :class="{
          'top-[calc(var(--header-height-mobile)+0.25rem)] sm:top-[calc(var(--header-height)+0.25rem)]':
            !preferences.displayLegacyHeader,
          'top-1': preferences.displayLegacyHeader,
        }"
      >
        <Button size="sm" variant="outline" @click="toggleAll">{{
          t(allOpen ? "items.close_sections" : "items.open_sections")
        }}</Button>
        <span class="grow" />
        <Button size="sm" variant="outline" :disabled="saving" @click="navigateTo(destination())">{{
          t("global.cancel")
        }}</Button>
        <Button
          v-write-guard
          size="sm"
          :disabled="saving || readOnly || uploader.busy.value || creatingTag || cableForm?.loading"
          @click="saveItem()"
        >
          <MdiLoading v-if="saving" class="animate-spin" />
          <MdiContentSaveOutline v-else />
          {{ $t(uncertain ? "detail_tabs.retry_original" : "global.save") }}
        </Button>
      </div>
      <p v-if="saveError" ref="errorNotice" tabindex="-1" role="alert" class="mb-3 text-destructive">{{ saveError }}</p>
      <Button v-if="uncertain" :disabled="saving || readOnly" variant="outline" @click="checkSavedVersion">{{
        t("detail_tabs.check_version")
      }}</Button>
      <p v-if="readOnly" role="status">{{ t("garage.offline") }}</p>
      <div v-if="!requestPending" ref="form" class="space-y-6" :inert="readOnly || saving || !!uncertain">
        <CablePanel v-if="editingCable && item && draft" ref="cableForm" embedded :current="draft.cable" :item="item" />
        <ProfileForm
          v-if="editingVehicle && definitions"
          ref="profileForm"
          :detail="editingVehicle"
          :definitions="definitions"
          embedded
          :disabled="saving"
        />
        <BaseCard class="overflow-visible">
          <template #title> {{ $t("items.edit_details") }} </template>
          <div :class="fieldGrid" class="border-t">
            <ItemEditField
              v-for="field in mainFields.head"
              :key="field.ref"
              v-model="item[field.ref]"
              :field="field"
              :class="{ 'md:col-span-2': mainFields.head.length === 1 }"
            />
            <div id="edit-location" class="flex min-w-0 scroll-mt-32 flex-col gap-1">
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
              :no-results-text="$t('components.entity.create_modal.item_selector_no_results_text')"
              :exclude-items="[item]"
              :is-loading="isLoading"
              :search-outcome="searchOutcome"
              :trigger-search="triggerSearch"
              @update:model-value="maybeSyncWithParentLocation()"
            />
            <div class="flex items-center gap-2 px-1 md:col-span-2">
              <Switch
                id="sync-child-locations"
                v-write-guard
                :model-value="item.syncChildEntityLocations"
                @update:model-value="syncChildEntityLocations"
              />
              <Label for="sync-child-locations">{{ $t("items.sync_child_locations") }}</Label>
            </div>
            <div class="flex min-w-0 flex-col gap-2 md:col-span-2">
              <TagSelector v-model="item.tagIds" :tags="tags" @creating="creatingTag = $event" />
              <TagSuggestions
                v-if="!item.entityType?.isLocation"
                v-model="item.tagIds"
                :item="item"
                :item-id="item.id"
                :attachments="item.attachments"
              />
            </div>
            <div v-if="!adaptiveContext?.identityLocked" class="flex min-w-0 flex-col gap-1.5">
              <Label :for="typeFieldId" class="px-1">{{ $t("global.entity_type") }}</Label>
              <EntitySelector
                :id="typeFieldId"
                :entity-types="entityTypeStore.allTypes"
                :selected-entity-type="item.entityType?.id"
                @entity-type-changed="id => (item.entityType = entityTypeStore.findById(id))"
              />
            </div>
            <div
              id="edit-barcode"
              class="flex min-w-0 scroll-mt-32 flex-col gap-2 sm:flex-row sm:items-end"
              :class="{ 'md:col-span-2': adaptiveContext?.identityLocked }"
            >
              <FormTextField
                v-model="productBarcode"
                inputmode="numeric"
                :label="$t('components.item.product_lookup.product_barcode')"
              />
              <Button v-write-guard type="button" variant="outline" class="sm:h-10" @click="lookupBarcode">
                <MdiBarcodeScan class="size-5" aria-hidden="true" />
                {{ $t("items.edit.lookup_barcode") }}
              </Button>
            </div>
            <template v-for="field in mainFields.rest" :key="field.ref">
              <!-- The list of a vehicle's details leaves its serial number out until it is asked for. -->
              <div
                v-if="field.ref === 'serialNumber' && serialHidden"
                id="edit-serialNumber"
                class="flex min-w-0 scroll-mt-32 flex-col items-start gap-1.5"
              >
                <span class="px-1 text-sm font-medium leading-none">{{ $t(field.label) }}</span>
                <Button variant="outline" class="h-10" @click="showSerial">{{ t("detail_tabs.edit_serial") }}</Button>
              </div>
              <ItemEditField v-else v-model="item[field.ref]" :field="field" />
            </template>
          </div>
        </BaseCard>

        <ItemEditSection
          v-model:open="openSections['custom-fields']"
          section="custom-fields"
          :title="$t('items.custom_fields')"
          :filled="item.fields.length > 0"
        >
          <div class="space-y-4 divide-y px-5">
            <div
              v-for="(field, idx) in item.fields"
              :key="field.clientRef || field.id || `field-${idx}`"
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

        <ItemEditSection
          v-for="section in sections"
          :key="section.id"
          v-model:open="openSections[section.id]"
          :section="section.id"
          :title="$t(section.title)"
          :filled="section.filled"
        >
          <div v-if="section.fields.length" :class="fieldGrid">
            <ItemEditField v-for="field in section.fields" :key="field.ref" v-model="item[field.ref]" :field="field" />
          </div>
          <div
            v-if="section.id === 'warranty' && adaptiveContext.garage.canWrite && item.quantity === 1"
            class="border-t px-4 py-3 text-sm sm:px-6"
          >
            {{ $t("items.edit.warranty_renewed") }}
            <NuxtLink class="underline underline-offset-4" :to="`/item/${itemId}?tab=ownership#garage-ownership`">{{
              $t("items.edit.warranty_renew_link")
            }}</NuxtLink>
          </div>
          <div
            v-if="section.id === 'sale' && saleInGarage"
            class="space-y-2 border-t px-4 py-3 text-sm sm:px-6"
            data-testid="garage-sale"
          >
            <template v-if="saleRecorded">
              <p v-if="disposal" class="font-medium">
                {{ $t(`ownership.disposition.kinds.${disposal.kind}`) }} ·
                <DateTime
                  v-if="disposal.precision === 'day'"
                  :date="disposal.date"
                  datetime-type="date"
                  format="human"
                />
                <template v-else>{{ fmtDate(disposal.date) || $t("ownership.disposition.dates.unknown") }}</template>
                <template v-if="storedSalePrice"> · <Currency :amount="draft!.item.soldPrice" /></template>
              </p>
              <p v-if="!adaptiveContext.garage.canWrite">{{ $t("items.edit.sale_locked") }}</p>
            </template>
            <NuxtLink
              v-if="adaptiveContext.garage.canWrite"
              class="inline-flex min-h-10 items-center underline underline-offset-4"
              :to="`/item/${itemId}?tab=ownership&section=costs`"
              >{{ $t(saleRecorded ? "items.edit.sale_change" : "items.edit.sale_record") }}</NuxtLink
            >
          </div>
        </ItemEditSection>
      </div>
    </section>

    <section
      v-if="!requestPending"
      class="mt-10 border-t-4 pt-6"
      aria-labelledby="edit-attachments"
      :inert="readOnly || saving || !!uncertain"
    >
      <h2 id="edit-attachments" class="text-xl font-semibold">{{ $t("items.attachments") }}</h2>
      <p class="mb-3 text-sm text-muted-foreground">{{ $t("items.edit.attachments_saved") }}</p>
      <Card class="overflow-visible shadow-xl" @dragover.prevent @drop.prevent="handleAttachmentCardDrop">
        <div class="p-4">
          <div class="flex flex-col items-center gap-2">
            <ItemAttachmentUploadControls v-model="attachmentCategory" dropzone :form="formToken" />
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
    </section>
  </div>
</template>
