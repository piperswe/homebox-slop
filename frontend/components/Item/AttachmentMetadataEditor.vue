<script setup lang="ts">
  import FormTextField from "~/components/Form/TextField.vue";
  import ItemAttachmentCategoryPicker from "~/components/Item/AttachmentCategoryPicker.vue";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Checkbox } from "~/components/ui/checkbox";
  import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
  } from "~/components/ui/dialog";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import type { ItemAttachment } from "~/lib/api/types/data-contracts";
  import {
    builtinAttachmentCategories,
    type AttachmentCatalog,
    type AttachmentDetails,
    type AttachmentEdit,
    type AttachmentTarget,
  } from "~/lib/attachments/organization";

  const props = defineProps<{ entityId: string; attachment?: ItemAttachment }>();
  const emit = defineEmits<{ updated: [attachments: ItemAttachment[]] }>();
  const api = useUserApi();
  const { activeDialog, closeDialog } = useDialog();
  const { t } = useI18n();
  const draft = ref<AttachmentDetails>();
  const category = ref("");
  const catalog = shallowRef<AttachmentCatalog>();
  const busy = ref(false);
  const error = ref("");
  const metadata = reactive<Record<string, string | number | null>>({});
  const targets = ref<AttachmentTarget[]>([]);
  let operation = 0;

  watch(
    [() => props.attachment, activeDialog],
    async ([attachment, dialog]) => {
      const ticket = ++operation;
      draft.value = undefined;
      error.value = "";
      if (!attachment || dialog !== DialogID.AttachmentEdit) return;
      const result = await api.items.attachments.details(props.entityId, attachment.id);
      if (ticket !== operation) return;
      if (result.error) {
        error.value = t("items.toast.failed_update_attachment");
        return;
      }
      draft.value = result.data;
      category.value = attachment.customCategoryId ?? attachment.type;
      for (const key of Object.keys(metadata)) Reflect.deleteProperty(metadata, key);
      Object.assign(metadata, result.data.metadata ?? {});
      targets.value = (result.data.targets ?? []).map(target => ({ ...target }));
    },
    { immediate: true }
  );

  const categoryGroup = computed(
    () =>
      (catalog.value?.builtins ?? builtinAttachmentCategories).find(row => row.id === category.value)?.group ??
      catalog.value?.custom.find(row => row.id === category.value)?.catalog_group
  );
  const primaryFields = computed(
    () =>
      Object.entries(
        Object.assign(
          {},
          ...(catalog.value?.profiles ?? [])
            .filter(
              profile =>
                profile.id === "general" ||
                profile.id === categoryGroup.value ||
                (profile.id === "diagnostic" && ["backup", "configuration", "diagnostic_data"].includes(category.value))
            )
            .map(profile => profile.fields)
        )
      ) as [string, string][]
  );
  const otherFields = computed(
    () =>
      Object.entries(Object.assign({}, ...(catalog.value?.profiles ?? []).map(profile => profile.fields))).filter(
        ([key]) => !primaryFields.value.some(([field]) => field === key)
      ) as [string, string][]
  );

  function fieldValue(event: Event, kind: string): string | number | null {
    const value = (event.target as HTMLInputElement).value;
    return value === "" ? null : kind === "number" ? Number(value) : value;
  }

  async function save() {
    if (!draft.value || !props.attachment || busy.value) return;
    const ticket = operation;
    const entity = props.entityId;
    const original = props.attachment;
    const value = draft.value;
    error.value = "";
    busy.value = true;
    try {
      const body: AttachmentEdit = {
        expectedRevision: value.revision,
        ...(value.title !== original.title ? { title: value.title } : {}),
        ...(value.primary !== original.primary ? { primary: value.primary } : {}),
        description: value.description || null,
        date: value.date || null,
        dateKind: value.dateKind || null,
        version: value.version || null,
        metadata: { ...metadata },
        targets: targets.value,
      };
      if (category.value !== (original.customCategoryId ?? original.type)) {
        if (builtinAttachmentCategories.some(row => row.id === category.value)) body.type = category.value;
        else body.customCategoryId = category.value;
      }
      const result = await api.items.attachments.editDetails(entity, original.id, body);
      if (ticket !== operation) return;
      if (result.error) {
        error.value = t(
          result.status === 409 ? "attachment_catalog.save_conflict" : "items.toast.failed_update_attachment"
        );
        return;
      }
      const refreshed = await api.items.get(entity);
      if (ticket !== operation) return;
      if (!refreshed.error) emit("updated", refreshed.data.attachments);
      closeDialog(DialogID.AttachmentEdit);
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <Dialog :dialog-id="DialogID.AttachmentEdit">
    <DialogContent class="max-h-[90svh] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>{{ $t("items.edit.edit_attachment_dialog.title") }}</DialogTitle>
        <DialogDescription>{{ draft?.filename ?? $t("attachment_catalog.filename_unknown") }}</DialogDescription>
      </DialogHeader>
      <p v-if="error" role="alert">{{ error }}</p>
      <template v-if="draft">
        <FormTextField v-model="draft.title" :label="$t('items.edit.edit_attachment_dialog.attachment_title')" />
        <ItemAttachmentCategoryPicker v-model="category" @catalog="catalog = $event" />
        <p v-if="attachment?.type === 'photo' && category !== 'photo'" class="text-sm text-muted-foreground">
          {{ $t("attachment_catalog.category_changed") }}
        </p>
        <Label v-if="category === 'photo'" class="flex items-center gap-2">
          <Checkbox v-model="draft.primary" />{{ $t("items.edit.edit_attachment_dialog.primary_photo") }}
        </Label>
        <Label class="grid gap-1"
          >{{ $t("attachment_catalog.description") }}
          <textarea v-model="draft.description" maxlength="4000" rows="3" class="rounded border bg-background p-2" />
        </Label>
        <div class="grid gap-2 sm:grid-cols-2">
          <Label class="grid gap-1"
            >{{ $t("attachment_catalog.document_date") }}
            <Input v-model="draft.date" type="date" />
          </Label>
          <Label class="grid gap-1"
            >{{ $t("attachment_catalog.date_kind") }}
            <select v-model="draft.dateKind" class="rounded border bg-background p-2">
              <option value=""></option>
              <option v-for="kind in catalog?.dateKinds" :key="kind" :value="kind">
                {{ $t(`attachment_catalog.date_kinds.${kind}`) }}
              </option>
            </select>
          </Label>
        </div>
        <FormTextField v-model="draft.version" :label="$t('attachment_catalog.version')" maxlength="128" />
        <div class="grid gap-2">
          <Label v-for="[key, kind] in primaryFields" :key="key" class="grid gap-1">
            {{ $t(`attachment_catalog.fields.${key}`) }}
            <input
              :value="metadata[key] ?? ''"
              :type="kind === 'currency' ? 'text' : kind"
              class="rounded border bg-background p-2"
              @input="metadata[key] = fieldValue($event, kind)"
            />
          </Label>
        </div>
        <details class="space-y-2">
          <summary>{{ $t("attachment_catalog.additional_details") }}</summary>
          <Label v-for="[key, kind] in otherFields" :key="key" class="grid gap-1">
            {{ $t(`attachment_catalog.fields.${key}`) }}
            <input
              :value="metadata[key] ?? ''"
              :type="kind === 'currency' ? 'text' : kind"
              class="rounded border bg-background p-2"
              @input="metadata[key] = fieldValue($event, kind)"
            />
          </Label>
        </details>
        <fieldset class="space-y-2 rounded border p-2">
          <legend>{{ $t("attachment_catalog.compatibility") }}</legend>
          <div v-for="(target, index) in targets" :key="index" class="grid gap-2 rounded border p-2">
            <Label
              v-for="[field, values] in [
                ['platform', catalog?.platforms],
                ['os', catalog?.operatingSystems],
                ['architecture', catalog?.architectures],
              ] as const"
              :key="field"
              class="grid gap-1"
            >
              {{ $t(`attachment_catalog.${field}`) }}
              <select v-model="target[field]" class="rounded border bg-background p-2">
                <option value=""></option>
                <option v-for="option in values" :key="option" :value="option">{{ option }}</option>
              </select>
              <Input
                v-if="target[field] === 'other'"
                v-model="target[`${field}Other`]"
                :aria-label="$t(`attachment_catalog.${field}`)"
              />
            </Label>
            <FormTextField v-model="target.osVersion" :label="$t('attachment_catalog.os_version')" />
            <FormTextField v-model="target.deviceModel" :label="$t('attachment_catalog.fields.model')" />
            <FormTextField
              v-model="target.hardwareRevision"
              :label="$t('attachment_catalog.fields.hardwareRevision')"
            />
            <Label class="grid gap-1"
              >{{ $t("attachment_catalog.device_ids") }}
              <input
                :value="target.deviceIds?.join(', ') ?? ''"
                class="rounded border bg-background p-2"
                @change="
                  target.deviceIds = ($event.target as HTMLInputElement).value
                    .split(',')
                    .map(value => value.trim())
                    .filter(Boolean)
                "
              />
            </Label>
            <Button type="button" size="sm" variant="outline" @click="targets.splice(index, 1)">{{
              $t("attachment_catalog.remove_target")
            }}</Button>
          </div>
          <Button
            type="button"
            size="sm"
            variant="outline"
            :disabled="targets.length >= 64"
            @click="targets.push({})"
            >{{ $t("attachment_catalog.add_target") }}</Button
          >
        </fieldset>
        <DialogFooter>
          <Button v-write-guard :disabled="busy" @click="save">{{ $t("global.update") }}</Button>
        </DialogFooter>
      </template>
    </DialogContent>
  </Dialog>
</template>
