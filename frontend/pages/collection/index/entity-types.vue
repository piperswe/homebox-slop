<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { toast } from "@/components/ui/sonner";
  import type {
    EntityTypeCreate,
    EntityTypeSummary,
    EntityTypeUpdate,
    EntityTemplateSummary,
  } from "~~/lib/api/types/data-contracts";
  import MdiPlus from "~icons/mdi/plus";
  import MdiPencil from "~icons/mdi/pencil";
  import MdiDelete from "~icons/mdi/delete";
  import MdiMapMarker from "~icons/mdi/map-marker";
  import MdiPackageVariant from "~icons/mdi/package-variant";
  import { Button } from "@/components/ui/button";
  import { Badge } from "@/components/ui/badge";
  import { Card } from "@/components/ui/card";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import TemplateSelector from "~/components/Template/Selector.vue";
  import { useEntityTypeStore } from "~/stores/entityTypes";
  import IconSelector from "@/components/Form/IconSelector.vue";
  import { getIconComponent } from "~/lib/icons";
  import ColorSelector from "@/components/Form/ColorSelector.vue";
  import { getContrastTextColor } from "~/lib/utils";

  const { t } = useI18n();

  useHead({ title: `HomeBox | ${t("collection.tabs.entity_types")}` });

  const app = useNuxtApp();
  const preferences = useViewPreferences();
  const auth = useAuthContext();
  const confirm = useConfirm();
  const { activeDialog, openDialog, closeDialog, registerOpenDialogCallback } = useDialog();
  const entityTypeStore = useEntityTypeStore();

  const entityTypes = computed(() => entityTypeStore.allTypes);
  const reloadFailed = ref(false);
  const reloading = ref(false);
  let active = true;
  onScopeDispose(() => (active = false));

  function operationScope() {
    const tenant = preferences.value.collectionId;
    const session = auth.sessionVersion;
    return {
      isCurrent: () => active && tenant === preferences.value.collectionId && session === auth.sessionVersion,
      client: () => app.runWithContext(() => useUserApi(tenant)),
    };
  }

  async function reloadTypes(isCurrent = operationScope().isCurrent) {
    if (!isCurrent()) return;
    const attempt = ++refreshVersion;
    reloading.value = true;
    try {
      await entityTypeStore.refresh();
      if (isCurrent() && attempt === refreshVersion) reloadFailed.value = false;
    } catch {
      if (isCurrent() && attempt === refreshVersion) reloadFailed.value = true;
    } finally {
      if (isCurrent() && attempt === refreshVersion) reloading.value = false;
    }
  }

  let refreshVersion = 0;
  const edits = reactive(new Map<string, symbol>());
  const deletions = reactive(new Map<string, symbol>());
  watch(
    [() => preferences.value.collectionId, () => auth.sessionVersion],
    () => {
      refreshVersion++;
      reloadFailed.value = false;
      reloading.value = false;
      pendingCreate.value = null;
      edits.clear();
      deletions.clear();
      closeDialog(DialogID.CreateEntityType);
      closeDialog(DialogID.UpdateEntityType);
    },
    { flush: "sync" }
  );

  // Create form
  const createForm = reactive({
    name: "",
    icon: "",
    color: "",
    isLocation: false,
  });
  const createTemplate = ref<EntityTemplateSummary | null>(null);
  const createVersion = ref(0);
  const pendingCreate = ref<number | null>(null);

  function resetCreateForm() {
    createVersion.value++;
    createForm.name = "";
    createForm.icon = "";
    createForm.color = "";
    createForm.isLocation = false;
    createTemplate.value = null;
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.CreateEntityType, resetCreateForm);
    onUnmounted(cleanup);
  });

  async function create() {
    const attempt = createVersion.value;
    if (pendingCreate.value === attempt) return;
    if (!createForm.name.trim()) {
      toast.error(t("components.entityTypes.toasts.name_required"));
      return;
    }

    const payload = {
      name: createForm.name,
      icon: createForm.icon,
      color: createForm.color,
      isLocation: createForm.isLocation,
      ...(!createForm.isLocation && createTemplate.value?.id ? { defaultTemplateId: createTemplate.value.id } : {}),
    } as EntityTypeCreate;

    const scope = operationScope();
    pendingCreate.value = attempt;
    try {
      const client = await scope.client();
      if (!scope.isCurrent() || createVersion.value !== attempt || activeDialog.value !== DialogID.CreateEntityType)
        return;
      const { error } = await client.entityTypes.create(payload);
      if (!scope.isCurrent()) return;
      if (error) {
        toast.error(t("components.entityTypes.toasts.create_failed"));
        return;
      }
      toast.success(t("components.entityTypes.toasts.create_success"));
      if (createVersion.value === attempt && activeDialog.value === DialogID.CreateEntityType) {
        closeDialog(DialogID.CreateEntityType);
      }
      await reloadTypes(scope.isCurrent);
    } catch {
      if (scope.isCurrent()) toast.error(t("components.entityTypes.toasts.create_failed"));
    } finally {
      if (pendingCreate.value === attempt) pendingCreate.value = null;
    }
  }

  // Update form
  const updateForm = reactive({
    id: "",
    name: "",
    icon: "",
    color: "",
    isLocation: false,
    originalIsItem: false,
  });
  const updateTemplate = ref<EntityTemplateSummary | null>(null);
  let editVersion = 0;

  function openEdit(et: EntityTypeSummary) {
    editVersion++;
    updateForm.id = et.id;
    updateForm.name = et.name;
    updateForm.icon = et.icon ?? "";
    updateForm.color = et.color ?? "";
    updateForm.isLocation = et.isLocation;
    updateForm.originalIsItem = !et.isLocation;
    updateTemplate.value =
      !et.isLocation && et.defaultTemplate
        ? ({
            id: et.defaultTemplate.id,
            name: et.defaultTemplate.name,
            description: et.defaultTemplate.description,
          } as EntityTemplateSummary)
        : null;
    openDialog(DialogID.UpdateEntityType);
  }

  async function update() {
    const id = updateForm.id;
    if (edits.has(id)) return;
    if (!updateForm.name.trim()) {
      toast.error(t("components.entityTypes.toasts.name_required"));
      return;
    }

    const payload = {
      id,
      name: updateForm.name,
      icon: updateForm.icon,
      color: updateForm.color,
      isLocation: updateForm.isLocation,
      ...(!updateForm.isLocation && updateTemplate.value?.id ? { defaultTemplateId: updateTemplate.value.id } : {}),
    } as EntityTypeUpdate;

    const version = editVersion;
    const attempt = Symbol();
    const scope = operationScope();
    const isOpen = () => editVersion === version && activeDialog.value === DialogID.UpdateEntityType;
    edits.set(id, attempt);
    try {
      if (updateForm.originalIsItem && payload.isLocation) {
        const { isCanceled } = await confirm.open({
          title: t("confirm.convert_to_location_type"),
          message: t("components.entityTypes.confirm.convert_item_to_location"),
          tone: "destructive",
        });
        if (isCanceled || !scope.isCurrent() || !isOpen()) return;
      }
      const client = await scope.client();
      if (!scope.isCurrent() || !isOpen()) return;
      const { error } = await client.entityTypes.update(id, payload);
      if (!scope.isCurrent()) return;
      if (error) {
        toast.error(t("components.entityTypes.toasts.update_failed"));
        return;
      }
      toast.success(t("components.entityTypes.toasts.update_success"));
      if (isOpen()) closeDialog(DialogID.UpdateEntityType);
      await reloadTypes(scope.isCurrent);
    } catch {
      if (scope.isCurrent()) toast.error(t("components.entityTypes.toasts.update_failed"));
    } finally {
      if (edits.get(id) === attempt) edits.delete(id);
    }
  }

  async function deleteEntityType(et: EntityTypeSummary) {
    const { id, name } = et;
    if (deletions.has(id)) return;
    const scope = operationScope();
    const attempt = Symbol();
    deletions.set(id, attempt);
    try {
      const { isCanceled } = await confirm.open({
        title: t("confirm.delete_entity_type"),
        message: t("components.entityTypes.confirm.delete_entity_type", { name }),
        tone: "destructive",
      });
      if (isCanceled || !scope.isCurrent()) return;

      const client = await scope.client();
      if (!scope.isCurrent()) return;
      const { error } = await client.entityTypes.delete(id);
      if (!scope.isCurrent()) return;
      if (error) {
        toast.error(t("components.entityTypes.toasts.delete_confirm_failed"));
        return;
      }
      toast.success(t("components.entityTypes.toasts.delete_success"));
      await reloadTypes(scope.isCurrent);
    } catch {
      if (scope.isCurrent()) toast.error(t("components.entityTypes.toasts.delete_confirm_failed"));
    } finally {
      if (deletions.get(id) === attempt) deletions.delete(id);
    }
  }
