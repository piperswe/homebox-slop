<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiPencil from "~icons/mdi/pencil";
  import MdiDelete from "~icons/mdi/delete";
  import MdiPlus from "~icons/mdi/plus";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { Card } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
  import { Separator } from "@/components/ui/separator";
  import { Switch } from "@/components/ui/switch";
  import { Label } from "@/components/ui/label";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import AppMoreActions from "~/components/App/MoreActions.vue";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import DetailStatus from "~/components/Detail/Status.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import Markdown from "~/components/global/Markdown.vue";
  import LocationSelector from "~/components/Location/Selector.vue";
  import TagSelector from "~/components/Tag/Selector.vue";
  import { parseDateOnly } from "~/lib/datelib/dateOnly";
  import { fieldCalendarDay } from "~/lib/custom-fields";
  import { fieldLengthIssue } from "~/components/Form/field-length";
  import { templateQuantity } from "~/lib/template-input";
  import { canonicalRecordId } from "~~/lib/record-state";
  import { useTagStore } from "~/stores/tags";
  import type { EntityOut, EntityTemplateOut, TemplateField } from "~~/lib/api/types/data-contracts";

  definePageMeta({
    middleware: ["auth"],
  });

  const { activeDialog, openDialog, closeDialog } = useDialog();
  const route = useRoute();
  const confirm = useConfirm();

  const tagStore = useTagStore();
  const tags = computed(() => tagStore.tags);

  const templateId = computed(() => canonicalRecordId(route.params.id as string));

  const { t } = useI18n();

  const nuxt = useNuxtApp();
  const auth = useAuthContext();
  const preferences = useViewPreferences();

  // Everything here belongs to one collection, session and template. The collection
  // can change under the page, so each request names the one it is for.
  const collection = computed(() => preferences.value.collectionId ?? auth.user?.defaultGroupId ?? null);
  const scopeKey = computed(
    () => `template-detail:${JSON.stringify([auth.sessionVersion, collection.value, templateId.value])}`
  );
  let mounted = true;
  onBeforeUnmount(() => (mounted = false));
  function capture() {
    const key = scopeKey.value;
    const group = collection.value;
    return {
      key,
      id: templateId.value,
      current: () => mounted && scopeKey.value === key,
      client: () => nuxt.runWithContext(() => useUserApi(group)),
    };
  }

  const isTemplate = (data: EntityTemplateOut | null | undefined, id: string) =>
    data?.id === id && Array.isArray(data.fields);

  const unavailable = useUnavailableOffline(
    () => refresh(),
    () => state.value === "loading"
  );
  // What the last collection was waiting for no longer matters.
  watch(scopeKey, () => unavailable({}), { flush: "sync" });
  const { state, read, lost } = useRecordState({
    scope: () => scopeKey.value,
    isRecord: (data, id) => isTemplate(data as EntityTemplateOut | null, id),
  });
  const { data: loaded, refresh } = useAsyncData(scopeKey, async (_nuxt, { signal }) => {
    const target = capture();
    const client = await target.client();
    if (!target.current() || signal.aborted) return;
    const result = await read(target.id, () => client.templates.get(target.id), signal);
    if (!target.current() || signal.aborted) return;
    if (result) unavailable(result);
    if (!result || result.error || !isTemplate(result.data, target.id)) {
      lost(target.id, result);
      return;
    }
    return { key: target.key, template: result.data };
  });
  const template = computed(() => (loaded.value?.key === scopeKey.value ? loaded.value.template : undefined));
  usePageTitle(() => template.value?.name);

  async function confirmDelete() {
    const target = capture();
    const { isCanceled } = await confirm.open({
      title: t("components.template.card.delete"),
      message: t("components.template.confirm_delete"),
      tone: "destructive",
    });
    if (isCanceled || !target.current()) return;

    const client = await target.client();
    if (!target.current()) return;
    const result = await client.templates.delete(target.id).catch(() => null);
    if (!target.current()) return;
    if (!result || result.error) {
      toast.error(t("components.template.toast.delete_failed"));
      return;
    }
    toast.success(t("components.template.toast.deleted"));
    navigateTo("/templates");
  }

  type EditableTemplateField = Omit<TemplateField, "numberValue" | "booleanValue" | "timeValue"> & {
    numberValue: number;
    booleanValue: boolean;
    timeValue: string;
  };

  const updating = ref(false);
  const { readOnly } = useConnectivity();
  let updateRevision = 0;
  watch(
    activeDialog,
    active => {
      if (active === DialogID.UpdateTemplate) return;
      updateRevision++;
      updating.value = false;
    },
    { flush: "sync" }
  );
  watch(
    scopeKey,
    () => {
      if (activeDialog.value === DialogID.UpdateTemplate) closeDialog(DialogID.UpdateTemplate);
    },
    { flush: "sync" }
  );
  onBeforeUnmount(() => updateRevision++);
  const updateData = reactive({
    id: "",
    name: "",
    description: "",
    notes: "",
    defaultName: "",
    defaultDescription: "",
    defaultQuantity: 1,
    defaultInsured: false,
    defaultManufacturer: "",
    defaultModelNumber: "",
    defaultLifetimeWarranty: false,
    defaultWarrantyDetails: "",
    defaultLocation: null as EntityOut | null,
    defaultTagIds: [] as string[],
    includeWarrantyFields: false,
    includePurchaseFields: false,
    includeSoldFields: false,
    fields: [] as EditableTemplateField[],
  });

  function openUpdate() {
    if (!template.value) return;
    Object.assign(updateData, {
      id: template.value.id,
      name: template.value.name,
      description: template.value.description,
      notes: template.value.notes,
      defaultName: template.value.defaultName ?? "",
      defaultDescription: template.value.defaultDescription ?? "",
      defaultQuantity: template.value.defaultQuantity,
      defaultInsured: template.value.defaultInsured,
      defaultManufacturer: template.value.defaultManufacturer,
      defaultModelNumber: template.value.defaultModelNumber ?? "",
      defaultLifetimeWarranty: template.value.defaultLifetimeWarranty,
      defaultWarrantyDetails: template.value.defaultWarrantyDetails,
      defaultLocation: template.value.defaultLocation ?? null,
      defaultTagIds: template.value.defaultTags?.map(l => l.id) ?? [],
      includeWarrantyFields: template.value.includeWarrantyFields,
      includePurchaseFields: template.value.includePurchaseFields,
      includeSoldFields: template.value.includeSoldFields,
      fields: template.value.fields.map(f => ({
        id: f.id,
        name: f.name,
        type: f.type,
        textValue: f.textValue,
        numberValue: f.numberValue ?? 0,
        booleanValue: f.booleanValue ?? false,
        timeValue: f.timeValue ?? "",
      })),
    });
    openDialog(DialogID.UpdateTemplate);
  }

  // "Edit" in the list of templates leads here. The address then stays the one of the page.
  const router = useRouter();
  watch(
    [template, () => route.query.edit],
    async ([loaded, edit]) => {
      if (!loaded || edit === undefined) return;
      const target = capture();
      const { edit: _, ...query } = route.query;
      await router.replace({ query, hash: route.hash });
      if (target.current() && !readOnly.value && !activeDialog.value) openUpdate();
    },
    { immediate: true }
  );

  function setFieldCalendarDay(field: EditableTemplateField, value: string | number | null) {
    const day = typeof value === "string" ? value : "";
    if (day === fieldCalendarDay(field.timeValue)) return;
    field.timeValue = parseDateOnly(day) ? `${day}T00:00:00Z` : "";
  }

  async function update() {
    const target = capture();
    if (readOnly.value || updating.value || updateData.id !== target.id) return;
    const revision = updateRevision;
    const current = () =>
      revision === updateRevision && activeDialog.value === DialogID.UpdateTemplate && target.current();
    const quantity = templateQuantity(updateData.defaultQuantity);
    const name = updateData.name.trim();
    const fields = updateData.fields.map(field => ({
      ...field,
      numberValue: Number(field.numberValue || 0),
      timeValue: field.timeValue.trim() || null,
    }));
    const invalidField = fields.some(
      field =>
        !field.name.trim() ||
        fieldLengthIssue(field.name, 0, 255) ||
        fieldLengthIssue(field.textValue, 0, 500) ||
        (field.type === "number" && !Number.isSafeInteger(field.numberValue))
    );
    if (!name || fieldLengthIssue(name, 0, 255) || quantity === null || invalidField) {
      toast.error(t("components.template.toast.invalid_values"));
      return;
    }
    const { defaultLocation, ...values } = updateData;
    const payload = {
      ...values,
      name,
      defaultQuantity: quantity,
      fields,
      defaultTagIds: [...values.defaultTagIds],
      defaultLocationId: defaultLocation?.id ?? null,
    };
    updating.value = true;
    try {
      const client = await target.client();
      if (!current()) return;
      const { error, data } = await client.templates.update(target.id, payload);
      if (!current()) return;
      if (error || !isTemplate(data, target.id)) {
        toast.error(t("components.template.toast.update_failed"));
        return;
      }
      loaded.value = { key: target.key, template: data };
      toast.success(t("components.template.toast.updated"));
      closeDialog(DialogID.UpdateTemplate);
    } catch {
      if (current()) toast.error(t("components.template.toast.update_failed"));
    } finally {
      if (current()) updating.value = false;
    }
  }

  const NIL_UUID = "00000000-0000-0000-0000-000000000000";
