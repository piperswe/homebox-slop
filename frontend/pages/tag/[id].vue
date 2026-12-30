<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { initialTagParent, tagParentId } from "~~/lib/hierarchy-ui";
  import { knownAmount } from "~~/lib/money";
  import { canonicalRecordId, isRefusal } from "~~/lib/record-state";
  import { toast } from "@/components/ui/sonner";
  import MdiPencil from "~icons/mdi/pencil";
  import MdiDelete from "~icons/mdi/delete";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { Card } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
  import { Badge } from "@/components/ui/badge";
  import ColorSelector from "@/components/Form/ColorSelector.vue";
  import IconSelector from "@/components/Form/IconSelector.vue";
  import { getContrastTextColor, utf8Length } from "~/lib/utils";
  import { getIconComponent } from "~/lib/icons";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import AppMoreActions from "~/components/App/MoreActions.vue";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import Currency from "~/components/global/Currency.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import PageQRCode from "~/components/global/PageQRCode.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import ItemViewSelectable from "~/components/Item/View/Selectable.vue";
  import TagSingleSelector from "~/components/Tag/SingleSelector.vue";
  import TagChip from "~/components/Tag/Chip.vue";
  import TagVehicleField from "~/components/Tag/VehicleField.vue";
  import type { TagOut } from "~~/lib/api/types/data-contracts";
  import { useTagStore } from "~/stores/tags";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  const { activeDialog, openDialog, closeDialog } = useDialog();

  const tagStore = useTagStore();

  const route = useRoute();
  const api = useUserApi();

  const tagId = computed(() => canonicalRecordId(route.params.id as string));
  const context = useItemDetailContext(tagId);
  const pageKey = computed(() => `${context.scopeKey}:${tagId.value}:${context.scopeCurrent.value}`);

  const unavailable = useUnavailableOffline(
    () => reload(),
    () => state.value === "loading" || pulling
  );
  let pulling = false;
  const { state, read, checked, lost, retry } = useRecordState({ scopeCurrent: context.scopeCurrent });
  const {
    data: tag,
    pending,
    refresh: refreshTag,
  } = useAsyncData(
    () => `tag-detail:${pageKey.value}`,
    async (_nuxt, { signal }) => {
      const target = context.capture(tagId.value);
      if (!target.current()) return;
      const result = await read(target.id, () => api.tags.get(target.id), signal);
      if (!target.current() || signal.aborted) return;
      if (result) unavailable(result);
      if (!result || result.error || result.data?.id !== target.id) {
        lost(target.id, result);
        return;
      }
      return result.data;
    }
  );

  onDataRefresh(
    tag,
    pending,
    async current => {
      const target = context.capture(tagId.value);
      pulling = true;
      const response = await api.tags.get(target.id).finally(() => (pulling = false));
      if (!target.current()) throw new Error("Tag changed");
      if (!current()) return undefined;
      const result = checked(target.id, response);
      // Once the server has answered, loading again by itself could undo that.
      if (isRefusal(result)) {
        unavailable({});
        lost(target.id, result);
        return undefined;
      }
      const data = unwrap(result);
      if (data?.id !== target.id) throw new Error("Tag changed");
      unavailable({});
      return data;
    },
    () => pageKey.value
  );

  const confirm = useConfirm();

  async function confirmDelete() {
    const target = context.capture(tagId.value);
    const { isCanceled } = await confirm.open({
      title: t("confirm.delete_tag"),
      message: t("tags.tag_delete_confirm"),
      tone: "destructive",
    });

    if (isCanceled || !target.current()) return;

    const result = await api.tags.delete(target.id).catch(() => null);
    if (!target.current()) return;
    if (!result || result.error) {
      toast.error(t("tags.toast.failed_delete_tag"));
      return;
    }
    toast.success(t("tags.toast.tag_deleted"));
    navigateTo("/tags");
  }

  const updating = ref(false);
  let dialogGeneration = 0;
  watch(activeDialog, () => dialogGeneration++, { flush: "sync" });
  watch(pageKey, () => closeDialog(DialogID.UpdateTag), { flush: "sync" });

  const updateData = reactive({
    name: "",
    description: "",
    color: "",
    icon: "",
    parentId: null as string | null,
    isVehicle: false,
  });

  const tagsById = computed(() => new Map(tagStore.tags.map(candidate => [candidate.id, candidate])));
  const selectedParent = computed(
    () =>
      tagsById.value.get(updateData.parentId ?? "") ??
      (tag.value?.parent?.id === updateData.parentId ? initialTagParent(tag.value, []).parentTag : null)
  );

  function ancestorPath(from: string | null, excluded: string): TagOut[] | null {
    const path: TagOut[] = [];
    const seen = new Set([excluded]);
    for (let id = from; id;) {
      if (seen.has(id)) return null;
      seen.add(id);
      const ancestor = tagsById.value.get(id);
      if (!ancestor) return null;
      path.unshift(ancestor);
      id = tagParentId(ancestor.parentId);
    }
    return path;
  }

  const breadcrumbPath = computed(() => {
    const current = tag.value;
    const parentId = tagParentId(current?.parentId);
    if (!current || !parentId || parentId === current.id) return [];
    const path = ancestorPath(parentId, current.id);
    return path ?? (current.parent?.id === parentId ? [current.parent] : []);
  });

  const availableParentTags = computed(() => {
    if (!tagStore.allTags || !tagsById.value.has(tagId.value)) return [];
    const children = new Map<string, string[]>();
    for (const candidate of tagStore.tags) {
      const parent = tagParentId(candidate.parentId);
      if (parent) children.set(parent, [...(children.get(parent) ?? []), candidate.id]);
    }
    const descendants = new Set<string>();
    const pending = [{ id: tagId.value, height: 1 }];
    let subtreeHeight = 1;
    while (pending.length) {
      const node = pending.pop()!;
      if (descendants.has(node.id)) return [];
      descendants.add(node.id);
      subtreeHeight = Math.max(subtreeHeight, node.height);
      pending.push(...(children.get(node.id) ?? []).map(id => ({ id, height: node.height + 1 })));
    }

    return tagStore.tags.filter(candidate => {
      if (descendants.has(candidate.id)) return false;
      const path = ancestorPath(candidate.id, tagId.value);
      return path !== null && path.length + subtreeHeight <= 5;
    });
  });

  const tagIcon = computed(() => getIconComponent(tag.value?.icon));

  onMounted(() => {
    void tagStore.ensureAllTagsFetched().catch(() => undefined);
  });

  function openUpdate() {
    if (!context.scopeCurrent.value || tag.value?.id !== tagId.value) return;
    updateData.name = tag.value.name;
    updateData.description = tag.value.description ?? "";
    updateData.color = tag.value.color ?? "";
    updateData.icon = tag.value.icon ?? "";
    updateData.isVehicle = tag.value.isVehicle ?? false;
    updateData.parentId = tagParentId(tag.value.parentId);
    dialogGeneration++;
    openDialog(DialogID.UpdateTag);
  }

  function changeParentTag(parent: TagOut | null) {
    updateData.parentId = parent?.id ?? null;
  }

  async function update() {
    if (updating.value || activeDialog.value !== DialogID.UpdateTag) return;
    const target = context.capture(tagId.value);
    if (!target.current() || tag.value?.id !== target.id) return;
    const dialog = dialogGeneration;
    const sameDialog = () =>
      target.current() && activeDialog.value === DialogID.UpdateTag && dialog === dialogGeneration;
    const name = updateData.name.trim();
    if (!name || utf8Length(name) > 255) {
      toast.error(t(name ? "components.tag.selector.name_too_long" : "tags.name_required"));
      return;
    }

    updating.value = true;
    try {
      const result = await api.tags.update(target.id, { ...updateData, name });
      if (!target.current()) return;
      if (result.error || result.data?.id !== target.id) {
        if (sameDialog()) toast.error(t("tags.toast.failed_update_tag"));
        return;
      }

      tag.value = result.data;
      if (sameDialog()) {
        toast.success(t("tags.toast.tag_updated"));
        closeDialog(DialogID.UpdateTag);
      }
      // The response has committed. A refresh failure retains the previous list.
      void Promise.allSettled([refreshItemList(), tagStore.refresh(true)]);
    } catch {
      if (sameDialog()) toast.error(t("tags.toast.failed_update_tag"));
    } finally {
      updating.value = false;
    }
  }

  // Said once, not with every attempt the page makes by itself.
  let itemsFailedFor = "";
  const {
    data: items,
    pending: itemsPending,
    refresh: refreshItems,
  } = useAsyncData(
    () => `tag-items:${pageKey.value}`,
    async (_nuxt, { signal }) => {
      const target = context.capture(tagId.value);
      if (!target.current()) return;
      const result = await api.items.getAll({ tags: [target.id] }, undefined, signal).catch(() => null);
      // A newer request, from "Try again", has taken this one's place.
      if (!target.current() || signal.aborted) return;
      if (!result || result.error) {
        if (itemsFailedFor !== pageKey.value) toast.error(t("items.toast.failed_load_items"));
        itemsFailedFor = pageKey.value;
        return;
      }
      itemsFailedFor = "";
      return result.data;
    }
  );
  usePageTitle(() => tag.value?.name);

  // Hidden when none of the items has a known value.
  const totalValue = computed(() => knownAmount(items.value?.totalPrice, items.value?.totalPriceKnown));

  /** What took the tag down usually took its items too. */
  function reload() {
    return Promise.allSettled([refreshTag(), refreshItems()]);
  }
  function tryAgain() {
    itemsFailedFor = "";
    retry(reload);
  }
  const refreshItemList = onDataRefresh(
    items,
    itemsPending,
    async () => {
      const target = context.capture(tagId.value);
      const result = await api.items.getAll({ tags: [target.id], live: 1 });
      if (!target.current() || result.fromCache)
        throw new Error("Tag list refresh did not reach the current collection");
      return unwrap(result);
    },
    () => pageKey.value
  );
