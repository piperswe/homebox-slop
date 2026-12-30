<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiPlus from "~icons/mdi/plus";
  import MdiDelete from "~icons/mdi/delete";
  import MdiContentCopy from "~icons/mdi/content-copy";
  import { Card, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import AppMoreActions from "~/components/App/MoreActions.vue";
  import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
  import { utf8Length } from "~/lib/utils";
  import type { EntityTemplateSummary, EntityTemplateCreate } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    template: EntityTemplateSummary;
  }>();

  const emit = defineEmits<{
    deleted: [];
    duplicated: [id: string];
  }>();

  const api = useUserApi();
  const confirm = useConfirm();
  const { openDialog } = useDialog();
  const heading = useId();
  const { t } = useI18n();

  async function handleDelete() {
    const { isCanceled } = await confirm.open({
      title: t("components.template.card.delete"),
      message: t("components.template.confirm_delete"),
      tone: "destructive",
    });
    if (isCanceled) return;

    const { error } = await api.templates.delete(props.template.id);
    if (error) {
      toast.error(t("components.template.toast.delete_failed"));
      return;
    }

    toast.success(t("components.template.toast.deleted"));
    emit("deleted");
  }

  const duplicating = ref(false);

  async function handleDuplicate() {
    if (duplicating.value) return;
    duplicating.value = true;
    try {
      // First, get the full template details
      const { data: fullTemplate, error: getError } = await api.templates.get(props.template.id);
      if (getError || !fullTemplate) {
        toast.error(t("components.template.toast.load_failed"));
        return;
      }

      const NIL_UUID = "00000000-0000-0000-0000-000000000000";

      const suffix = " (Copy)";
      const limit = 255 - utf8Length(suffix);
      let name = "";
      let bytes = 0;
      for (const character of fullTemplate.name) {
        bytes += utf8Length(character);
        if (bytes > limit) break;
        name += character;
      }
      const duplicateData: EntityTemplateCreate = {
        name: name + suffix,
        description: fullTemplate.description,
        notes: fullTemplate.notes,
        defaultName: fullTemplate.defaultName,
        defaultDescription: fullTemplate.defaultDescription,
        defaultQuantity: fullTemplate.defaultQuantity,
        defaultInsured: fullTemplate.defaultInsured,
        defaultManufacturer: fullTemplate.defaultManufacturer,
        defaultModelNumber: fullTemplate.defaultModelNumber,
        defaultLifetimeWarranty: fullTemplate.defaultLifetimeWarranty,
        defaultWarrantyDetails: fullTemplate.defaultWarrantyDetails,
        defaultLocationId: fullTemplate.defaultLocation?.id ?? null,
        defaultTagIds: fullTemplate.defaultTags?.map(l => l.id) ?? [],
        includeWarrantyFields: fullTemplate.includeWarrantyFields,
        includePurchaseFields: fullTemplate.includePurchaseFields,
        includeSoldFields: fullTemplate.includeSoldFields,
        fields: fullTemplate.fields.map(field => ({
          id: NIL_UUID,
          name: field.name,
          type: field.type,
          textValue: field.textValue,
          numberValue: field.numberValue,
          booleanValue: field.booleanValue,
          timeValue: field.timeValue,
        })),
      };

      const { data, error } = await api.templates.create(duplicateData);
      if (error) {
        toast.error(t("components.template.toast.duplicate_failed"));
        return;
      }

      toast.success(t("components.template.toast.duplicated", { name: duplicateData.name }));
      emit("duplicated", data.id);
    } finally {
      duplicating.value = false;
    }
  }
</script>

<template>
  <Card class="flex h-full flex-col" role="group" :aria-labelledby="heading">
    <CardHeader>
      <CardTitle :id="heading" as="h2" class="truncate">
        <NuxtLink class="hover:underline" :to="`/template/${template.id}`" :title="template.name">{{
          template.name
        }}</NuxtLink>
      </CardTitle>
      <CardDescription v-if="template.description" class="line-clamp-2">
        {{ template.description }}
      </CardDescription>
    </CardHeader>
    <CardFooter class="mt-auto flex flex-wrap justify-end gap-2">
      <Button
        v-write-guard
        size="sm"
        variant="outline"
        @click="openDialog(DialogID.CreateEntity, { params: { baseType: 'item', templateId: template.id } })"
      >
        <MdiPlus aria-hidden="true" />
        {{ $t("components.location.create_item") }}
      </Button>
      <Button v-write-guard size="sm" variant="outline" as-child>
        <NuxtLink :to="{ path: `/template/${template.id}`, query: { edit: '1' } }">{{ $t("global.edit") }}</NuxtLink>
      </Button>
      <AppMoreActions class="size-8">
        <DropdownMenuItem v-write-guard :disabled="duplicating" @click="handleDuplicate">
          <MdiContentCopy class="mr-2 size-5" aria-hidden="true" />
          {{ $t("global.duplicate") }}
        </DropdownMenuItem>
        <DropdownMenuItem v-write-guard variant="destructive" @click="handleDelete">
          <MdiDelete class="mr-2 size-5" aria-hidden="true" />
          {{ $t("global.delete") }}
        </DropdownMenuItem>
      </AppMoreActions>
    </CardFooter>
  </Card>
</template>
