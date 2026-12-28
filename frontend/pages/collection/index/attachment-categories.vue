<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import type { AttachmentCatalog, CustomAttachmentCategory } from "~/lib/attachments/organization";

  definePageMeta({ middleware: ["auth"] });
  const api = useUserApi();
  const { t } = useI18n();
  const prefs = useViewPreferences();
  const catalog = shallowRef<AttachmentCatalog>();
  const name = ref("");
  const group = ref("general");
  const editing = shallowRef<CustomAttachmentCategory>();
  const error = ref("");
  const busy = ref(false);

  async function load() {
    const tenant = prefs.value.collectionId;
    const result = await api.items.attachments.catalog(true);
    if (tenant === prefs.value.collectionId && !result.error) catalog.value = result.data;
  }
  watch(
    () => prefs.value.collectionId,
    () => {
      catalog.value = undefined;
      editing.value = undefined;
      name.value = "";
      error.value = "";
      void load();
    },
    { immediate: true }
  );

  function edit(category: CustomAttachmentCategory) {
    editing.value = category;
    name.value = category.name;
    group.value = category.catalog_group;
  }

  async function save(category = editing.value, action?: "archive" | "restore") {
    if (busy.value) return;
    busy.value = true;
    error.value = "";
    const tenant = prefs.value.collectionId;
    try {
      const result = await api.items.attachments.category(
        category?.id ?? "",
        {
          ...(action ? {} : { name: name.value, group: group.value }),
          expectedRevision: category?.revision,
        },
        action
      );
      if (tenant !== prefs.value.collectionId) return;
      if (result.error) error.value = t("attachment_catalog.categories_error");
      else {
        editing.value = undefined;
        name.value = "";
      }
      await load();
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <section class="space-y-4">
    <h1 class="text-xl font-semibold">{{ $t("attachment_catalog.category_management") }}</h1>
    <form v-if="catalog?.canManage" class="grid gap-3 sm:grid-cols-[1fr_1fr_auto]" @submit.prevent="save()">
      <Label class="grid gap-1"
        >{{ $t("attachment_catalog.category_name") }}<Input v-model="name" required maxlength="100"
      /></Label>
      <Label class="grid gap-1"
        >{{ $t("attachment_catalog.category_group") }}
        <select v-model="group" class="rounded border bg-background p-2">
          <option v-for="key in catalog?.groups" :key="key" :value="key">
            {{ $t(`attachment_catalog.groups.${key}`) }}
          </option>
        </select>
      </Label>
      <Button v-write-guard :disabled="busy" type="submit">{{
        $t(editing ? "global.update" : "attachment_catalog.create")
      }}</Button>
    </form>
    <p v-if="error" role="alert">{{ error }}</p>
    <ul class="divide-y rounded border">
      <li v-for="category in catalog?.custom" :key="category.id" class="flex flex-wrap items-center gap-2 p-2">
        <span class="mr-auto">{{ category.name }}</span>
        <Button v-if="catalog?.canManage" v-write-guard type="button" variant="outline" @click="edit(category)">{{
          $t("attachment_catalog.rename")
        }}</Button>
        <Button
          v-write-guard
          type="button"
          variant="outline"
          :disabled="busy"
          @click="save(category, category.archived ? 'restore' : 'archive')"
        >
          {{ $t(category.archived ? "attachment_catalog.restore" : "attachment_catalog.archive") }}
        </Button>
      </li>
    </ul>
  </section>
</template>
