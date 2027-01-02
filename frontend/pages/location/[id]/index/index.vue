<script setup lang="ts">
  import ItemAttachmentFilters from "~/components/Item/AttachmentFilters.vue";
  import { TabsContent, TabsRoot } from "reka-ui";
  import DetailTabList from "~/components/Detail/TabList.vue";
  import AppMoreActions from "~/components/App/MoreActions.vue";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import { soloPanel, type DetailTab } from "~/composables/use-detail-tabs";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import type { EntityPath as PathPart } from "~~/lib/api/types/data-contracts";
  import type { Details } from "~~/components/global/DetailsSection/types";
  import { attachmentFilename } from "~/lib/attachments/organization";
  import { groupAttachments } from "~/lib/attachments/groups";
  import { initialAttachmentFormat, isGalleryPhoto } from "~/lib/attachments/preview-formats";
  import MdiMapMarker from "~icons/mdi/map-marker";
  import MdiPlus from "~icons/mdi/plus";
  import MdiPencil from "~icons/mdi/pencil";
  import MdiDelete from "~icons/mdi/delete";
  import MdiCrosshairsGps from "~icons/mdi/crosshairs-gps";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { Card } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
  import { Badge } from "@/components/ui/badge";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import BaseCard from "@/components/Base/Card.vue";
  import Currency from "~/components/global/Currency.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import PageQRCode from "~/components/global/PageQRCode.vue";
  import LabelTemplatePrintButton from "~/components/LabelTemplate/PrintButton.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import DetailsSection from "~/components/global/DetailsSection/DetailsSection.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import ItemViewSelectable from "~/components/Item/View/Selectable.vue";
  import ItemAttachmentsList from "~/components/Item/AttachmentsList.vue";
  import ItemImageDialog from "~/components/Item/ImageDialog.vue";
  import ItemDocumentDialog from "~/components/Item/DocumentDialog.vue";
  import ItemVideoDialog from "~/components/Item/VideoDialog.vue";
  import LocationCard from "~/components/Location/Card.vue";
  import TagChipList from "~/components/Tag/ChipList.vue";
  import EntityPath from "~/components/Entity/Path.vue";
  import { getContrastTextColor } from "~/lib/utils";
  import { getIconComponent } from "~/lib/icons";
  import { customFieldDetail } from "~/lib/custom-fields";
  import { knownAmount, type MoneyAmount } from "~~/lib/money";
  import { canonicalRecordId, isEntityRecord, isRefusal } from "~~/lib/record-state";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  const { openDialog } = useDialog();

  const route = useRoute();
  const api = useUserApi();

  const locationId = computed(() => canonicalRecordId(route.params.id as string));
  const pageContext = useItemDetailContext(locationId);
  const viewKey = computed(() => `${pageContext.scopeKey}:${locationId.value}:${pageContext.scopeCurrent.value}`);
  const viewerDeletedIds = new Set<string>();

  const unavailable = useUnavailableOffline(
    () => reload("automatic"),
    () => state.value === "loading" || pulling
  );
  let pulling = false;
  const { state, read, checked, lost, retry } = useRecordState({
    scopeCurrent: pageContext.scopeCurrent,
    isRecord: isEntityRecord,
  });
  const {
    data: location,
    pending,
    refresh: refreshLocation,
  } = useAsyncData(
    () => `location-detail:${viewKey.value}`,
    async (_nuxt, { signal }) => {
      const target = pageContext.capture(locationId.value);
      const result = await read(target.id, () => api.items.getLocation(target.id), signal);
      if (!target.current() || signal.aborted) return;
      if (result) unavailable(result);
      if (!result || result.error || !isEntityRecord(result.data, target.id)) {
        lost(target.id, result);
        return;
      }
      return { ...result.data, attachments: result.data.attachments.filter(a => !viewerDeletedIds.has(a.id)) };
    }
  );

  const reloadLocation = onDataRefresh(
    location,
    pending,
    async current => {
      const target = pageContext.capture(locationId.value);
      pulling = true;
      const response = await api.items.getLocation(target.id).finally(() => (pulling = false));
      if (!target.current()) throw new Error("Location changed");
      if (!current()) return undefined;
      const result = checked(target.id, response);
      // Once the server has answered, loading again by itself could undo that.
      if (isRefusal(result)) {
        unavailable({});
        lost(target.id, result);
        return undefined;
      }
      const data = unwrap(result);
      if (!isEntityRecord(data, target.id)) throw new Error("Location changed");
      unavailable({});
      return { ...data, attachments: data.attachments.filter(a => !viewerDeletedIds.has(a.id)) };
    },
    () => viewKey.value
  );

  const confirm = useConfirm();

  // An old location link still opens an entity that has since become an item.
  const isItem = computed(() => location.value?.entityType?.isLocation === false);

  async function confirmDelete() {
    const target = pageContext.capture(locationId.value);
    const { isCanceled } = await confirm.open({
      title: t(isItem.value ? "components.item.view.table.dropdown.delete_item" : "confirm.delete_location"),
      message: t(isItem.value ? "items.delete_item_confirm" : "confirm.delete_location_message"),
      tone: "destructive",
    });
    if (isCanceled || !target.current() || location.value?.id !== target.id) return;

    const result = await api.items.deleteLocation(target.id).catch(() => null);
    if (!target.current() || location.value?.id !== target.id) return;
    if (!result || result.status !== 204) {
      toast.error(t("locations.toast.failed_delete_location"));
      return;
    }

    toast.success(t("locations.toast.location_deleted"));
    navigateTo("/locations");
  }

  function openCreateItem() {
    openDialog(DialogID.CreateEntity, {
      params: {
        baseType: "item",
      },
    });
  }

  function goToEdit() {
    navigateTo(`/location/${locationId.value}/edit`);
  }

  // Photos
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

  const photos = computed<Photo[]>(() => {
    if (!location.value?.attachments) {
      return [];
    }
    return displayedAttachments.value.reduce((acc, cur) => {
      if (isGalleryPhoto(cur)) {
        const photo: Photo = {
          originalSrc: api.authURL(`/entities/${location.value!.id}/attachments/${cur.id}`),
          originalType: cur.mimeType,
          title: cur.title,
          format: initialAttachmentFormat(cur),
          attachmentId: cur.id,
          filename: attachmentFilename(cur),
          originalFilename: cur.filename ?? null,
        };
        if (cur.thumbnail) {
          photo.thumbnailSrc = api.authURL(`/entities/${location.value!.id}/attachments/${cur.thumbnail.id}`);
        } else {
          photo.thumbnailSrc = photo.format === "image" ? photo.originalSrc : undefined;
        }
        acc.push(photo);
      }
      return acc;
    }, [] as Photo[]);
  });

  // Replaced rather than mutated: useAsyncData's data is only shallowly reactive.
  // A new object, not an edit in place: a reload still on its way sees the change
  // and does not bring the attachment back.
  function removeAttachment(attachmentId: string) {
    location.value = {
      ...location.value!,
      attachments: location.value!.attachments.filter(a => a.id !== attachmentId),
    };
  }

  onViewerAttachmentDeleted(target => {
    if (locationId.value !== target.itemId) return;
    viewerDeletedIds.add(target.attachmentId);
    if (location.value?.id === target.itemId) removeAttachment(target.attachmentId);
  });

  function openImageDialog(img: Photo, entityId: string) {
    const kind = img.format;
    if (kind !== "external" && kind !== "image") {
      openDialog(DialogID.ItemDocument, {
        params: {
          itemId: entityId,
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
        itemId: entityId,
      },
    });
  }

  // Attachments (non-photo)
  const attachmentMatches = shallowRef<Set<string> | null>(null);
  const displayedAttachments = computed(() =>
    (location.value?.attachments ?? []).filter(
      attachment => !attachmentMatches.value || attachmentMatches.value.has(attachment.id)
    )
  );
  const nonPhotoAttachments = computed(() => groupAttachments(displayedAttachments.value));
  const hasPhotos = computed(() => (location.value?.attachments ?? []).some(isGalleryPhoto));
  const hasNonPhotoAttachments = computed(() => groupAttachments(location.value?.attachments ?? []).length > 0);

  const locationDetails = computed<Details>(() =>
    (location.value?.fields ?? []).map(field => customFieldDetail(field, t))
  );
  const notesHeading = useId();

  // Everything the location is in. Until that is known, or when it cannot be loaded, what it is directly in.
  const path = shallowRef<{ id: string; parent?: string; parts: PathPart[] }>();
  watch(
    [() => location.value?.id, () => location.value?.parent?.id, () => location.value],
    async ([id, parent]) => {
      if (!id || !parent) return;
      const target = pageContext.capture(id);
      const result = await api.items.fullpath(id).catch(() => null);
      if (!target.current() || location.value?.parent?.id !== parent) return;
      if (!result || result.error || !Array.isArray(result.data)) return;
      path.value = { id, parent, parts: result.data.slice(0, -1) };
    },
    { immediate: true }
  );
  const ancestors = computed(() => {
    const current = location.value;
    if (!current?.parent) return [];
    if (path.value?.id === current.id && path.value.parent === current.parent.id) return path.value.parts;
    const { id, name, entityType } = current.parent;
    return [{ id, name, type: entityType?.isLocation === false ? "item" : "location" }];
  });

  const CHILDREN_SHOWN = 12;
  const childrenHeading = useId();
  const childrenList = useId();
  const allChildren = ref(false);
  watch(locationId, () => (allChildren.value = false));
  const children = computed(() => location.value?.children ?? []);
  const shownChildren = computed(() => (allChildren.value ? children.value : children.value.slice(0, CHILDREN_SHOWN)));

  const {
    result: items,
    pagination,
    pending: itemsPending,
    failed: itemListFailed,
    refresh: reloadContents,
    retry: refreshItems,
  } = useDetailContents(api.items, locationId, pageContext, "parentIds");
  /** What took the location down usually took its contents too. */
  function reload(source: "manual" | "automatic") {
    return Promise.allSettled([refreshLocation(), refreshItems(source)]);
  }
  function tryAgain() {
    retry(() => reload("manual"));
  }
  // The header's value includes the locations below this one. What is directly in
  // it is worth a second figure only when that reads differently. A listing kept
  // for offline use from an older version has no total.
  const money = shallowRef<(value: MoneyAmount) => string>(fmtPlainMoney);
  void useFormatCurrency().then(
    format => (money.value = format),
    () => {}
  );
  usePageTitle(() => location.value?.name);
  const totalValue = computed(() => knownAmount(location.value?.totalPrice, location.value?.totalPriceKnown));
  const directValue = computed(() => knownAmount(items.value?.totalPrice, items.value?.totalPriceKnown));
  const showDirectValue = computed(() => {
    if (isItem.value || items.value?.totalPrice == null || !items.value.total) return false;
    return money.value(directValue.value) !== money.value(totalValue.value);
  });

  const detailTabs = computed(() => {
    const result: DetailTab[] = [{ id: "contents", label: "detail_tabs.contents" }];
    if (locationDetails.value.length) result.push({ id: "details", label: "items.custom_fields" });
    if (hasPhotos.value || hasNonPhotoAttachments.value) {
      result.push({ id: "attachments", label: "items.attachments" });
    }
    return result;
  });
  const { selectedTab, selectTab, shareUrl } = useDetailTabs(detailTabs, "contents");

  async function refreshContents() {
    await Promise.allSettled([reloadContents(), reloadLocation()]);
  }
</script>

<template>
  <div>
    <ItemImageDialog />
    <ItemDocumentDialog />
    <ItemVideoDialog />

    <div v-if="location && location.id === locationId && pageContext.scopeCurrent.value">
      <!-- As on an item: the actions have a row of their own. -->
      <AppPageHeader :title="location.name" :back="{ to: '/locations', label: $t('menu.locations') }" actions="below">
        <template #leading>
          <div
            class="flex size-12 shrink-0 items-center justify-center rounded-full"
            :style="
              location.entityType?.color
                ? {
                    backgroundColor: location.entityType.color,
                    color: getContrastTextColor(location.entityType.color),
                  }
                : { backgroundColor: 'hsl(var(--secondary))', color: 'hsl(var(--secondary-foreground))' }
            "
          >
            <component :is="getIconComponent(location.entityType?.icon, MdiMapMarker)" class="size-7" />
          </div>
        </template>
        <template #eyebrow>
          <EntityPath :parts="ancestors" />
        </template>
        <Badge v-if="totalValue != null" variant="secondary">
          {{ $t(isItem ? "items.value_with_sub" : "locations.value_with_sub") }}:
          <Currency :amount="totalValue" />
        </Badge>
        <template #description>
          <div class="flex flex-wrap gap-1 text-xs">
            <div v-if="location.assetId && location.assetId !== '000-000'" class="flex gap-1">
              <span>{{ $t("items.asset_id") }}</span>
              <span>{{ location.assetId }}</span>
            </div>
            <div>
              {{ $t("global.created") }}
              <DateTime :date="location?.createdAt" />
            </div>
          </div>
          <TagChipList v-if="location.tags?.length" :key="location.id" class="mt-2" :tags="location.tags" />
        </template>
        <template #actions>
          <LabelTemplatePrintButton :id="location.id" type="location" :name="location.name" />
          <PageQRCode :name="location.name" :url="shareUrl" :asset-id="location.assetId" />
          <Button as-child variant="outline" class="w-9 md:w-auto">
            <NuxtLink
              :to="{
                path: '/box-finder',
                query: { location: location.id },
              }"
              :aria-label="$t('box_finder.action')"
            >
              <MdiCrosshairsGps />
              <span class="hidden md:inline">{{ $t("box_finder.action") }}</span>
            </NuxtLink>
          </Button>
          <Button
            v-write-guard
            class="w-9 md:w-auto"
            :aria-label="$t('components.location.create_item')"
            @click="openCreateItem"
          >
            <MdiPlus name="mdi-plus" />
            <span class="hidden md:inline">
              {{ $t("components.location.create_item") }}
            </span>
          </Button>
          <Button
            v-write-guard
            variant="outline"
            class="w-9 md:w-auto"
            :aria-label="$t('global.edit')"
            @click="goToEdit"
          >
            <MdiPencil name="mdi-pencil" />
            <span class="hidden md:inline">
              {{ $t("global.edit") }}
            </span>
          </Button>
          <AppMoreActions align="start">
            <DropdownMenuItem v-write-guard variant="destructive" @click="confirmDelete()">
              <MdiDelete class="mr-2 size-4" />
              {{ $t("global.delete") }}
            </DropdownMenuItem>
          </AppMoreActions>
        </template>
      </AppPageHeader>
      <Card v-if="location.description" class="p-3">
        <Markdown class="text-base" :source="location.description" />
      </Card>
      <Card v-if="location.notes" class="mt-4 p-3" role="group" :aria-labelledby="notesHeading">
        <h2 :id="notesHeading" class="mb-1 text-sm font-medium text-muted-foreground">{{ $t("items.notes") }}</h2>
        <Markdown class="text-base" :source="location.notes" />
      </Card>

      <TabsRoot
        :model-value="selectedTab"
        :unmount-on-hide="false"
        activation-mode="manual"
        class="mt-4 space-y-4"
        @update:model-value="selectTab"
      >
        <DetailTabList
          :tabs="detailTabs"
          :selected="selectedTab"
          :label="$t('detail_tabs.location_label')"
          @select="selectTab"
        />

        <TabsContent v-bind="soloPanel(detailTabs)" value="contents" class="space-y-4">
          <!-- What is under this location is a shorter list than its items, so it comes first. -->
          <section v-if="children.length" :aria-labelledby="childrenHeading">
            <BaseSectionHeader class="mb-5">
              <span :id="childrenHeading">{{ $t("locations.child_locations") }}</span>
            </BaseSectionHeader>
            <div :id="childrenList" class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
              <LocationCard v-for="child in shownChildren" :key="child.id" :location="child" />
            </div>
            <Button
              v-if="children.length > CHILDREN_SHOWN"
              variant="outline"
              size="sm"
              class="mt-2"
              :aria-expanded="allChildren"
              :aria-controls="childrenList"
              @click="allChildren = !allChildren"
            >
              {{ allChildren ? $t("global.show_less") : $t("locations.show_all_children", { count: children.length }) }}
            </Button>
          </section>

          <!-- Items in this location -->
          <section v-if="items">
            <p v-if="showDirectValue" class="mb-2 text-sm text-muted-foreground">
              {{ $t("locations.value_direct") }}: <Currency :amount="directValue" />
            </p>
            <ItemViewSelectable
              :pagination="pagination"
              :loading="itemsPending"
              :items="items.items"
              @refresh="refreshContents"
            />
          </section>

          <p v-else-if="itemListFailed" class="rounded-lg border bg-card p-4">
            {{ $t("items.toast.failed_load_items") }}
          </p>
        </TabsContent>
        <TabsContent v-if="locationDetails.length" value="details">
          <BaseCard>
            <template #title> {{ $t("items.custom_fields") }} </template>
            <DetailsSection :details="locationDetails"> </DetailsSection>
          </BaseCard>
        </TabsContent>
        <TabsContent v-if="hasPhotos || hasNonPhotoAttachments" value="attachments" class="space-y-4">
          <NuxtLink class="text-sm underline" to="/attachment-search">{{
            $t("attachment_catalog.browse_attachments")
          }}</NuxtLink>
          <ItemAttachmentFilters :entity-id="location.id" @filtered="attachmentMatches = $event" />
          <!-- Photo gallery -->
          <section v-if="photos.length > 0">
            <div class="grid grid-cols-2 gap-2 sm:grid-cols-3 md:grid-cols-4">
              <button
                v-for="photo in photos"
                :key="photo.attachmentId"
                :aria-label="photo.title"
                class="group relative aspect-1 h-32 overflow-hidden rounded-lg border bg-muted"
                @click="openImageDialog(photo, location.id)"
              >
                <img
                  :src="photo.thumbnailSrc || useAppBase() + 'no-image.jpg'"
                  :alt="location.name"
                  class="size-full object-cover transition-transform duration-200 group-hover:scale-105"
                />
              </button>
            </div>
          </section>

          <!-- Attachments (non-photo) -->
          <p v-if="!photos.length && !nonPhotoAttachments.length">{{ $t("attachment_catalog.no_matches") }}</p>
          <BaseCard v-if="nonPhotoAttachments.length">
            <template #title> {{ $t("items.attachments") }} </template>
            <div class="border-t px-4 py-2">
              <div v-for="group in nonPhotoAttachments" :key="group.type" class="mb-3">
                <h3 class="mb-1 text-sm font-medium">{{ group.name || $t(group.label) }}</h3>
                <ItemAttachmentsList :attachments="group.attachments" :item-id="location.id" />
              </div>
            </div>
          </BaseCard>
        </TabsContent>
      </TabsRoot>
    </div>
    <DetailStatus v-else record="location" :state="state" @retry="tryAgain" />
  </div>
</template>
