<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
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
  const replacing = ref(false);
  const replacementFile = shallowRef<File>();
  const decisions = reactive<Record<string, "keep" | "clear" | "">>({});
  const replacementFields = computed(() => {
    const value = baseline.value;
    if (!value) return [];
    return [
      ...(["version", "date", "dateKind"] as const).filter(key => value[key]),
      ...["checksum", "checksumAlgorithm", "releaseDate", "captureDate"].filter(key => value.metadata?.[key]),
      ...(value.targets?.length ? ["targets"] : []),
    ];
  });
  let operation = 0;
  const reload = ref(0);
  const preferences = useViewPreferences();
  const auth = useAuthContext();
  const baseline = shallowRef<AttachmentDetails>();
  const conflict = ref(false);
  const refreshFailed = ref(false);
  watch(
    [() => preferences.value.collectionId, () => auth.sessionVersion, () => props.entityId],
    () => {
      operation++;
      closeDialog(DialogID.AttachmentEdit);
    },
    { flush: "sync" }
  );
  onBeforeUnmount(() => operation++);

  function useDetails(value: AttachmentDetails) {
    draft.value = { ...value };
    baseline.value = { ...value };
    category.value = value.customCategoryId ?? value.type ?? props.attachment?.type ?? "";
    for (const key of Object.keys(metadata)) Reflect.deleteProperty(metadata, key);
    Object.assign(metadata, value.metadata ?? {});
    targets.value = (value.targets ?? []).map(target => ({ ...target }));
  }

  watch(
    [() => props.attachment?.id, activeDialog, reload],
    async ([attachmentId, dialog]) => {
      const ticket = ++operation;
      draft.value = undefined;
      baseline.value = undefined;
      busy.value = false;
      refreshFailed.value = false;
      replacing.value = false;
      replacementFile.value = undefined;
      for (const key of Object.keys(decisions)) Reflect.deleteProperty(decisions, key);
      error.value = "";
      conflict.value = false;
      if (!attachmentId || dialog !== DialogID.AttachmentEdit) return;
      const result = await api.items.attachments.details(props.entityId, attachmentId).catch(() => null);
      if (ticket !== operation) return;
      if (!result || result.error) {
        error.value = t("attachment_catalog.load_failed");
        return;
      }
      useDetails(result.data);
    },
    { immediate: true, flush: "sync" }
  );

  const categoryGroup = computed(
    () =>
      (catalog.value?.builtins ?? builtinAttachmentCategories).find(row => row.id === category.value)?.group ??
      catalog.value?.custom.find(row => row.id === category.value)?.group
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
    return value === "" ? null : kind === "number" && Number.isFinite(Number(value)) ? Number(value) : value;
  }

  async function finishSaved(entity: string, ticket: number) {
    const response = await api.items.getLive(entity).catch(() => null);
    if (ticket !== operation) return;
    if (!response || response.error) {
      refreshFailed.value = true;
      error.value = t("attachment_catalog.refresh_after_save_failed");
      return;
    }
    emit("updated", response.data.attachments);
    closeDialog(DialogID.AttachmentEdit);
  }

  async function retryRefresh() {
    if (busy.value) return;
    busy.value = true;
    const ticket = operation;
    try {
      await finishSaved(props.entityId, ticket);
    } finally {
      if (ticket === operation) busy.value = false;
    }
  }

  async function replaceFile() {
    const attachment = baseline.value;
    const file = replacementFile.value;
    if (!attachment || !file || busy.value || replacementFields.value.some(key => !decisions[key])) return;
    const ticket = operation;
    const entity = props.entityId;
    busy.value = true;
    error.value = "";
    try {
      const result = await api.items.attachments.replace(entity, attachment.id, file, {
        filename: file.name,
        expectedRevision: attachment.revision,
        decisions: Object.fromEntries(
          Object.entries(decisions).filter((entry): entry is [string, "keep" | "clear"] => !!entry[1])
        ),
      });
      if (ticket !== operation) return;
      if (result.error) {
        const current = (result.data as { revision?: number } | undefined)?.revision;
        conflict.value = result.status === 409 && current !== undefined && current !== attachment.revision;
        error.value = t(
          conflict.value
            ? "attachment_catalog.save_conflict"
            : result.status === 409
              ? "attachment_catalog.replacement_conflict"
              : "items.toast.failed_update_attachment"
        );
        return;
      }
      replacing.value = false;
      replacementFile.value = undefined;
      await finishSaved(entity, ticket);
    } catch {
      if (ticket === operation) error.value = t("items.toast.failed_update_attachment");
    } finally {
      if (ticket === operation) busy.value = false;
    }
  }

  async function save() {
    if (!draft.value || !props.attachment || busy.value) return;
    const ticket = operation;
    const entity = props.entityId;
    const original = baseline.value;
    if (!original) return;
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
        targets: targets.value.map(target => ({
          ...target,
          platformOther: target.platform === "other" ? target.platformOther : undefined,
          osOther: target.os === "other" ? target.osOther : undefined,
          architectureOther: target.architecture === "other" ? target.architectureOther : undefined,
        })),
      };
      if (category.value !== (original.customCategoryId ?? original.type)) {
        if (builtinAttachmentCategories.some(row => row.id === category.value)) body.type = category.value;
        else body.customCategoryId = category.value;
      }
      const result = await api.items.attachments.editDetails(entity, original.id, body);
      if (ticket !== operation) return;
      if (result.error) {
        conflict.value = result.status === 409;
        error.value = t(
          result.status === 409 ? "attachment_catalog.save_conflict" : "items.toast.failed_update_attachment"
        );
        return;
      }
      useDetails(result.data);
      await finishSaved(entity, ticket);
    } catch {
      if (ticket === operation) error.value = t("items.toast.failed_update_attachment");
    } finally {
      if (ticket === operation) busy.value = false;
    }
  }
