<script setup lang="ts">
  import { Dialog, DialogContent, DialogFooter, DialogTitle, DialogHeader } from "@/components/ui/dialog";
  import { Button } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import type { SelectionItem } from "~/lib/item-selection";
  import type { EntityPatch, EntitySummary } from "~/lib/api/types/data-contracts";
  import LocationSelector from "~/components/Location/Selector.vue";
  import MdiLoading from "~icons/mdi/loading";
  import { toast } from "~/components/ui/sonner";
  import { useI18n } from "vue-i18n";
  import TagSelector from "~/components/Tag/Selector.vue";
  import { runSequentially } from "~/lib/item-selection";
  import { itemWrites } from "~/lib/serial-queue";
  import { loadTagMembership, patchTagIds, tagChoices, type TagMembership } from "~/lib/bulk-tags";

  const { activeDialog, closeDialog, registerOpenDialogCallback } = useDialog();

  const api = useUserApi();
  const { t } = useI18n();
  const tagStore = useTagStore();

  const allTags = computed(() => tagStore.tags);

  const items = ref<SelectionItem[]>([]);
  // Shared with the other bulk actions so their writes don't interleave.
  const { busy } = useItemBulkActions();
  const saving = ref(false);
  const onDone = shallowRef<() => void>();

  const enabled = reactive({
    changeLocation: false,
    addTags: false,
    removeTags: false,
  });

  const newLocation = ref<EntitySummary | null>(null);
  const addTags = ref<string[]>([]);
  const removeTags = ref<string[]>([]);

  const membership = shallowRef<TagMembership>(new Map());
  const loadingTags = ref(false);
  const creatingTag = ref(false);
  const catalogReady = ref(false);
  const tagOperation = computed(() => enabled.addTags || enabled.removeTags);
  const choices = computed(() =>
    tagChoices(
      items.value.map(item => item.id),
      membership.value
    )
  );
  let tagLoadController: AbortController | undefined;
  let dialogGeneration = 0;

  function cancelTagLoad() {
    tagLoadController?.abort();
    tagLoadController = undefined;
    loadingTags.value = false;
  }

  async function refreshTagChoices() {
    cancelTagLoad();
    membership.value = new Map();
    catalogReady.value = false;
    if (!tagOperation.value || !items.value.length) return;
    const controller = new AbortController();
    tagLoadController = controller;
    loadingTags.value = true;
    const targets = items.value.map(item => item.id);
    try {
      await itemWrites.idle();
      if (controller.signal.aborted) return;
      const [catalog, current] = await Promise.all([
        tagStore.refresh(true, controller.signal).catch(() => null),
        loadTagMembership(targets, id => api.items.getLive(id, undefined, controller.signal), controller.signal),
      ]);
      if (controller.signal.aborted) return;
      catalogReady.value = !!catalog && !catalog.error && !catalog.fromCache && Array.isArray(catalog.data);
      membership.value = current;
    } finally {
      if (tagLoadController === controller) {
        tagLoadController = undefined;
        loadingTags.value = false;
      }
    }
  }

  watch(activeDialog, dialog => {
    if (dialog !== DialogID.ItemChangeDetails) {
      dialogGeneration++;
      cancelTagLoad();
    }
  });

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ItemChangeDetails, params => {
      dialogGeneration++;
      cancelTagLoad();
      items.value = [...params.items];
      onDone.value = params.onDone;
      newLocation.value = null;
      addTags.value = [];
      removeTags.value = [];
      enabled.changeLocation = params.changeLocation ?? false;
      enabled.addTags = params.addTags ?? false;
      enabled.removeTags = params.removeTags ?? false;
      saving.value = false;
      creatingTag.value = false;

      // No preselected location: EntitySummary carries only the direct parent,
      // which may itself be an item, not the resolved location.

      void refreshTagChoices();
    });

    onUnmounted(() => {
      cleanup();
      dialogGeneration++;
      cancelTagLoad();
    });
  });

  const canSave = computed(
    () =>
      !saving.value &&
      !busy.value &&
      !creatingTag.value &&
      items.value.length > 0 &&
      (!enabled.changeLocation || !!newLocation.value?.id) &&
      (!tagOperation.value || (!loadingTags.value && catalogReady.value)) &&
      (enabled.changeLocation ||
        (enabled.addTags && addTags.value.length > 0) ||
        (enabled.removeTags && removeTags.value.length > 0))
  );

  const save = async () => {
    const location = newLocation.value;
    const tagsToAdd = [...addTags.value];
    const tagsToRemove = [...removeTags.value];
    if (!canSave.value) {
      return;
    }

    saving.value = true;
    busy.value = true;

    // The dialog can be dismissed and these reset while the loop runs, so read them up front.
    const moving = enabled.changeLocation;
    const adding = enabled.addTags;
    const removing = enabled.removeTags;
    const done = onDone.value;

    const targets = [...items.value];
    const generation = dialogGeneration;
    const patchItem = async (item: SelectionItem) => {
      const patch: EntityPatch = {
        id: item.id,
      };

      if (moving) {
        patch.parentId = location!.id;
      }

      if (adding || removing) {
        // The patch replaces the whole set and the listed tags can be out of date, so start from the server's.
        const current = await api.items.getLive(item.id);
        if (current.error || current.fromCache || !Array.isArray(current.data?.tags)) {
          return { error: true };
        }

        patch.tagIds = patchTagIds(
          current.data.tags.map(tag => tag.id),
          adding ? tagsToAdd : [],
          removing ? tagsToRemove : []
        );
      }

      return api.items.patch(item.id, patch);
    };
    const result = await itemWrites.run(() => runSequentially(targets, patchItem));

    busy.value = false;
    if (result.failed > 0) {
      toast.error(
        t("components.item.view.table.dropdown.bulk_failed", {
          failed: result.failed,
          total: result.succeeded + result.failed,
        })
      );
    } else {
      toast.success(
        t(`components.item.view.table.dropdown.${moving ? "change_location_success" : "change_tags_success"}`)
      );
    }
    done?.();

    if (generation !== dialogGeneration) return;
    closeDialog(DialogID.ItemChangeDetails, true);
    enabled.changeLocation = false;
    enabled.addTags = false;
    enabled.removeTags = false;
    items.value = [];
    addTags.value = [];
    removeTags.value = [];
    membership.value = new Map();
    catalogReady.value = false;
    saving.value = false;
  };
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemChangeDetails">
    <DialogContent>
      <DialogHeader>
        <DialogTitle>
          {{ $t("components.item.view.change_details.title") }}
        </DialogTitle>
      </DialogHeader>
      <LocationSelector v-if="enabled.changeLocation" v-model="newLocation" />
      <p v-if="tagOperation && loadingTags" role="status" class="text-sm text-muted-foreground">
        {{ $t("global.loading") }}
      </p>
      <div
        v-else-if="tagOperation && (!catalogReady || choices.missing > 0)"
        role="alert"
        class="flex items-center justify-between gap-2 text-sm text-destructive"
      >
        <span>{{
          !catalogReady
            ? $t("components.item.view.change_details.tag_catalog_failed")
            : $t("components.item.view.change_details.tag_membership_failed", {
                count: choices.missing,
              })
        }}</span>
        <Button type="button" variant="outline" size="sm" :disabled="creatingTag" @click="refreshTagChoices">{{
          $t("global.retry")
        }}</Button>
      </div>
      <TagSelector
        v-if="enabled.addTags && catalogReady && !loadingTags"
        v-model="addTags"
        :tags="allTags"
        :excluded-tag-ids="choices.alreadyOnEveryItem"
        :name="$t('components.item.view.change_details.add_tags')"
        @creating="creatingTag = $event"
      />
      <TagSelector
        v-if="enabled.removeTags && catalogReady && !loadingTags"
        v-model="removeTags"
        :tags="allTags"
        :eligible-tag-ids="choices.presentOnAnyItem"
        :allow-create="false"
        :name="$t('components.item.view.change_details.remove_tags')"
      />
      <DialogFooter>
        <Button type="submit" :disabled="!canSave" @click="save">
          <span v-if="!saving">{{ $t("global.save") }}</span>
          <MdiLoading v-else class="animate-spin" />
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