</script>

<template>
  <div>
    <!-- Create Dialog -->
    <Dialog :dialog-id="DialogID.CreateEntityType">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ t("components.entityTypes.create_dialog.title") }}</DialogTitle>
        </DialogHeader>
        <form class="flex flex-col gap-3" @submit.prevent="create">
          <FormTextField
            v-model="createForm.name"
            :autofocus="true"
            :label="t('components.entityTypes.create_dialog.name_label')"
            :max-length="255"
            :min-length="1"
          />
          <FormCheckbox
            v-model="createForm.isLocation"
            :label="t('components.entityTypes.create_dialog.is_container_location_type_label')"
          />
          <ColorSelector
            v-model="createForm.color"
            :label="t('components.entityTypes.create_dialog.color_label')"
            :show-hex="true"
          />
          <IconSelector v-model="createForm.icon" :label="t('components.entityTypes.create_dialog.icon_label')" />
          <TemplateSelector v-if="!createForm.isLocation" v-model="createTemplate" />

          <DialogFooter>
            <Button v-write-guard type="submit" :disabled="pendingCreate === createVersion">
              {{ t("components.entityTypes.create_dialog.button") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <!-- Update Dialog -->
    <Dialog :dialog-id="DialogID.UpdateEntityType">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ t("components.entityTypes.update_dialog.title") }}</DialogTitle>
        </DialogHeader>
        <form class="flex flex-col gap-3" @submit.prevent="update">
          <FormTextField
            v-model="updateForm.name"
            :autofocus="true"
            :label="t('components.entityTypes.update_dialog.name_label')"
            :max-length="255"
            :min-length="1"
          />
          <FormCheckbox
            v-model="updateForm.isLocation"
            :label="t('components.entityTypes.update_dialog.is_container_location_type_label')"
          />
          <ColorSelector
            v-model="updateForm.color"
            :label="t('components.entityTypes.update_dialog.color_label')"
            :show-hex="true"
          />
          <IconSelector v-model="updateForm.icon" :label="t('components.entityTypes.update_dialog.icon_label')" />
          <TemplateSelector v-if="!updateForm.isLocation" v-model="updateTemplate" />

          <DialogFooter>
            <Button v-write-guard type="submit" :disabled="edits.has(updateForm.id)">
              {{ t("components.entityTypes.update_dialog.button") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <!-- Page Content -->
    <AppPageHeader :level="2" :title="t('components.entityTypes.page.title')">
      <template #actions>
        <Button v-write-guard @click="openDialog(DialogID.CreateEntityType)">
          <MdiPlus />
          {{ t("components.entityTypes.page.create") }}
        </Button>
      </template>
    </AppPageHeader>

    <div v-if="reloadFailed" class="mb-3 flex items-center justify-between gap-2" role="alert">
      <p>{{ t("components.entityTypes.toasts.refresh_failed") }}</p>
      <Button variant="outline" :disabled="reloading" @click="reloadTypes()">{{ t("global.retry") }}</Button>
    </div>

    <div v-if="entityTypes && entityTypes.length > 0" class="flex flex-col gap-2">
      <Card v-for="et in entityTypes" :key="et.id" class="p-4">
        <div class="flex items-center gap-3">
          <div
            class="flex size-10 shrink-0 items-center justify-center rounded-full"
            :style="
              et.color
                ? { backgroundColor: et.color, color: getContrastTextColor(et.color) }
                : { backgroundColor: 'hsl(var(--accent))', color: 'hsl(var(--accent-foreground))' }
            "
          >
            <component :is="getIconComponent(et.icon, MdiMapMarker)" v-if="et.isLocation" class="size-5" />
            <component :is="getIconComponent(et.icon, MdiPackageVariant)" v-else class="size-5" />
          </div>

          <div class="mr-auto min-w-0">
            <div class="flex items-center gap-2">
              <span class="font-medium">{{ et.name }}</span>
              <Badge v-if="et.isLocation" variant="secondary" class="text-xs">
                {{ t("components.entityTypes.card.badge_container") }}
              </Badge>
            </div>
            <p v-if="et.defaultTemplate && !et.isLocation" class="text-xs text-muted-foreground">
              {{ t("components.entityTypes.card.default_template", { name: et.defaultTemplate.name }) }}
            </p>
          </div>

          <TooltipProvider :delay-duration="0">
            <div class="flex gap-1">
              <Tooltip>
                <TooltipTrigger as-child>
                  <Button
                    v-write-guard
                    variant="ghost"
                    size="icon"
                    class="size-8"
                    :aria-label="$t('global.edit')"
                    @click="openEdit(et)"
                  >
                    <MdiPencil class="size-4" />
                  </Button>
                </TooltipTrigger>
                <TooltipContent>{{ t("components.entityTypes.card.tooltip.edit") }}</TooltipContent>
              </Tooltip>
              <Tooltip>
                <TooltipTrigger as-child>
                  <Button
                    v-write-guard
                    variant="ghost"
                    size="icon"
                    class="size-8 text-destructive"
                    :aria-label="$t('global.delete')"
                    :disabled="deletions.has(et.id)"
                    @click="deleteEntityType(et)"
                  >
                    <MdiDelete class="size-4" />
                  </Button>
                </TooltipTrigger>
                <TooltipContent>{{ t("components.entityTypes.card.tooltip.delete") }}</TooltipContent>
              </Tooltip>
            </div>
          </TooltipProvider>
        </div>
      </Card>
    </div>

    <div v-else class="flex flex-col items-center justify-center py-12 text-center">
      <p class="mb-4 text-muted-foreground">{{ t("components.entityTypes.page.empty_title") }}</p>
      <Button v-write-guard @click="openDialog(DialogID.CreateEntityType)">
        <MdiPlus class="mr-2" />
        {{ t("components.entityTypes.page.empty_button") }}
      </Button>
    </div>
  </div>
</template>
