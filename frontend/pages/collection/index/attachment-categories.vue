<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import type { AttachmentCatalog, CustomAttachmentCategory } from "~/lib/attachments/organization";

  definePageMeta({ middleware: ["auth"] });
  const api = useUserApi();
  const { t } = useI18n();
  usePageTitle(() => t("attachment_catalog.category_management"));
  const prefs = useViewPreferences();
  const auth = useAuthContext();
  let scope = 0;
  let loadOperation = 0;
  const catalog = shallowRef<AttachmentCatalog>();
  const name = ref("");
  const group = ref("general");
  const editing = shallowRef<CustomAttachmentCategory>();
  const error = ref("");
  const busy = ref(false);

  async function load() {
    const ticket = ++loadOperation;
    const result = await api.items.attachments.catalog(true);
    if (ticket === loadOperation && !result.error) catalog.value = result.data;
  }
  watch(
    [() => prefs.value.collectionId, () => auth.sessionVersion],
    () => {
      scope++;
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
    group.value = category.group;
  }

  async function save(category = editing.value, action?: "archive" | "restore") {
    if (busy.value) return;
    busy.value = true;
    error.value = "";
    const ticket = scope;
    try {
      const result = await api.items.attachments.category(
        category?.id ?? "",
        {
          ...(action ? {} : { name: name.value, group: group.value }),
          expectedRevision: category?.revision,
        },
        action
      );
      if (ticket !== scope) return;
      if (result.error) error.value = t("attachment_catalog.categories_error");
      else {
        editing.value = undefined;
        name.value = "";
      }
      await load();
      if (ticket === scope && editing.value) editing.value = catalog.value?.custom.find(row => row.id === category?.id);
    } finally {
      busy.value = false;
    }
  }
</script>

<template>
  <section class="space-y-4">
    <AppPageHeader :level="2" :title="$t('attachment_catalog.category_management')" class="mb-0" />
    <form v-if="catalog?.canManage" class="grid gap-3 sm:grid-cols-[1fr_1fr_auto]" @submit.prevent="save()">
      <Label class="grid gap-1"
        >{{ $t("attachment_catalog.category_name") }}<Input v-model="name" required maxlength="100"
      /></Label>
      <Label class="grid gap-1"
        >{{ $t("attachment_catalog.category_group") }}
        <FormSelect
          v-model="group"
          :options="(catalog?.groups ?? []).map(key => ({ value: key, label: $t(`attachment_catalog.groups.${key}`) }))"
        />
      </Label>
      <Button v-write-guard :disabled="busy" type="submit">{{
        $t(editing ? "global.update" : "attachment_catalog.create")
      }}</Button>
      <Button
        v-if="editing"
        type="button"
        variant="outline"
        @click="
          editing = undefined;
          name = '';
        "
        >{{ $t("global.cancel") }}</Button
      >
    </form>
    <p v-if="error" role="alert">{{ error }}</p>
    <ul class="divide-y rounded border">
      <li v-for="category in catalog?.custom" :key="category.id" class="flex flex-wrap items-center gap-2 p-2">
        <span class="mr-auto"
          >{{ category.name }} · {{ $t(`attachment_catalog.groups.${category.group}`)
          }}<template v-if="category.archived"> · {{ $t("attachment_catalog.archived") }}</template></span
        >
        <Button v-if="catalog?.canManage" v-write-guard type="button" variant="outline" @click="edit(category)">{{
          $t("attachment_catalog.rename")
        }}</Button>
        <Button
          v-if="catalog?.canManage"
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