</script>

<template>
  <Dialog :dialog-id="DialogID.UpdateTemplate">
    <DialogContent class="max-h-[90vh] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>{{ $t("components.template.edit_modal.title") }}</DialogTitle>
      </DialogHeader>

      <form v-if="template" class="flex flex-col gap-2" @submit.prevent="update">
        <FormTextField
          v-model="updateData.name"
          :autofocus="true"
          :label="$t('components.template.form.template_name')"
          :max-length="255"
        />
        <FormTextArea
          v-model="updateData.description"
          :label="$t('components.template.form.template_description')"
          :max-length="1000"
        />

        <Separator class="my-2" />
        <h3 class="text-sm font-medium">
          {{ $t("components.template.form.default_item_values") }}
        </h3>
        <div class="grid gap-2">
          <FormTextField
            v-model="updateData.defaultName"
            :label="$t('components.template.form.item_name')"
            :max-length="255"
          />
          <FormTextArea
            v-model="updateData.defaultDescription"
            :label="$t('components.template.form.item_description')"
            :max-length="1000"
          />
          <div class="grid grid-cols-2 gap-2">
            <FormTextField
              v-model.number="updateData.defaultQuantity"
              :label="$t('global.quantity')"
              type="number"
              :min="0"
              step="any"
            />
            <FormTextField
              v-model="updateData.defaultModelNumber"
              :label="$t('components.template.form.model_number')"
              :max-length="255"
            />
          </div>
          <FormTextField
            v-model="updateData.defaultManufacturer"
            :label="$t('components.template.form.manufacturer')"
            :max-length="255"
          />
          <LocationSelector
            v-model="updateData.defaultLocation"
            :label="$t('components.template.form.default_location')"
          />
          <TagSelector v-model="updateData.defaultTagIds" :tags="tags ?? []" />
          <div class="flex items-center gap-4">
            <div class="flex items-center gap-2">
              <Switch id="editInsured" v-model="updateData.defaultInsured" />
              <Label for="editInsured" class="text-sm">{{ $t("global.insured") }}</Label>
            </div>
            <div class="flex items-center gap-2">
              <Switch id="editWarranty" v-model="updateData.defaultLifetimeWarranty" />
              <Label for="editWarranty" class="text-sm">{{ $t("components.template.form.lifetime_warranty") }}</Label>
            </div>
          </div>
        </div>

        <Separator class="my-2" />
        <div class="flex items-center justify-between">
          <h3 class="text-sm font-medium">
            {{ $t("components.template.form.custom_fields") }}
          </h3>
          <Button
            type="button"
            size="sm"
            variant="outline"
            @click="
              updateData.fields.push({
                id: NIL_UUID,
                name: '',
                type: 'text',
                textValue: '',
                numberValue: 0,
                booleanValue: false,
                timeValue: '',
              })
            "
          >
            <MdiPlus class="mr-1 size-4" />
            {{ $t("components.template.form.add_field") }}
          </Button>
        </div>
        <div v-if="updateData.fields.length > 0" class="flex flex-col gap-2">
          <div v-for="(field, idx) in updateData.fields" :key="idx" class="flex items-end gap-2">
            <FormTextField
              v-model="field.name"
              :label="$t('components.template.form.field_name')"
              :max-length="255"
              class="flex-1"
            />
            <FormTextField
              v-if="field.type === 'number'"
              v-model.number="field.numberValue"
              type="number"
              step="1"
              :label="$t('components.template.form.default_value')"
              class="flex-1"
            />
            <div v-else-if="field.type === 'boolean'" class="flex flex-1 flex-col gap-1.5">
              <Label :for="`template-field-${idx}`">{{ $t("components.template.form.default_value") }}</Label>
              <Switch :id="`template-field-${idx}`" v-model="field.booleanValue" />
            </div>
            <FormTextField
              v-else-if="field.type === 'time'"
              type="date"
              :model-value="fieldCalendarDay(field.timeValue)"
              :label="$t('components.template.form.default_value')"
              class="flex-1"
              @update:model-value="value => setFieldCalendarDay(field, value)"
            />
            <FormTextField
              v-else
              v-model="field.textValue"
              :label="$t('components.template.form.default_value')"
              :max-length="500"
              class="flex-1"
            />
            <Button
              type="button"
              size="icon"
              variant="ghost"
              :aria-label="
                $t('components.template.form.remove_field', {
                  name: field.name || idx + 1,
                })
              "
              @click="updateData.fields.splice(idx, 1)"
            >
              <MdiDelete class="size-4" />
            </Button>
          </div>
        </div>

        <DialogFooter>
          <Button v-write-guard type="submit" :disabled="updating" :aria-busy="updating">{{
            $t("global.save")
          }}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>

  <BaseContainer v-if="template">
    <AppPageHeader :title="template.name" :back="{ to: '/templates', label: $t('menu.templates') }">
      <template #description>
        <div class="flex flex-wrap gap-1 text-xs">
          <span>{{ $t("global.created") }} <DateTime :date="template.createdAt" /></span>
          <span>•</span>
          <span>{{ $t("components.template.detail.updated") }} <DateTime :date="template.updatedAt" /></span>
        </div>
      </template>
      <template #actions>
        <Button
          v-write-guard
          @click="openDialog(DialogID.CreateEntity, { params: { baseType: 'item', templateId: template.id } })"
        >
          <MdiPlus class="mr-1" />
          {{ $t("components.location.create_item") }}
        </Button>
        <Button v-write-guard variant="outline" @click="openUpdate">
          <MdiPencil class="mr-1" />
          {{ $t("global.edit") }}
        </Button>
        <AppMoreActions>
          <DropdownMenuItem v-write-guard variant="destructive" @click="confirmDelete">
            <MdiDelete class="mr-2 size-4" />
            {{ $t("global.delete") }}
          </DropdownMenuItem>
        </AppMoreActions>
      </template>
    </AppPageHeader>

    <Card class="p-3">
      <Markdown v-if="template.description" :source="template.description" />
      <Separator v-if="template.description" class="my-3" />
      <div class="grid gap-4 text-sm md:grid-cols-2">
        <div>
          <h2 class="mb-2 font-medium">
            {{ $t("components.template.detail.default_values") }}
          </h2>
          <dl class="flex flex-col gap-1">
            <div v-if="template.defaultName" class="flex justify-between">
              <dt class="text-muted-foreground">
                {{ $t("components.template.form.item_name") }}
              </dt>
              <dd>{{ template.defaultName }}</dd>
            </div>
            <div v-if="template.defaultDescription" class="flex justify-between">
              <dt class="text-muted-foreground">
                {{ $t("components.template.form.item_description") }}
              </dt>
              <dd class="max-w-[200px] truncate">
                {{ template.defaultDescription }}
              </dd>
            </div>
            <div class="flex justify-between">
              <dt class="text-muted-foreground">{{ $t("global.quantity") }}</dt>
              <dd>{{ template.defaultQuantity }}</dd>
            </div>
            <div v-if="template.defaultModelNumber" class="flex justify-between">
              <dt class="text-muted-foreground">
                {{ $t("components.template.form.model_number") }}
              </dt>
              <dd>{{ template.defaultModelNumber }}</dd>
            </div>
            <div v-if="template.defaultManufacturer" class="flex justify-between">
              <dt class="text-muted-foreground">
                {{ $t("components.template.form.manufacturer") }}
              </dt>
              <dd>{{ template.defaultManufacturer }}</dd>
            </div>
            <div v-if="template.defaultLocation" class="flex justify-between">
              <dt class="text-muted-foreground">
                {{ $t("components.template.form.location") }}
              </dt>
              <dd>{{ template.defaultLocation.name }}</dd>
            </div>
            <div v-if="template.defaultTags && template.defaultTags.length > 0" class="flex justify-between">
              <dt class="text-muted-foreground">{{ $t("global.tags") }}</dt>
              <dd>{{ template.defaultTags.map(t => t.name).join(", ") }}</dd>
            </div>
            <div class="flex justify-between">
              <dt class="text-muted-foreground">{{ $t("global.insured") }}</dt>
              <dd>
                {{ template.defaultInsured ? $t("global.yes") : $t("global.no") }}
              </dd>
            </div>
            <div class="flex justify-between">
              <dt class="text-muted-foreground">
                {{ $t("components.template.form.lifetime_warranty") }}
              </dt>
              <dd>
                {{ template.defaultLifetimeWarranty ? $t("global.yes") : $t("global.no") }}
              </dd>
            </div>
          </dl>
        </div>
        <div v-if="template.fields.length > 0">
          <h2 class="mb-2 font-medium">
            {{ $t("components.template.form.custom_fields") }}
          </h2>
          <dl class="flex flex-col gap-1">
            <div v-for="field in template.fields" :key="field.id" class="flex justify-between">
              <dt class="text-muted-foreground">{{ field.name }}</dt>
              <dd v-if="field.type === 'number'">
                {{ field.numberValue ?? 0 }}
              </dd>
              <dd v-else-if="field.type === 'boolean'">
                {{ field.booleanValue ? $t("global.yes") : $t("global.no") }}
              </dd>
              <dd v-else-if="field.type === 'time'">
                <DateTime
                  v-if="fieldCalendarDay(field.timeValue)"
                  :date="fieldCalendarDay(field.timeValue)"
                  format="human"
                  datetime-type="date"
                />
                <template v-else>—</template>
              </dd>
              <dd v-else>{{ field.textValue || "—" }}</dd>
            </div>
          </dl>
        </div>
      </div>
    </Card>
  </BaseContainer>
  <BaseContainer v-else>
    <DetailStatus record="template" :state="state" @retry="refresh()" />
  </BaseContainer>
</template>
