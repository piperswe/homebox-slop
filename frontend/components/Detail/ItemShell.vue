<script setup lang="ts">
  import { itemPath, resolveItemLink, itemTabs, type DetailFeatures, type ItemTab } from "~/lib/item-detail";
  import { createReusableTemplate } from "@vueuse/core";
  import DetailStatus from "./Status.vue";
  import VehicleOverview from "./VehicleOverview.vue";
  import DetailHistory from "./History.vue";
  import { AiDescriptionBlock } from "~/lib/ai-description";
  import { TabsContent, TabsRoot } from "reka-ui";
  import DetailTabList from "~/components/Detail/TabList.vue";
  import type { DetailTab } from "~/composables/use-detail-tabs";
  import { hasGarageDeletionHistory } from "~/lib/garage";
  import { itemMeterRevision } from "~/lib/garage-usage";
  import { customFieldDetail } from "~/lib/custom-fields";
  import CableFacts from "./CableFacts.vue";
  import { emptyQuery } from "~/lib/cable-search";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import type { AnyDetail, Details } from "~~/components/global/DetailsSection/types";
  import { filterZeroValues } from "~~/components/global/DetailsSection/types";
  import { itemWrites } from "~~/lib/serial-queue";
  import { truncateUtf8, getContrastTextColor } from "~/lib/utils";
  import type {
    EntityOut,
    EntitySummary,
    EntityTemplateCreate,
    ItemDetailContext,
  } from "~~/lib/api/types/data-contracts";
  import MdiPackageVariant from "~icons/mdi/package-variant";
  import MdiPlus from "~icons/mdi/plus";
  import MdiMinus from "~icons/mdi/minus";
  import MdiArchive from "~icons/mdi/archive";
  import MdiArchiveArrowUp from "~icons/mdi/archive-arrow-up";
  import MdiDelete from "~icons/mdi/delete";
  import MdiPlusBoxMultipleOutline from "~icons/mdi/plus-box-multiple-outline";
  import MdiContentSaveEdit from "~icons/mdi/content-save-edit";
  import MdiDotsVertical from "~icons/mdi/dots-vertical";
  import MdiMapMarkerOutline from "~icons/mdi/map-marker-outline";
  import MdiCrosshairsGps from "~icons/mdi/crosshairs-gps";
  import { Separator } from "@/components/ui/separator";
  import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
  } from "@/components/ui/dropdown-menu";
  import {
    Breadcrumb,
    BreadcrumbItem,
    BreadcrumbLink,
    BreadcrumbList,
    BreadcrumbSeparator,
  } from "@/components/ui/breadcrumb";
  import { Button } from "@/components/ui/button";
  import { Badge } from "@/components/ui/badge";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { Label } from "@/components/ui/label";
  import { Switch } from "@/components/ui/switch";
  import { Card } from "@/components/ui/card";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import BaseContainer from "@/components/Base/Container.vue";
  import ItemImageDialog from "~/components/Item/ImageDialog.vue";
  import ItemDocumentDialog from "~/components/Item/DocumentDialog.vue";
  import ItemVideoDialog from "~/components/Item/VideoDialog.vue";
  import ItemVideoUploadDialog from "~/components/Item/VideoUploadDialog.vue";
  import { initialAttachmentFormat, isGalleryPhoto } from "~/lib/attachments/preview-formats";
  import { withAdded } from "~/lib/attachments/upload";
  import ItemDuplicateSettings from "~/components/Item/DuplicateSettings.vue";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import TagChip from "~/components/Tag/Chip.vue";
  import Currency from "~/components/global/Currency.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import PageQRCode from "~/components/global/PageQRCode.vue";
  import LabelTemplatePrintButton from "~/components/LabelTemplate/PrintButton.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import CopyText from "@/components/global/CopyText.vue";
  import DetailsSection from "~/components/global/DetailsSection/DetailsSection.vue";
  import { attachmentFilename } from "~/lib/attachments/organization";
  import { groupAttachments } from "~/lib/attachments/groups";
  import ItemAttachmentsList from "~/components/Item/AttachmentsList.vue";
  import { getIconComponent } from "~/lib/icons";

  const { t } = useI18n();
  const garageNavigation = useGarageNavigation();
  const confirmGarageResume = useConfirmGarageResume();

  const { openDialog, closeDialog } = useDialog();

  const [DefineFinancialDetails, FinancialDetails] = createReusableTemplate();
  const ItemAttachmentFilters = defineAsyncComponent(() => import("~/components/Item/AttachmentFilters.vue"));
  const CableTests = defineAsyncComponent(() => import("~/components/Item/CableTests.vue"));
  const CableBatchForm = defineAsyncComponent(() => import("~/components/Item/CableBatchForm.vue"));
  const CableFinder = defineAsyncComponent(() => import("~/components/Item/CableFinder.vue"));
  const CablePorts = defineAsyncComponent(() => import("~/components/Item/CablePorts.vue"));
  const WireStock = defineAsyncComponent(() => import("~/components/Item/WireStock.vue"));
  const CablePanel = defineAsyncComponent(() => import("~/components/Item/CablePanel.vue"));
  const MeterPanel = defineAsyncComponent(() => import("~/components/Garage/MeterPanel.vue"));
  const PartsPanel = defineAsyncComponent(() => import("~/components/Garage/PartsPanel.vue"));
  const WheelsPanel = defineAsyncComponent(() => import("~/components/Garage/WheelsPanel.vue"));
  const OwnershipPanel = defineAsyncComponent(() => import("~/components/Garage/OwnershipPanel.vue"));
  const ItemAttachmentUploadControls = defineAsyncComponent(
    () => import("~/components/Item/AttachmentUploadControls.vue")
  );
  const ItemViewSelectable = defineAsyncComponent(() => import("~/components/Item/View/Selectable.vue"));
  const FileUses = defineAsyncComponent(() => import("./FileUses.vue"));
  const VehiclePanels = defineAsyncComponent(() => import("./VehiclePanels.vue"));
  const snapshot = ref(false);
  let denied = false;
  const cachedGroup = useCachedGroupScope();
  const { tenant, session, readOnly } = useGarageContext();
  const groupAtMount = tenant.value;
  const sessionAtMount = session.value;
  const router = useRouter();
  const context = shallowRef<ItemDetailContext>();
  const converted = ref<{ id: string; name: string }[]>([]);
  async function showConverted(rows: { id: string; name: string }[]) {
    converted.value = rows;
    await reload();
    if (cablePage.value) await selectTab("specifications");
  }
  const cablePage = computed(() => context.value?.profile === "cable");
  const { data: cableData, failed: cableFailed, settled: cableSettled } = useCableDetail(context);
  const cableBlocked = computed(() => readOnly.value || cableFailed.value || failed.value);
  const spool = computed(() => context.value?.cableKind === "bulk_wire_spool");
  const stockGeneration = ref(0);
  async function stockChanged() {
    await reload();
    await cableSettled();
    if (!cableFailed.value && !failed.value) stockGeneration.value++;
  }
  function testChanged(revision: number) {
    if (cableData.value) cableData.value = { ...cableData.value, detail: { ...cableData.value.detail, revision } };
    void reload();
  }
  const cableQuery = reactive(emptyQuery());
  const vehicle = computed(() => (context.value?.profile === "vehicle" ? context.value.garage : undefined));
  const failed = ref(false);
  const missingNetwork = ref(false);
  const detailReadTimeout = 5_000;
  const snapshotReadTimeout = 8_000;
  const scope = new AbortController();
  onScopeDispose(() => scope.abort());
  const route = useRoute();
  const api = useUserApi();

  const itemId = computed<string>(() => route.params.id as string);
  const pageContext = useItemDetailContext(itemId);
  const { scopeCurrent } = pageContext;
  const meterRevision = ref(0);
  provide(itemMeterRevision, readonly(meterRevision));
  function meterChanged(changedItem: string) {
    if (scopeCurrent.value && changedItem === itemId.value) meterRevision.value++;
  }
  const preferences = useViewPreferences();

  const temporaryDuplicateSettings = ref<DuplicateSettings>({
    copyMaintenance: preferences.value.duplicateSettings.copyMaintenance,
    copyAttachments: preferences.value.duplicateSettings.copyAttachments,
    copyCustomFields: preferences.value.duplicateSettings.copyCustomFields,
    copyPrefixOverride: preferences.value.duplicateSettings.copyPrefixOverride,
  });

  // By route record: the URL may carry a trailing slash, query or fragment.
  const hasNested = computed<boolean>(() => route.matched.length > 1);

  // Created here, in the page that stays mounted across the item's tabs, and
  // before the first fetch, which reads it.
  const uploader = useAttachmentUploader(itemId);

  /**
   * Makes a request answering with the item, keeping any file stored while it
   * was pending: the answer may have been written before that file was.
   */
  async function keepingUploads<R extends { error: boolean; data: EntityOut }>(request: () => Promise<R>): Promise<R> {
    const seq = uploader.stored.value?.seq ?? 0;
    const response = await request();
    if (!response.error && response.data) {
      const missed = uploader.storedSince(seq, response.data.id);
      response.data = {
        ...response.data,
        attachments: uploader.withoutRemoved(withAdded(response.data.attachments, missed)),
      };
    }
    return response;
  }

  const unavailable = useUnavailableOffline(() => reload());
  // Workbox can wait beyond its network timeout when an entry is not cached.
  async function boundedRead<T>(request: (signal: AbortSignal) => Promise<T>, ms: number): Promise<T | null> {
    const timeout = AbortSignal.timeout(ms);
    try {
      const response = await request(AbortSignal.any([scope.signal, timeout]));
      return timeout.aborted ? null : response;
    } catch (error) {
      if (timeout.aborted) return null;
      throw error;
    }
  }
  async function readItem(id: string) {
    const group = tenant.value;
    if (!group) throw new Error("Missing collection");
    const target = pageContext.capture(id);
    const current = () => target.current() && !scope.signal.aborted;
    missingNetwork.value = false;
    const response =
      readOnly.value && !context.value
        ? null
        : await boundedRead(signal => api.items.detailContext(id, group, signal), detailReadTimeout);
    if (!current()) throw new DOMException("Item scope ended", "AbortError");
    const networkError = !response || response.networkError;
    if (!context.value && networkError && !denied) {
      const cached = cachedGroup.value;
      if (readOnly.value || (cached?.tenant === group && cached.session === session.value)) {
        const saved = await boundedRead(signal => api.items.inventorySnapshot(id, group, signal), snapshotReadTimeout);
        if (!current()) throw new DOMException("Item scope ended", "AbortError");
        if (saved && !saved.error && saved.data.id === id) {
          snapshot.value = true;
          failed.value = false;
          // A pre-upgrade worker may have stored a full entity under this key.
          return { ...saved, data: { ...saved.data, serialNumber: "" } };
        }
        if (saved && [401, 403, 404].includes(saved.status)) denied = true;
      }
    }
    if (!response || response.error || response.data.garage?.groupId !== group || response.data.item?.id !== id) {
      failed.value = true;
      missingNetwork.value = networkError && !denied;
      snapshot.value = false;
      if (response && [401, 403, 404].includes(response.status)) {
        denied = true;
        context.value = undefined;
      }
      if (!context.value && missingNetwork.value) unavailable({ networkError });
      throw new Error(t("items.toast.failed_load_item"));
    }
    snapshot.value = false;
    denied = false;
    context.value = response.data;
    // Prime only the redacted inventory URL under the ordinary scoped key.
    if (navigator.serviceWorker?.controller)
      void api.items.inventorySnapshot(id, group, scope.signal).catch(() => undefined);
    failed.value = false;
    return { ...response, data: { ...response.data.item, serialNumber: response.data.item.serialNumber ?? "" } };
  }

  const key = ["detail", tenant.value, itemId.value, useId()].join("/");
  const {
    data: item,
    refresh,
    error: loadError,
  } = useAsyncData(
    key,
    async () => {
      const target = pageContext.capture(itemId.value);
      if (!target.current()) return;
      const result = await keepingUploads(() => readItem(target.id));
      if (!target.current()) return;
      const { data, error } = result;
      if (error || data?.id !== target.id) {
        toast.error(t("items.toast.failed_load_item"));
        navigateTo("/home");
        return;
      }
      return data;
    },
    { immediate: false }
  );
  // Changes and reloads each replace the whole item, so they must not overlap.
  function reload(): Promise<void> {
    if (item.value && context.value) return reloadItemDetail().catch(() => undefined);
    const target = pageContext.capture(itemId.value);
    return itemWrites.run(async () => {
      // A disposed shell must not recreate its shared async-data entry.
      if (target.current()) await refresh();
    });
  }
  // A bulk operation may still be writing when the user opens a result.
  // Let them navigate immediately. The editor waits for itemWrites.idle()
  // before reading the authoritative draft, and mutations remain serialized.
  // The layout has resolved the tenant before this shell
  // exists. Start the read during setup, before mounting unrelated panels.
  {
    const reconcile = itemWrites.busy;
    const initial = refresh();
    // Reserve our place before another click can enqueue an absolute PATCH.
    if (reconcile)
      void itemWrites.run(async () => {
        await initial;
        if (!scope.signal.aborted) await refresh();
      });
  }
  onScopeDispose(
    onVerifiedReachability(() => {
      if (scopeCurrent.value && snapshot.value) void reload();
    })
  );
  watch([readOnly, cachedGroup], ([offline, cached]) => {
    if (scopeCurrent.value && !context.value && missingNetwork.value && (offline || cached)) void reload();
  });
  watch(scopeCurrent, current => {
    if (!current) {
      item.value = undefined;
      context.value = undefined;
    }
  });

  // By route record: the URL may carry a trailing slash or a query.
  const isEditing = computed(() => route.matched.some(record => record.path.endsWith("/edit")));
  watch(isEditing, (editing, wasEditing) => {
    if (wasEditing && !editing) {
      reload();
    }
  });
  // queued like the other reloads, so it cannot undo a change that is being saved
  function reloadItemDetail() {
    const target = pageContext.capture(itemId.value);
    return itemWrites.run(async () => {
      if (!target.current()) return;
      const response = await keepingUploads(() => readItem(target.id)).catch(error => {
        if (target.current()) throw error;
      });
      if (!target.current() || !response) return;
      const data = unwrap(response);
      if (data?.id === target.id) {
        // Upload and removal changes are already reconciled by keepingUploads;
        // a different item object alone is not evidence of a stale response.
        item.value = data;
      }
    });
  }
  onPageRefresh(reloadItemDetail);

  watch(uploader.stored, upload => {
    if (scopeCurrent.value && upload && item.value?.id === upload.itemId) {
      item.value = {
        ...item.value,
        attachments: uploader.withoutRemoved(withAdded(item.value.attachments, [upload.attachment])),
      };
    }
  });

  watch(uploader.removed, () => {
    if (!scopeCurrent.value || !item.value) return;
    const attachments = uploader.withoutRemoved(item.value.attachments);
    if (attachments.length !== item.value.attachments.length) item.value = { ...item.value, attachments };
  });

  watch(uploader.finished, batch => {
    if (scopeCurrent.value && batch?.needsRefresh && batch.itemId === itemId.value && !isEditing.value) {
      void reloadItemDetail().catch(() => toast.error(t("items.toast.failed_load_item")));
    }
  });

  // A change can wait its turn until after the page is left, which clears `item`, so it carries its
  // target and only shows the result if that is still listed here.
  function adjustQuantity(amount: number) {
    const id = item.value?.id;
    if (id) {
      return itemWrites.run(() => patchQuantity(id, amount));
    }
  }

  async function patchQuantity(id: string, amount: number) {
    if (!pageContext.sameScope()) return;
    let current = item.value?.id === id ? item.value : undefined;
    if (!current) {
      const resp = await (
        groupAtMount
          ? api.items.detailContext(id, groupAtMount).then(response => ({ ...response, data: response.data?.item }))
          : api.items.get(id)
      ).catch(() => null);
      if (!resp || resp.error) {
        toast.error(t("items.toast.failed_adjust_quantity"));
        return;
      }
      current = { ...resp.data, serialNumber: resp.data.serialNumber ?? "" };
    }

    if (tenant.value !== groupAtMount || session.value !== sessionAtMount) return;
    const newQuantity = current.quantity + amount;
    if (newQuantity < 0) {
      toast.error(t("items.toast.quantity_cannot_negative"));
      return;
    }

    // A dropped connection rejects rather than returning an error.
    if (!pageContext.sameScope()) return;
    const resp = await keepingUploads(() =>
      api.items.patch(id, { id, quantity: newQuantity }, undefined, groupAtMount ?? undefined)
    ).catch(() => null);

    if (!resp || resp.error) {
      toast.error(t("items.toast.failed_adjust_quantity"));
      return;
    }

    if (pageContext.sameScope() && resp.data?.id === id && item.value?.id === id) {
      await acceptPatch(id, resp.data);
    }
  }

  async function acceptPatch(id: string, data: EntityOut) {
    if (scope.signal.aborted || item.value?.id !== id) return;
    item.value = data;
    const refreshed = await keepingUploads(() => readItem(id)).catch(() => null);
    if (refreshed && !refreshed.error && !scope.signal.aborted && item.value?.id === id) item.value = refreshed.data;
  }
  const archiving = ref(false);
  // The edit form saves its own copy of the item, which would undo a change made behind its back.
  const canArchive = computed(() => !isEditing.value);

  async function setArchived(archived: boolean) {
    const id = item.value?.id;
    if (!id || archiving.value) {
      return;
    }

    archiving.value = true;
    try {
      await itemWrites.run(() => patchArchived(id, archived));
    } finally {
      archiving.value = false;
    }
  }

  async function patchArchived(id: string, archived: boolean) {
    if (!pageContext.sameScope()) return;
    // A dropped connection rejects rather than returning an error.
    const patch = (confirmed = false) =>
      keepingUploads(() =>
        api.items.patch(id, { id, archived, confirmGarageResume: confirmed }, undefined, groupAtMount ?? undefined)
      ).catch(() => null);
    let resp = await patch();
    if (!archived && pageContext.sameScope() && (await confirmGarageResume(id, resp)) && pageContext.sameScope())
      resp = await patch(true);
    if (!resp || resp.error) {
      toast.error(t(archived ? "items.toast.failed_archive_item" : "items.toast.failed_restore_item"));
      return;
    }

    if (pageContext.sameScope() && item.value?.id === id && resp.data?.id === id) {
      await acceptPatch(id, resp.data);
    }
    toast.success(t(archived ? "items.toast.item_archived" : "items.toast.item_restored"));
  }

  type Photo = {
    filename?: string;
    originalFilename?: string | null;
    thumbnailSrc?: string;
    originalSrc: string;
    attachmentId: string;
    originalType?: string;
    title: string;
    format: ReturnType<typeof initialAttachmentFormat>;
  };

  const itemTags = computed(() => {
    return useTagStore().withAncestors(item.value?.tags || []);
  });

  const photos = computed<Photo[]>(() => {
    if (!item.value) {
      return [];
    }
    return (
      displayedAttachments.value.reduce((acc, cur) => {
        if (isGalleryPhoto(cur)) {
          const photo: Photo = {
            originalSrc: api.authURL(`/entities/${item.value!.id}/attachments/${cur.id}`),
            originalType: cur.mimeType,
            title: cur.title,
            format: initialAttachmentFormat(cur),
            attachmentId: cur.id,
            filename: attachmentFilename(cur),
            originalFilename: cur.filename ?? null,
          };
          if (cur.thumbnail) {
            photo.thumbnailSrc = api.authURL(`/entities/${item.value!.id}/attachments/${cur.thumbnail.id}`);
          } else {
            photo.thumbnailSrc = photo.format === "image" ? photo.originalSrc : undefined;
          }
          acc.push(photo);
        }
        return acc;
      }, [] as Photo[]) || []
    );
  });

  const attachmentMatches = shallowRef<Set<string> | null>(null);
  const displayedAttachments = computed(() =>
    (item.value?.attachments ?? []).filter(
      attachment => !attachmentMatches.value || attachmentMatches.value.has(attachment.id)
    )
  );
  const attachmentGroups = computed(() => groupAttachments(displayedAttachments.value));

  const assetID = computed<Details>(() => {
    if (!item.value) {
      return [];
    }

    if (item.value?.assetId === "000-000") {
      return [];
    }

    return [
      {
        name: "items.asset_id",
        text: item.value?.assetId,
      },
    ];
  });

  // The breadcrumb follows the parent chain, so when the parent is an item it
  // shows where the parent is, not necessarily where this item is (#1688).
  const hasParentItem = computed(() => !!item.value?.parent && !item.value.parent.entityType?.isLocation);
  // locationId is only set when the item has a location of its own.
  const hasOwnLocation = computed(() => hasParentItem.value && !!item.value?.locationId);

  const itemDetails = computed<Details>(() => {
    if (!item.value) {
      return [];
    }

    const ret: Details = [
      {
        name: "items.quantity",
        text: item.value?.quantity,
        slot: "quantity",
      },
      {
        name: "items.location",
        text: item.value?.location?.name || "",
        slot: "location",
      },
      {
        name: "items.serial_number",
        text: item.value?.serialNumber,
        copyable: true,
      },
      {
        name: "items.model_number",
        text: item.value?.modelNumber,
        copyable: true,
      },
      {
        name: "items.manufacturer",
        text: item.value?.manufacturer,
        copyable: true,
      },
      {
        name: "items.insured",
        text: item.value?.insured ? t("global.yes") : t("global.no"),
      },
      {
        name: "items.archived",
        text: item.value?.archived ? t("global.yes") : t("global.no"),
      },
      {
        name: "items.notes",
        type: "markdown",
        text: item.value?.notes,
      },
      ...assetID.value,
      ...(item.value.fields ?? []).map(field => {
        /**
         * Support Special URL Syntax
         */
        const url = field.type === "text" ? maybeUrl(field.textValue) : undefined;
        if (url?.isUrl) {
          return {
            id: field.id,
            type: "link",
            name: field.name,
            literalName: true,
            text: url.text,
            href: url.url,
          } as AnyDetail;
        }

        return customFieldDetail(field, t);
      }),
    ];

    if (vehicle.value) {
      const serial = ret.findIndex(row => row.name === "items.serial_number");
      if (serial >= 0) ret.splice(serial, 1);
    }
    if (!preferences.value.showEmpty) {
      return filterZeroValues(ret);
    }

    return ret;
  });

  const showAttachments = computed(() => preferences.value?.showEmpty || attachmentGroups.value.length > 0);

  const attachmentDetails = computed(() =>
    attachmentGroups.value.map(group => ({
      name: group.name || group.label,
      literalName: Boolean(group.name),
      text: "",
      slot: group.type,
    }))
  );

  const showWarranty = computed(() => {
    if (preferences.value.showEmpty) {
      return true;
    }
    return (
      item.value?.lifetimeWarranty || validDate(item.value?.warrantyExpires) || !!item.value?.warrantyDetails?.trim()
    );
  });

  const warrantyDetails = computed(() => {
    const details: Details = [
      {
        name: "items.lifetime_warranty",
        text: item.value?.lifetimeWarranty ? t("global.yes") : t("global.no"),
      },
    ];

    if (item.value?.lifetimeWarranty) {
      details.push({
        name: "items.warranty_expires",
        text: "N/A",
      });
    } else {
      details.push({
        name: "items.warranty_expires",
        text: item.value?.warrantyExpires || "",
        type: "date",
        date: true,
      });
    }

    details.push({
      name: "items.warranty_details",
      type: "markdown",
      text: item.value?.warrantyDetails || "",
    });

    if (!preferences.value.showEmpty) {
      return filterZeroValues(details);
    }

    return details;
  });

  const showPurchase = computed(() => {
    if (preferences.value.showEmpty) {
      return true;
    }
    return !!(
      item.value?.purchaseFrom?.trim() ||
      item.value?.purchasePrice ||
      item.value?.purchasePriceKnown ||
      validDate(item.value?.purchaseDate)
    );
  });

  const purchaseDetails = computed<Details>(() => {
    const v: Details = [
      {
        name: "items.purchased_from",
        text: item.value?.purchaseFrom || "",
      },
      {
        name: "items.purchase_price",
        text: String(item.value?.purchasePrice ?? 0),
        type: "currency",
        showZero: item.value?.purchasePriceKnown,
      },
      {
        name: "items.purchase_date",
        text: item.value?.purchaseDate || "",
        type: "date",
        date: true,
      },
    ];

    if (!preferences.value.showEmpty) {
      return filterZeroValues(v);
    }

    return v;
  });

  const showEstimatedMarketValue = computed(() => {
    if (preferences.value.showEmpty) {
      return true;
    }
    return (
      item.value?.estimatedMarketValue != null ||
      validDate(item.value?.estimatedMarketValueDate) ||
      !!item.value?.estimatedMarketValueJustification
    );
  });

  const estimatedMarketValueDetails = computed<Details>(() => {
    const v: Details = [
      item.value?.estimatedMarketValue != null
        ? {
            name: "items.estimated_market_value",
            text: String(item.value.estimatedMarketValue),
            type: "currency",
          }
        : {
            name: "items.estimated_market_value",
            text: "",
          },
      {
        name: "items.estimated_market_value_date",
        text: item.value?.estimatedMarketValueDate || "",
        type: "date",
        date: true,
      },
      {
        name: "items.estimated_market_value_justification",
        type: "markdown",
        text: item.value?.estimatedMarketValueJustification || "",
      },
    ];

    if (!preferences.value.showEmpty) {
      return filterZeroValues(v);
    }

    return v;
  });

  const showSold = computed(() => {
    if (preferences.value.showEmpty) {
      return true;
    }
    return !!(
      item.value?.soldTo?.trim() ||
      item.value?.soldPrice ||
      item.value?.soldPriceKnown ||
      validDate(item.value?.soldDate) ||
      item.value?.soldNotes?.trim()
    );
  });

  const soldDetails = computed<Details>(() => {
    const v: Details = [
      {
        name: "items.sold_to",
        text: item.value?.soldTo || "",
      },
      {
        name: "items.sold_price",
        text: String(item.value?.soldPrice ?? 0),
        type: "currency",
        showZero: item.value?.soldPriceKnown,
      },
      {
        name: "items.sold_at",
        text: item.value?.soldDate || "",
        type: "date",
        date: true,
      },
      {
        name: "items.sold_notes",
        type: "markdown",
        text: item.value?.soldNotes || "",
      },
    ];

    if (!preferences.value.showEmpty) {
      return filterZeroValues(v);
    }

    return v;
  });

  onViewerAttachmentDeleted(target => {
    if (!scopeCurrent.value || itemId.value !== target.itemId) return;
    uploader.remove(target.attachmentId);
  });

  function openImageDialog(img: Photo, itemId: string) {
    const kind = img.format;
    if (kind !== "external" && kind !== "image") {
      openDialog(DialogID.ItemDocument, {
        params: {
          itemId: itemId,
          attachmentId: img.attachmentId,
          title: img.title,
          filename: img.filename,
          originalFilename: img.originalFilename,
          mimeType: img.originalType,
          kind,
          thumbnailSrc: img.thumbnailSrc,
        },
      });
      return;
    }
    openDialog(DialogID.ItemImage, {
      params: {
        type: "preloaded",
        originalSrc: img.originalSrc,
        originalType: img.originalType,
        title: img.title,
        filename: img.filename,
        originalFilename: img.originalFilename,
        thumbnailSrc: img.thumbnailSrc,
        attachmentId: img.attachmentId,
        itemId,
      },
    });
  }

  const fullpath = computedAsync(async () => {
    if (!item.value) {
      return [];
    }

    const resp = await api.items.fullpath(item.value.id);
    if (resp.error) {
      toast.error(t("items.toast.failed_load_item"));
      return [];
    }

    return resp.data;
  });

  const ownLocationPath = computedAsync(async () => {
    const locationId = hasOwnLocation.value ? item.value?.location?.id : undefined;
    if (!locationId) {
      return [];
    }

    const resp = await api.items.fullpath(locationId);
    if (resp.error) {
      return [];
    }

    return resp.data;
  });

  const snapshotContents = {
    href: (child: EntitySummary) => itemPath("", child.id),
    details: () => undefined,
  };
  const itemListFailed = ref(false);
  const {
    data: items,
    pending: itemsPending,
    refresh: refreshItemList,
  } = useAsyncData(
    () => itemId.value + "_item_list",
    async () => {
      if (!itemId.value) {
        return [];
      }

      // parentIds matches by location, which drops children stored elsewhere.
      const resp = await api.items.getAll({
        parentItemIds: [itemId.value],
      });

      itemListFailed.value = Boolean(resp.error);
      if (resp.error) {
        toast.error(t("items.toast.failed_load_items"));
        return [];
      }

      return resp.data.items;
    },
    {
      watch: [itemId],
    }
  );
  onDataRefresh(
    items,
    itemsPending,
    async () => {
      const result = unwrap(await api.items.getAll({ parentItemIds: [itemId.value] }));
      itemListFailed.value = false;
      return result.items;
    },
    () => itemId.value
  );

  const cable = useTemplateRef("cable");
  const meters = useTemplateRef("meters");
  const parts = useTemplateRef("parts");
  const wheels = useTemplateRef("wheels");
  const ownership = useTemplateRef("ownership");
  const contentsItem = ref<string>();
  watch(
    [items, itemId],
    () => {
      if (items.value?.length) contentsItem.value = itemId.value;
    },
    { immediate: true }
  );

  const baseTabs = computed(() => {
    const result: DetailTab[] = [
      { id: "overview", label: "global.overview" },
      { id: "attachments", label: "items.attachments" },
    ];
    if (showPurchase.value || showEstimatedMarketValue.value || showWarranty.value || showSold.value) {
      result.push({ id: "financial", label: "detail_tabs.financial" });
    }
    if (
      (cablePage.value && spool.value) ||
      [cable.value, meters.value, parts.value, wheels.value].some(panel => panel?.panelVisible)
    ) {
      result.push({ id: "equipment", label: "detail_tabs.equipment" });
    }
    if (ownership.value?.panelVisible) result.push({ id: "ownership", label: "garage.tabs.ownership" });
    if (contentsItem.value === itemId.value) result.push({ id: "contents", label: "detail_tabs.contents" });
    return result;
  });

  const features = computed<DetailFeatures>(() => ({
    profile: context.value?.profile ?? "ordinary",
    cable: cablePage.value ? { testing: true, compatibility: !spool.value, spool: spool.value } : undefined,
    issues: !!(context.value?.canCreateIssue || context.value?.garage.hasIssueHistory),
    inventory: baseTabs.value
      .map(tab => tab.id)
      .filter((tab): tab is DetailFeatures["inventory"][number] =>
        ["financial", "equipment", "ownership", "contents"].includes(tab)
      ),
  }));
  const detailTabs = computed(() => {
    if (snapshot.value) return baseTabs.value;
    const labels: Partial<Record<ItemTab, string>> = {
      files: "detail_tabs.files",
      testing: "detail_tabs.testing",
      specifications: "detail_tabs.specifications",
      compatibility: "detail_tabs.compatibility",
      stock: "detail_tabs.stock",
      more: "detail_tabs.more",
      maintenance: "global.maintenance",
      usage: "detail_tabs.usage",
      equipment: "detail_tabs.equipment",
      history: "detail_tabs.history",
    };
    return itemTabs(features.value).map(id => ({
      id,
      label: labels[id] ?? baseTabs.value.find(tab => tab.id === id)?.label ?? "garage.tabs." + id,
    }));
  });
  const target = computed(() => {
    const link = resolveItemLink(route.fullPath, features.value);
    if (snapshot.value && (hasNested.value || !detailTabs.value.some(tab => tab.id === link.tab))) {
      return { ...link, tab: "overview" as const, unavailable: true, focus: undefined };
    }
    return link;
  });
  const selectedTab = computed(() => target.value.tab);
  const anchorTab = computed(() => target.value.focus && target.value.tab);
  const shareUrl = computed(
    () => new URL(router.resolve(itemPath(route.fullPath, itemId.value)).href, window.location.origin).href
  );
  const previousMore = ref<string>();
  watch(
    target,
    value => {
      if (value.tab === "more") previousMore.value = value.section;
    },
    { immediate: true }
  );
  const opened = ref(new Set<string>());
  const needsWorkspace = computed(() =>
    [...opened.value].some(tab =>
      vehicle.value
        ? ["service", "issues", "equipment", "usage", "ownership", "more"].includes(tab)
        : ["maintenance", "issues"].includes(tab)
    )
  );
  watch(
    [selectedTab, context, hasNested],
    ([tab, detail, nested]) => {
      if (!detail || nested) return;
      opened.value.add(tab);
    },
    { immediate: true }
  );
  function consumeRecord(kind: "visit" | "appointment", id: string) {
    const current = target.value;
    if (
      router.currentRoute.value.fullPath !== route.fullPath ||
      current.record?.kind !== kind ||
      current.record.id !== id
    )
      return;
    void router.replace(itemPath(route.fullPath, itemId.value, current));
  }
  async function selectTab(tab: string | number) {
    if (tab === selectedTab.value && target.value.unavailable) {
      await router.replace(itemPath(route.fullPath, itemId.value, { tab: target.value.tab }));
      return;
    }
    if (typeof tab !== "string" || tab === selectedTab.value || !detailTabs.value.some(entry => entry.id === tab))
      return;
    const path = route.fullPath;
    if (target.value.focus || target.value.record) {
      if (await router.replace(itemPath(path, itemId.value, target.value))) return;
    }
    await router.push(
      itemPath(path, itemId.value, { tab: tab as ItemTab, section: tab === "more" ? previousMore.value : undefined })
    );
  }
  watch([context, () => route.fullPath], ([detail, path]) => {
    if (!detail || isEditing.value || route.params.id !== itemId.value || router.currentRoute.value.fullPath !== path)
      return;
    if (hasNested.value && !vehicle.value) return;
    if (target.value.focus || target.value.unavailable) return;
    const canonical = itemPath(path, itemId.value, target.value, target.value.record);
    if (path !== canonical) void router.replace(canonical);
  });
  const nestedPanelAttrs = computed(() =>
    hasNested.value ? { role: undefined, "aria-labelledby": undefined, tabindex: undefined } : {}
  );

  watch(
    [
      () => route.hash,
      anchorTab,
      selectedTab,
      hasNested,
      () => item.value?.id,
      () => cable.value?.panelVisible,
      cableData,
      showPurchase,
      showEstimatedMarketValue,
    ],
    ([hash, targetTab, selected, nested], _, onCleanup) => {
      if (!item.value || !targetTab || (nested ? targetTab === "financial" : targetTab !== selected)) return;
      // Reka updates the native hidden attribute after the selected value changes.
      const frame = requestAnimationFrame(() => {
        const target = document.getElementById(hash.slice(1));
        if (!target || target.closest("[hidden]")) return;
        if (hash === "#cable-profile") target.focus({ preventScroll: true });
        target.scrollIntoView({ block: "start" });
      });
      onCleanup(() => cancelAnimationFrame(frame));
    },
    { flush: "post" }
  );

  async function refreshSubitems() {
    await Promise.allSettled([refreshItemList(), reloadItemDetail()]);
  }

  async function duplicateItem(settings?: DuplicateSettings) {
    if (!item.value) {
      return;
    }

    const duplicateSettings = settings
      ? {
          copyMaintenance: settings.copyMaintenance,
          copyAttachments: settings.copyAttachments,
          copyCustomFields: settings.copyCustomFields,
          copyPrefix: settings.copyPrefixOverride ?? t("items.duplicate.prefix"),
        }
      : {
          copyMaintenance: preferences.value.duplicateSettings.copyMaintenance,
          copyAttachments: preferences.value.duplicateSettings.copyAttachments,
          copyCustomFields: preferences.value.duplicateSettings.copyCustomFields,
          copyPrefix: preferences.value.duplicateSettings.copyPrefixOverride ?? t("items.duplicate.prefix"),
        };

    const { error, data } = await api.items.duplicate(itemId.value, duplicateSettings);

    if (error) {
      toast.error(t("items.toast.failed_duplicate_item"));
      return;
    }

    navigateTo(`/item/${data.id}`);
  }

  function handleDuplicateClick(event: MouseEvent) {
    if (event.shiftKey) {
      openDialog(DialogID.DuplicateTemporarySettings);
    } else {
      duplicateItem();
    }
  }

  const confirm = useConfirm();

  async function confirmClearAIDescription() {
    const answer = await confirm.open({
      title: t("items.ai_description.clear_title"),
      message: t("items.ai_description.clear_confirm"),
      tone: "destructive",
    });
    return !answer.isCanceled && !!answer.data;
  }

  async function clearAIDescription() {
    const id = item.value?.id;
    if (!id) return false;
    const target = pageContext.capture(id);
    // A dropped connection rejects rather than returning an error.
    const resp = await itemWrites.run(() => api.items.clearAIDescription(id).catch(() => null));
    if (!resp || resp.error) {
      toast.error(t("items.ai_description.clear_failed"));
      return false;
    }
    if (target.current() && item.value?.id === id) item.value.aiDescription = "";
    return true;
  }

  async function deleteItem() {
    const id = item.value?.id;
    if (!id) return;
    const target = pageContext.capture(id);
    if (!target.current()) return;
    const preview = await api.items.deletionPreview(id).catch(() => null);
    if (!target.current()) return;
    if (!preview || preview.error || !preview.data) {
      toast.error(t("items.toast.failed_delete_item"));
      return;
    }
    if (preview.data.garageDocumentOwners?.length) {
      toast.error(
        t("garage.ownership.original_in_use", {
          items: preview.data.garageDocumentOwners.map(owner => owner.name).join(", "),
        })
      );
      return;
    }
    if (preview.data.cableEvidenceInUse) {
      toast.error(t("cables.evidence_in_use"));
      return;
    }
    const cables = preview.data.cables;
    const garageHistory = hasGarageDeletionHistory(preview.data);
    // An old item link still opens an entity that has since become a location.
    const isLocation = !!item.value?.entityType?.isLocation;
    const message = garageHistory
      ? t("garage.delete.preview", { ...preview.data })
      : t(isLocation ? "confirm.delete_location_message" : "items.delete_item_confirm");
    const connections = cables?.connections?.join(", ");
    const confirmed = await confirm.open({
      title: t(isLocation ? "confirm.delete_location" : "components.item.view.table.dropdown.delete_item"),
      message: connections ? message + "\n\n" + t("cables.disconnect", { connections }) : message,
      tone: "destructive",
    });

    if (confirmed.isCanceled || !confirmed.data || !target.current()) return;

    await itemWrites.run(async () => {
      if (!target.current()) return;
      const response = await api.items.delete(id, garageHistory, cables?.confirmation).catch(() => null);
      // A submitted request may finish after the user navigated elsewhere.
      // Never navigate away from or repaint the new page in that case.
      if (!target.current()) return;
      if (!response || response.error || response.status !== 204) {
        toast.error(t("items.toast.failed_delete_item"));
        return;
      }
      toast.success(t("items.toast.item_deleted"));
      navigateTo("/home");
    });
  }

  async function saveAsTemplate() {
    const source = item.value;
    if (!source) return;
    const target = pageContext.capture(source.id);
    if (!target.current()) return;

    const templateData: EntityTemplateCreate = {
      name: truncateUtf8(`Template: ${source.name}`, 255),
      description: "",
      notes: "",
      defaultName: source.name,
      defaultDescription: source.description || "",
      defaultQuantity: source.quantity,
      defaultInsured: source.insured,
      defaultManufacturer: source.manufacturer || "",
      defaultModelNumber: source.modelNumber || "",
      defaultLifetimeWarranty: source.lifetimeWarranty,
      defaultWarrantyDetails: source.warrantyDetails || "",
      defaultLocationId: source.location?.id ?? (source.parent?.entityType?.isLocation ? source.parent.id : undefined),
      defaultTagIds: source.tags?.map(tag => tag.id) || [],
      includeWarrantyFields: !!(
        source.warrantyDetails?.trim() ||
        source.lifetimeWarranty ||
        validDate(source.warrantyExpires)
      ),
      includePurchaseFields: !!(
        source.purchaseFrom?.trim() ||
        source.purchasePrice ||
        source.purchasePriceKnown ||
        validDate(source.purchaseDate)
      ),
      includeSoldFields: !!(
        source.soldTo?.trim() ||
        source.soldPrice ||
        source.soldPriceKnown ||
        validDate(source.soldDate) ||
        source.soldNotes?.trim()
      ),
      fields: source.fields.map(field => ({
        ...field,
        id: "00000000-0000-0000-0000-000000000000",
      })),
    };

    const response = await api.templates.create(templateData).catch(() => null);
    if (!target.current()) return;
    if (!response || response.error) {
      toast.error(t("components.template.toast.create_failed"));
      return;
    }

    toast.success(t("components.template.toast.saved_as_template", { name: templateData.name }));
    navigateTo(`/template/${response.data.id}`);
  }

  async function createSubitem() {
    openDialog(DialogID.CreateEntity, {
      params: {
        baseType: "item",
        subItem: true,
      },
    });
  }