</script>

<template>
  <!-- Update Dialog -->
  <Dialog :dialog-id="DialogID.UpdateTag">
    <DialogContent>
      <DialogHeader>
        <DialogTitle> {{ $t("tags.update_tag") }} </DialogTitle>
      </DialogHeader>

      <form v-if="tag" class="flex flex-col gap-2" @submit.prevent="update">
        <FormTextField
          v-model="updateData.name"
          :autofocus="true"
          :label="$t('components.tag.create_modal.tag_name')"
          :max-length="255"
          :min-length="1"
        />
        <FormTextArea
          v-model="updateData.description"
          :label="$t('components.tag.create_modal.tag_description')"
          :max-length="1000"
        />
        <TagSingleSelector
          :model-value="selectedParent"
          :tags="availableParentTags"
          :name="$t('components.tag.create_modal.tag_parent')"
          @update:model-value="changeParentTag"
        />
        <ColorSelector
          v-model="updateData.color"
          :label="$t('components.tag.create_modal.tag_color')"
          :show-hex="true"
        />
        <IconSelector v-model="updateData.icon" :label="$t('components.tag.create_modal.tag_icon')" />
        <TagVehicleField v-model="updateData.isVehicle" />
        <DialogFooter>
          <Button v-write-guard type="submit" :loading="updating" :disabled="updating">
            {{ $t("global.save") }}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>

  <BaseContainer v-if="tag">
    <AppPageHeader :title="tag.name" :back="{ to: '/tags', label: $t('global.tags') }">
      <template #leading>
        <div
          class="flex size-12 shrink-0 items-center justify-center rounded-full"
          :style="
            tag.color
              ? { backgroundColor: tag.color, color: getContrastTextColor(tag.color) }
              : { backgroundColor: 'hsl(var(--secondary))', color: 'hsl(var(--secondary-foreground))' }
          "
        >
          <component :is="tagIcon" class="size-7" />
        </div>
      </template>
      <template #eyebrow>
        <nav
          v-if="tagParentId(tag.parentId) && breadcrumbPath.length"
          :aria-label="$t('tags.ancestors')"
          class="flex flex-wrap items-center gap-2"
        >
          <TagChip v-for="parent in breadcrumbPath" :key="parent.id" :tag="parent" size="sm" />
        </nav>
      </template>
      <Badge v-if="totalValue != null" variant="secondary">
        {{ $t("global.value") }}:&nbsp;<Currency :amount="totalValue" />
      </Badge>
      <template #description>
        <span class="text-xs">{{ $t("global.created") }} <DateTime :date="tag.createdAt" /></span>
      </template>
      <template #actions>
        <PageQRCode :name="tag.name" />
        <Button v-write-guard @click="openUpdate">
          <MdiPencil />
          {{ $t("global.edit") }}
        </Button>
        <AppMoreActions>
          <DropdownMenuItem v-write-guard variant="destructive" @click="confirmDelete()">
            <MdiDelete class="mr-2 size-4" />
            {{ $t("global.delete") }}
          </DropdownMenuItem>
        </AppMoreActions>
      </template>
    </AppPageHeader>
    <Card v-if="tag.description" class="p-3">
      <Markdown class="text-base" :source="tag.description" />
    </Card>
    <section v-if="tag && items">
      <ItemViewSelectable :items="items.items" @refresh="refreshItemList" />
    </section>
  </BaseContainer>
  <BaseContainer v-else>
    <DetailStatus record="tag" :state="state" @retry="tryAgain" />
  </BaseContainer>
</template>
