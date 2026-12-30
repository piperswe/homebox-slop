<template>
  <BaseModal :dialog-id="DialogID.CreateTag" :title="$t('components.tag.create_modal.title')">
    <form class="flex min-w-0 flex-col gap-2" @submit.prevent="create()">
      <FormTextField
        v-model="form.name"
        :trigger-focus="focused"
        :autofocus="true"
        :label="$t('components.tag.create_modal.tag_name')"
        :max-length="255"
        :min-length="1"
        :required="true"
      />
      <SameNameNote :name="form.name" :siblings="siblings" />
      <FormTextArea
        v-model="form.description"
        :label="$t('components.tag.create_modal.tag_description')"
        :max-length="1000"
      />
      <TagSingleSelector
        v-model="form.parentTag"
        :tags="availableTags"
        :name="$t('components.tag.create_modal.tag_parent')"
      />
      <ColorSelector v-model="form.color" :label="$t('components.tag.create_modal.tag_color')" :show-hex="true" />
      <IconSelector v-model="form.icon" :label="$t('components.tag.create_modal.tag_icon')" />
      <TagVehicleField v-model="form.isVehicle" />
      <div class="mt-4 flex flex-row-reverse">
        <ButtonGroup>
          <Button :disabled="loading" type="submit">{{ $t("global.add") }}</Button>
          <Button variant="outline" :disabled="loading" type="button" @click="create(false)">
            {{ $t("global.create_and_add") }}
          </Button>
        </ButtonGroup>
      </div>
    </form>
  </BaseModal>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { toast } from "@/components/ui/sonner";
  import BaseModal from "@/components/App/CreateModal.vue";
  import { useDialog, useDialogHotkey } from "~/components/ui/dialog-provider";
  import ColorSelector from "@/components/Form/ColorSelector.vue";
  import IconSelector from "@/components/Form/IconSelector.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import SameNameNote from "~/components/Form/SameNameNote.vue";
  import { tagParentId } from "~~/lib/hierarchy-ui";
  import { Button, ButtonGroup } from "~/components/ui/button";
  import TagSingleSelector from "~/components/Tag/SingleSelector.vue";
  import TagVehicleField from "~/components/Tag/VehicleField.vue";
  import type { TagOut } from "~~/lib/api/types/data-contracts";
  import { utf8Length } from "~/lib/utils";
  import { useTagStore } from "~/stores/tags";

  const { t } = useI18n();

  const { activeDialog, closeDialog, registerOpenDialogCallback } = useDialog();
  const tagStore = useTagStore();

  useDialogHotkey(DialogID.CreateTag, { code: "Digit3", shift: true });

  const loading = ref(false);
  const focused = ref(false);
  let opening = 0;
  const form = reactive({
    name: "",
    description: "",
    color: "",
    icon: "",
    parentTag: null as TagOut | null,
    isVehicle: false,
  });

  onMounted(async () => {
    await tagStore.ensureAllTagsFetched();
  });

  const availableTags = computed(() => {
    return tagStore.tags;
  });

  const siblings = computed(() =>
    availableTags.value.filter(tag => tagParentId(tag.parentId) === (form.parentTag?.id ?? null))
  );

  function reset() {
    form.name = "";
    form.description = "";
    form.color = "";
    form.icon = "";
    form.parentTag = null;
    form.isVehicle = false;
    focused.value = false;
    loading.value = false;
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.CreateTag, () => {
      opening++;
      reset();
      focused.value = true;
    });
    onUnmounted(cleanup);
  });

  const api = useUserApi();
  const { shift } = useMagicKeys();

  async function create(close = true) {
    if (loading.value) {
      toast.error(t("components.tag.create_modal.toast.already_creating"));
      return;
    }
    const name = form.name.trim();
    if (!name) return;
    if (utf8Length(name) > 255) {
      toast.error(t("components.tag.selector.name_too_long"));
      return;
    }

    const generation = opening;
    loading.value = true;

    if (shift?.value) close = false;

    const { error, data } = await api.tags.create({
      name,
      description: form.description,
      color: form.color,
      icon: form.icon,
      parentId: form.parentTag?.id,
      isVehicle: form.isVehicle,
    });

    if (opening !== generation || activeDialog.value !== DialogID.CreateTag) return;
    if (error) {
      toast.error(t("components.tag.create_modal.toast.create_failed"));
      loading.value = false;
      return;
    }

    toast.success(t("components.tag.create_modal.toast.create_success"));
    reset();

    if (close) {
      closeDialog(DialogID.CreateTag);
      await navigateTo(`/tag/${data.id}`);
    }
  }
</script>