</script>

<template>
  <DetailStatus v-if="!item || (!context && !snapshot)" :failed="failed || !!loadError" @retry="reload" />
  <BaseContainer v-else-if="context?.profile === 'conflict' && item">
    <h1>{{ item.name }}</h1>
    <p role="alert">{{ $t("detail_tabs.conflict") }}</p>
  </BaseContainer>
  <BaseContainer v-else-if="scopeCurrent && item?.id === itemId">
    <DetailStatus v-if="failed" failed @retry="reload" />
    <!-- set page title -->
    <Title>{{ item.name }}</Title>

    <ItemImageDialog :read-only="snapshot" />
    <ItemDocumentDialog :read-only="snapshot" />
    <ItemVideoDialog :read-only="snapshot" />
    <ItemVideoUploadDialog v-if="!snapshot" />
    <Dialog :dialog-id="DialogID.DuplicateTemporarySettings">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("items.duplicate.temporary_title") }}</DialogTitle>
        </DialogHeader>
        <ItemDuplicateSettings v-model="temporaryDuplicateSettings" />
        <DialogFooter>
          <Button
            @click="
              closeDialog(DialogID.DuplicateTemporarySettings);
              duplicateItem(temporaryDuplicateSettings);
            "
          >
            {{ $t("global.duplicate") }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <section>
      <div
        v-if="item.archived"
        role="status"
        class="mb-3 flex flex-wrap items-center gap-2 rounded-lg border border-destructive/50 bg-destructive/10 p-3 text-foreground"
      >
        <MdiArchive class="size-5 shrink-0 text-destructive" aria-hidden="true" />
        <span class="grow text-sm font-medium">{{ $t("items.archived_banner") }}</span>
        <Button
          v-if="!snapshot && canArchive"
          v-write-guard
          variant="outline"
          class="min-h-11"
          :disabled="archiving"
          @click="setArchived(false)"
        >
          <MdiArchiveArrowUp class="mr-2 size-4" />
          {{ $t("items.restore_from_archive") }}
        </Button>
      </div>
      <Card class="p-3">
        <header :class="{ 'mb-2': item.description }">
          <div class="flex flex-wrap items-end gap-2">
            <div
              class="mb-auto flex size-12 items-center justify-center rounded-full"
              :style="
                item.entityType?.color
                  ? {
                      backgroundColor: item.entityType.color,
                      color: getContrastTextColor(item.entityType.color),
                    }
                  : { backgroundColor: 'hsl(var(--secondary))', color: 'hsl(var(--secondary-foreground))' }
              "
            >
              <component :is="getIconComponent(item.entityType?.icon, MdiPackageVariant)" class="size-7" />
            </div>
            <div class="min-w-0 max-w-full">
              <Breadcrumb v-if="fullpath && fullpath.length > 0">
                <BreadcrumbList>
                  <BreadcrumbItem v-for="(part, idx) in fullpath" :key="part.id">
                    <BreadcrumbLink
                      v-if="idx < fullpath.length - 1"
                      as-child
                      class="text-foreground/70 hover:underline"
                    >
                      <NuxtLink :to="`/${part.type}/${part.id}`">
                        {{ part.name }}
                      </NuxtLink>
                    </BreadcrumbLink>
                    <template v-else>
                      {{ part.name }}
                    </template>
                    <BreadcrumbSeparator v-if="idx < fullpath.length - 1" :key="`sep-${part.id}`" />
                  </BreadcrumbItem>
                </BreadcrumbList>
              </Breadcrumb>
              <div
                v-if="ownLocationPath && ownLocationPath.length > 0"
                class="flex flex-wrap items-center gap-1 text-sm text-foreground/70"
              >
                <MdiMapMarkerOutline class="size-4 shrink-0" />
                <Breadcrumb :aria-label="$t('items.location')">
                  <BreadcrumbList>
                    <BreadcrumbItem v-for="(part, idx) in ownLocationPath" :key="part.id">
                      <BreadcrumbLink as-child class="text-foreground/70 hover:underline">
                        <NuxtLink :to="`/${part.type}/${part.id}`">
                          {{ part.name }}
                        </NuxtLink>
                      </BreadcrumbLink>
                      <BreadcrumbSeparator v-if="idx < ownLocationPath.length - 1" :key="`sep-${part.id}`" />
                    </BreadcrumbItem>
                  </BreadcrumbList>
                </Breadcrumb>
                <span>({{ $t("items.own_location") }})</span>
              </div>
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1 pb-1">
                <h1 class="text-wrap text-2xl">{{ item.name }}</h1>
                <Badge v-if="vehicle" variant="secondary">{{ $t("garage.lifecycle." + vehicle.lifecycle) }}</Badge>
                <Badge v-if="item.totalPrice != null" variant="secondary">
                  {{ $t("global.value") }}
                  <Currency :amount="item.totalPrice" />
                </Badge>
              </div>
              <div class="flex flex-wrap gap-2 pb-1">
                <TagChip v-for="tag in itemTags" :key="tag.id" :tag="tag" size="sm" :ancestors="tag.ancestors" />
              </div>
              <div class="flex flex-wrap gap-1 text-wrap text-xs">
                <div>
                  {{ $t("items.created_at") }}
                  <DateTime :date="item?.createdAt" />
                </div>
                -
                <div>
                  {{ $t("items.updated_at") }}
                  <DateTime :date="item?.updatedAt" />
                </div>
              </div>
            </div>
            <div v-if="!snapshot" class="ml-auto mt-2 flex flex-wrap items-center justify-between gap-2">
              <Button v-if="!isEditing" v-write-guard as-child>
                <NuxtLink :to="{ path: `/item/${itemId}/edit`, state: { itemReturn: route.fullPath } }">{{
                  $t("global.edit")
                }}</NuxtLink>
              </Button>
              <LabelTemplatePrintButton :id="item.id" type="item" :name="item.name" />
              <Button as-child variant="outline" class="w-9 md:w-auto">
                <NuxtLink :to="{ path: '/box-finder', query: { item: item.id } }" :aria-label="$t('box_finder.action')">
                  <MdiCrosshairsGps />
                  <span class="hidden md:inline">{{ $t("box_finder.action") }}</span>
                </NuxtLink>
              </Button>
              <PageQRCode :name="item.name" :asset-id="item.assetId" :url="shareUrl" />
              <Button
                v-write-guard
                class="w-9 md:w-auto"
                :aria-label="$t('global.create_subitem')"
                @click="createSubitem"
              >
                <MdiPlus />
                <span class="hidden md:inline">{{ $t("global.create_subitem") }}</span>
              </Button>

              <!-- More actions dropdown -->
              <DropdownMenu>
                <DropdownMenuTrigger as-child>
                  <Button variant="outline" size="icon" :aria-label="$t('global.more_actions')">
                    <MdiDotsVertical class="size-5" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" class="w-48">
                  <DropdownMenuItem v-write-guard @click="handleDuplicateClick">
                    <MdiPlusBoxMultipleOutline class="mr-2 size-4" />
                    {{ $t("global.duplicate") }}
                  </DropdownMenuItem>
                  <DropdownMenuItem v-write-guard @click="saveAsTemplate">
                    <MdiContentSaveEdit class="mr-2 size-4" />
                    {{ $t("components.template.save_as_template") }}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    v-if="!snapshot && canArchive"
                    v-write-guard
                    :disabled="archiving"
                    @click="setArchived(!item.archived)"
                  >
                    <component :is="item.archived ? MdiArchiveArrowUp : MdiArchive" class="mr-2 size-4" />
                    {{ item.archived ? $t("items.restore_from_archive") : $t("items.archive") }}
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem v-write-guard class="text-destructive focus:text-destructive" @click="deleteItem">
                    <MdiDelete class="mr-2 size-4" />
                    {{ $t("global.delete") }}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          </div>
        </header>
        <Separator v-if="item.description" />
        <div v-if="item.description" class="prose max-w-full p-1">
          <Markdown class="text-base" :source="item.description" />
        </div>
        <AiDescriptionBlock
          v-slot="block"
          :text="item.aiDescription ?? ''"
          :confirm="confirmClearAIDescription"
          :clear="clearAIDescription"
        >
          <Separator />
          <section class="p-1" data-testid="ai-description" :aria-label="$t('items.ai_description.title')">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h2 class="text-sm font-semibold text-muted-foreground">{{ $t("items.ai_description.title") }}</h2>
              <Button
                v-if="!snapshot"
                v-write-guard
                variant="outline"
                size="sm"
                :disabled="block.clearing"
                @click="block.clear"
              >
                {{ $t("items.ai_description.clear") }}
              </Button>
            </div>
            <div class="prose max-w-full">
              <Markdown class="text-base" :source="block.text" />
            </div>
          </section>
        </AiDescriptionBlock>
      </Card>
    </section>

    <Button
      v-if="!failed && !readOnly && context?.garage.canWrite && context.garage.canEnable && !hasNested"
      v-write-guard
      as-child
      variant="outline"
      class="mt-3"
    >
      <NuxtLink
        :to="{ path: `/item/${itemId}/edit`, query: { setup: 'vehicle' }, state: { itemReturn: route.fullPath } }"
        >{{ $t("garage.enable_vehicle") }}</NuxtLink
      >
    </Button>
    <Button
      v-if="!failed && !readOnly && context?.canSetupCable && !hasNested"
      v-write-guard
      as-child
      variant="outline"
      class="mt-3"
    >
      <NuxtLink :to="{ path: '/item/' + itemId, query: { tab: 'equipment' }, hash: '#cable-profile' }">{{
        $t("detail_tabs.setup_cable")
      }}</NuxtLink>
    </Button>
    <p v-if="cablePage && cableFailed && !hasNested" role="alert">
      {{ $t("cables.ui.load_details") }} <Button variant="outline" @click="reload">{{ $t("global.retry") }}</Button>
    </p>
    <p v-if="target.unavailable" class="mt-3" role="status">{{ $t("detail_tabs.unavailable") }}</p>
    <DefineFinancialDetails>
      <BaseCard v-if="showPurchase" id="purchase-details" collapsable>
        <template #title> {{ $t("items.purchase_details") }} </template>
        <DetailsSection :details="purchaseDetails" />
      </BaseCard>

      <BaseCard v-if="showEstimatedMarketValue" id="market-value-details" collapsable>
        <template #title>
          {{ $t("items.estimated_market_value_details") }}
        </template>
        <DetailsSection :details="estimatedMarketValueDetails" />
      </BaseCard>

      <BaseCard v-if="showWarranty" collapsable>
        <template #title> {{ $t("items.warranty_details") }} </template>
        <DetailsSection :details="warrantyDetails" />
      </BaseCard>

      <BaseCard v-if="showSold" collapsable>
        <template #title> {{ $t("items.sold_details") }} </template>
        <DetailsSection :details="soldDetails" />
      </BaseCard>
    </DefineFinancialDetails>
    <TabsRoot
      :model-value="selectedTab"
      :unmount-on-hide="false"
      activation-mode="manual"
      class="mt-3 space-y-4"
      @update:model-value="selectTab"
    >
      <DetailTabList
        :current-link="hasNested && !isEditing ? selectedTab : undefined"
        :link-base="hasNested ? `/item/${itemId}` : undefined"
        :tabs="detailTabs"
        :selected="selectedTab"
        :label="$t('detail_tabs.item_label')"
        @select="selectTab"
      >
      </DetailTabList>
      <NuxtPage
        v-if="context && (!vehicle || isEditing)"
        :item="item"
        v-bind="isEditing && context ? { adaptiveContext: context } : {}"
        :page-key="itemId"
      />
      <p v-if="vehicle && !vehicle.enabled" role="status">{{ $t("garage.disabled") }}</p>
      <p v-else-if="vehicle && !vehicle.canWrite" role="status">{{ $t("garage.paused") }}</p>
      <VehiclePanels
        v-if="context && (!hasNested || isEditing || vehicle) && needsWorkspace"
        :context="context"
        :opened="opened"
        :meter-revision="meterRevision"
        :active-tab="selectedTab"
        :section="target.section"
        :accept-record-link="!!target.record"
        @record-link-handled="consumeRecord"
        @refresh="reload"
        @meter-changed="meterChanged"
      >
        <template #financial><FinancialDetails /></template>
        <template #contents>
          <p v-if="itemListFailed" role="alert">
            {{ $t("items.toast.failed_load_items") }}
            <Button variant="outline" :disabled="itemsPending" @click="refreshItemList()">{{
              $t("global.retry")
            }}</Button>
          </p>
          <ItemViewSelectable v-else-if="items?.length" :items="items" @refresh="refreshSubitems" />
          <p v-else role="status">{{ $t(itemsPending ? "global.loading" : "detail_tabs.no_subitems") }}</p>
        </template>
      </VehiclePanels>
      <template v-if="cablePage && cableData && !hasNested">
        <TabsContent :inert="cableBlocked" value="specifications" class="space-y-3">
          <section
            :aria-label="$t('cables.ui.profile')"
            class="space-y-3 rounded-lg bg-card p-4 text-card-foreground shadow"
          >
            <h2 id="cable-profile" tabindex="-1" class="scroll-mt-24 text-lg font-semibold">
              {{ $t("cables.ui.profile_for", { name: item.name }) }}
            </h2>
            <CableFacts :data="cableData" />
            <div v-if="converted.length" role="status">
              <NuxtLink
                v-for="row in converted"
                :key="row.id"
                class="block underline"
                :to="'/item/' + row.id + '?tab=specifications'"
                >{{ row.name }}</NuxtLink
              >
            </div>
            <NuxtLink
              v-if="context?.cableAccess === 'write'"
              class="inline-block underline"
              :to="{ path: '/item/' + itemId + '/edit', state: { itemReturn: route.fullPath } }"
              >{{ $t("cables.ui.edit_profile") }}</NuxtLink
            >
            <CableBatchForm
              v-if="!spool && !cableData.detail.profile.configurations?.length && context?.cableAccess === 'write'"
              :item="item"
              :profile="cableData.detail.profile"
              template="custom"
              @converted="reload"
            />
          </section>
        </TabsContent>
        <TabsContent v-if="opened.has('testing')" :inert="cableBlocked" value="testing">
          <CableTests
            :item="item"
            :detail="cableData.detail"
            :catalog="cableData.catalog"
            :readonly="context?.cableAccess !== 'write'"
            @observed="testChanged"
            @changed="testChanged"
            @uploaded="reload"
          />
        </TabsContent>
        <TabsContent
          v-if="!spool && opened.has('compatibility')"
          :inert="cableBlocked"
          value="compatibility"
          class="space-y-4"
        >
          <CablePorts
            :readonly="context?.cableAccess !== 'write'"
            :item-id="item.id"
            :catalog="cableData.catalog"
            @changed="reload"
          />
          <CableFinder
            :catalog="cableData.catalog"
            :query="cableQuery"
            :required-item="{ id: item.id, name: item.name }"
            :revision="cableData.detail.revision"
          />
        </TabsContent>
        <TabsContent v-if="spool && opened.has('stock')" :inert="cableBlocked" value="stock">
          <WireStock
            :key="stockGeneration"
            :revision="cableData.detail.revision"
            :item-id="item.id"
            :readonly="context?.cableAccess !== 'write'"
            @observed="testChanged"
            @changed="stockChanged"
          />
        </TabsContent>
      </template>
      <TabsContent v-if="!hasNested" value="overview">
        <section v-if="cablePage && cableData" class="mb-4 rounded-lg bg-card p-4 text-card-foreground shadow">
          <CableFacts summary :data="cableData" @select="selectTab" />
        </section>
        <VehicleOverview
          v-if="vehicle && context"
          :context="context"
          :active="selectedTab === 'overview'"
          @select="selectTab"
        />
        <BaseCard collapsable>
          <template #title> {{ $t("items.details") }} </template>
          <template #title-actions>
            <div class="mt-2 flex flex-wrap items-center justify-between gap-4">
              <Label class="flex cursor-pointer items-center gap-2">
                <Switch v-model="preferences.showEmpty" />
                {{ $t("items.show_empty") }}
              </Label>
              <div class="space-x-1">
                <CopyText :text="shareUrl" :icon-size="16" />
              </div>
            </div>
          </template>
          <DetailsSection :details="itemDetails">
            <template #location="{ detail }">
              <NuxtLink v-if="item.location" :to="`/location/${item.location.id}`" class="hover:underline">
                {{ detail.text }}
              </NuxtLink>
              <span v-if="item.location && hasParentItem" class="ml-1 text-foreground/70">
                ({{ hasOwnLocation ? $t("items.own_location") : $t("items.location_from_parent") }})
              </span>
            </template>
            <template #quantity="{ detail }">
              <div class="flex items-center">
                {{ detail.text }}
                <!-- only dimmed where there is a pointer that can hover to reveal them -->
                <span
                  v-if="!snapshot && !context?.identityLocked"
                  class="my-0 ml-4 inline-flex gap-2 transition-opacity duration-75 [@media(hover:hover)]:opacity-10 [@media(hover:hover)]:focus-within:opacity-100 [@media(hover:hover)]:group-hover:opacity-100"
                >
                  <Button
                    v-write-guard
                    size="icon"
                    variant="outline"
                    class="size-11 rounded-full [@media(hover:hover)]:size-8"
                    :aria-label="$t('items.decrease_quantity')"
                    @click="adjustQuantity(-1)"
                  >
                    <MdiMinus class="size-4 [@media(hover:hover)]:size-3" />
                  </Button>
                  <Button
                    v-write-guard
                    size="icon"
                    variant="outline"
                    class="size-11 rounded-full [@media(hover:hover)]:size-8"
                    :aria-label="$t('items.increase_quantity')"
                    @click="adjustQuantity(1)"
                  >
                    <MdiPlus class="size-4 [@media(hover:hover)]:size-3" />
                  </Button>
                </span>
              </div>
            </template>
          </DetailsSection>
        </BaseCard>
      </TabsContent>

      <TabsContent v-if="!hasNested" :value="vehicle || cablePage ? 'files' : 'attachments'" class="space-y-4">
        <NuxtLink
          v-if="vehicle?.canWrite"
          class="mr-4 inline-flex min-h-10 items-center text-sm underline"
          :to="itemPath(route.fullPath, itemId, { tab: 'more', section: 'imports' })"
          >{{ $t("garage.tabs.imports") }}</NuxtLink
        >
        <NuxtLink class="text-sm underline" to="/attachment-search">{{
          $t("attachment_catalog.browse_attachments")
        }}</NuxtLink>
        <OwnershipPanel v-if="vehicle && opened.has('files')" mode="documents" :item-id="itemId" show-offline />
        <ItemAttachmentFilters :entity-id="item.id" @filtered="attachmentMatches = $event" />
        <BaseCard v-if="!snapshot" collapsable>
          <template #title>
            {{ $t("components.item.upload_controls.title") }}
          </template>
          <div class="border-t p-4">
            <ItemAttachmentUploadControls />
          </div>
        </BaseCard>

        <BaseCard v-if="photos && photos.length > 0">
          <template #title> {{ $t("items.photos") }} </template>
          <div class="scroll-bg container mx-auto flex max-h-[500px] flex-wrap gap-2 overflow-y-scroll border-t p-4">
            <button
              v-for="img in photos"
              :key="img.attachmentId"
              :aria-label="img.title"
              @click="openImageDialog(img, item.id)"
            >
              <img
                class="max-h-[200px] rounded"
                :src="img.thumbnailSrc || useAppBase() + 'no-image.jpg'"
                :alt="$t('items.photo')"
                loading="lazy"
              />
            </button>
          </div>
        </BaseCard>

        <BaseCard v-if="showAttachments" collapsable>
          <template #title> {{ $t("items.attachments") }} </template>
          <DetailsSection v-if="attachmentDetails.length > 0" :details="attachmentDetails">
            <template v-for="group in attachmentGroups" :key="group.type" #[group.type]>
              <ItemAttachmentsList :attachments="group.attachments" :item-id="item.id">
                <template v-if="context && opened.has(vehicle || cablePage ? 'files' : 'attachments')" #uses="{ file }"
                  ><FileUses :file="file" :owner="item.id"
                /></template>
              </ItemAttachmentsList>
            </template>
          </DetailsSection>
          <div v-else>
            <p class="px-6 pb-4 text-foreground/70">
              {{ $t("items.no_attachments") }}
            </p>
          </div>
        </BaseCard>
      </TabsContent>

      <TabsContent
        v-if="!hasNested && detailTabs.some(tab => tab.id === 'financial')"
        value="financial"
        class="space-y-4"
      >
        <FinancialDetails />
      </TabsContent>

      <TabsContent
        v-if="!snapshot && !vehicle"
        value="equipment"
        :force-mount="hasNested"
        v-bind="nestedPanelAttrs"
        class="space-y-4"
      >
        <CablePanel
          v-if="
            item &&
            item.quantity >= 1 &&
            !item.entityType?.isLocation &&
            !hasNested &&
            !cablePage &&
            (context?.cableAccess === 'write' || context?.cableAccess === 'read') &&
            !context.identityLocked
          "
          ref="cable"
          :key="`cable-${itemId}`"
          :ports-only="context?.cableAccess === 'read'"
          :readonly="context?.cableAccess !== 'write'"
          :can-setup="context?.canSetupCable"
          :item="item"
          @converted="showConverted"
          @refresh="reload"
        />
        <CablePorts
          v-if="cablePage && spool && cableData"
          :readonly="context?.cableAccess !== 'write'"
          :item-id="item.id"
          :catalog="cableData.catalog"
          @changed="reload"
        />
        <MeterPanel
          v-if="item?.quantity === 1 && !item.entityType?.isLocation"
          ref="meters"
          :key="`${itemId}:${item.archived}:${item.soldDate}`"
          class="mt-6"
          :item-id="itemId"
          :show-offline="garageNavigation.enabled.value"
          @changed="meterChanged"
        />
        <PartsPanel
          v-if="item?.quantity === 1 && !item.entityType?.isLocation"
          ref="parts"
          :key="`parts-${itemId}`"
          class="mt-6"
          :item-id="itemId"
          :show-empty="garageNavigation.enabled.value"
          @changed="meterChanged"
        />
        <WheelsPanel
          v-if="item?.quantity === 1 && !item.entityType?.isLocation"
          ref="wheels"
          :key="`wheels-${itemId}-${item.archived}-${item.soldDate}`"
          class="mt-6"
          :item-id="itemId"
          :can-register="garageNavigation.enabled.value"
          @changed="meterChanged"
        />
      </TabsContent>
      <TabsContent v-if="!snapshot && !vehicle" value="ownership" :force-mount="hasNested" v-bind="nestedPanelAttrs">
        <OwnershipPanel
          v-if="item?.quantity === 1 && !item.entityType?.isLocation"
          ref="ownership"
          class="mt-6"
          :item-id="itemId"
          :show-offline="garageNavigation.enabled.value"
        />
      </TabsContent>
      <TabsContent v-if="!vehicle" value="contents" :force-mount="hasNested" v-bind="nestedPanelAttrs">
        <ItemViewSelectable
          v-if="items?.length"
          :items="items"
          :browse="snapshot ? snapshotContents : undefined"
          @refresh="refreshSubitems"
        />
        <p v-else-if="!hasNested && !itemsPending" class="rounded-lg border bg-card p-4">
          {{ $t(itemListFailed ? "items.toast.failed_load_items" : "detail_tabs.no_subitems") }}
        </p>
      </TabsContent>
      <TabsContent v-if="!snapshot && !hasNested && opened.has('history')" value="history">
        <DetailHistory :item-id="itemId" :active="selectedTab === 'history'" />
      </TabsContent>
    </TabsRoot>
  </BaseContainer>
</template>

<style lang="css" scoped>
  /* Style dialog background */
  dialog::backdrop {
    background: rgba(0, 0, 0, 0.5);
  }
</style>