</script>

<template>
  <Dialog :dialog-id="DialogID.AttachmentEdit">
    <DialogContent class="max-h-[90svh] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>{{ $t("items.edit.edit_attachment_dialog.title") }}</DialogTitle>
        <DialogDescription>{{
          attachment?.mimeType === "link/url"
            ? draft?.title
            : (draft?.filename ?? $t("attachment_catalog.filename_unknown"))
        }}</DialogDescription>
      </DialogHeader>
      <p v-if="error" role="alert">{{ error }}</p>
      <Button v-if="refreshFailed" type="button" variant="outline" :disabled="busy" @click="retryRefresh">{{
        $t("global.retry")
      }}</Button>
      <Button v-else-if="conflict || (error && !draft)" type="button" variant="outline" @click="reload++">{{
        $t("attachment_catalog.reload")
      }}</Button>
      <form v-if="!refreshFailed && draft && replacing" class="grid gap-3" @submit.prevent="replaceFile">
        <p>{{ $t("attachment_catalog.replace_info") }}</p>
        <Label class="grid gap-1"
          >{{ $t("attachment_catalog.replacement_file") }}
          <Input type="file" required @change="replacementFile = ($event.target as HTMLInputElement).files?.[0]" />
        </Label>
        <Label v-for="key in replacementFields" :key="key" class="grid gap-1">
          {{ $t(`attachment_catalog.replacement_fields.${key}`) }}
          <FormSelect
            v-model="decisions[key]"
            required
            :options="[
              { value: '', label: $t('attachment_catalog.choose_replacement_action'), disabled: true },
              { value: 'keep', label: $t('attachment_catalog.keep_field') },
              { value: 'clear', label: $t('attachment_catalog.clear_field') },
            ]"
          />
        </Label>
        <DialogFooter>
          <Button type="button" variant="outline" :disabled="busy" @click="replacing = false">{{
            $t("global.cancel")
          }}</Button>
          <Button v-write-guard type="submit" :disabled="busy || !replacementFile">{{
            $t("attachment_catalog.replace_file")
          }}</Button>
        </DialogFooter>
      </form>
      <template v-else-if="draft && !refreshFailed">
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
          <textarea v-model="draft.description" maxlength="4000" rows="3" class="form-field" />
        </Label>
        <div class="grid gap-2 sm:grid-cols-2">
          <Label class="grid gap-1"
            >{{ $t("attachment_catalog.document_date") }}
            <Input v-model="draft.date" type="date" />
          </Label>
          <Label class="grid gap-1"
            >{{ $t("attachment_catalog.date_kind") }}
            <FormSelect
              v-model="draft.dateKind"
              :options="[
                { value: '', label: '' },
                ...(catalog?.dateKinds ?? []).map(kind => ({
                  value: kind,
                  label: $t(`attachment_catalog.date_kinds.${kind}`),
                })),
              ]"
            />
          </Label>
        </div>
        <FormTextField v-model="draft.version" :label="$t('attachment_catalog.version')" maxlength="128" />
        <div class="grid gap-2">
          <Label v-for="[key, kind] in primaryFields" :key="key" class="grid gap-1">
            {{ $t(`attachment_catalog.fields.${key}`) }}
            <input
              :value="metadata[key] ?? ''"
              :type="kind === 'currency' ? 'text' : kind"
              class="form-field"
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
              class="form-field"
              @input="metadata[key] = fieldValue($event, kind)"
            />
          </Label>
        </details>
        <fieldset class="space-y-2 rounded border p-2">
          <legend>{{ $t("attachment_catalog.compatibility") }}</legend>
          <div v-for="(target, index) in targets" :key="index" class="grid gap-2 rounded border p-2">
            <div
              v-for="[field, values] in [
                ['platform', catalog?.platforms],
                ['os', catalog?.operatingSystems],
                ['architecture', catalog?.architectures],
              ] as const"
              :key="field"
              class="grid gap-1"
            >
              <Label :for="`target-${index}-${field}`">{{ $t(`attachment_catalog.${field}`) }}</Label>
              <FormSelect
                :id="`target-${index}-${field}`"
                v-model="target[field]"
                :options="[
                  { value: '', label: '' },
                  ...(values ?? []).map(option => ({
                    value: option,
                    label: $t(`attachment_catalog.target_values.${option}`),
                  })),
                ]"
              />
              <Input
                v-if="target[field] === 'other'"
                v-model="target[`${field}Other`]"
                :aria-label="$t(`attachment_catalog.${field}`)"
              />
            </div>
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
                class="form-field"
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
          <Button
            v-if="attachment?.mimeType !== 'link/url'"
            v-write-guard
            type="button"
            variant="outline"
            :disabled="busy"
            @click="
              replacementFields.forEach(key => (decisions[key] ??= ''));
              replacing = true;
            "
            >{{ $t("attachment_catalog.replace_file") }}</Button
          >
          <Button v-write-guard :disabled="busy" @click="save">{{ $t("global.update") }}</Button>
        </DialogFooter>
      </template>
    </DialogContent>
  </Dialog>
</template>
