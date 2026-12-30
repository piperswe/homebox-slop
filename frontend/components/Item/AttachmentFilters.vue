<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import type { attachmentSearchDefaults } from "~/lib/search-route";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import type { AttachmentCatalog } from "~/lib/attachments/organization";

  const props = defineProps<{ entityId?: string; entitySearch?: typeof attachmentSearchDefaults }>();
  const emit = defineEmits<{ filtered: [ids: Set<string> | null]; applied: [fields: Record<string, string>] }>();
  const api = useUserApi();
  const { t } = useI18n();
  const fields = reactive({
    query: "",
    category: "",
    description: "",
    dateFrom: "",
    dateTo: "",
    version: "",
    vendor: "",
    platform: "",
    os: "",
    osVersion: "",
    architecture: "",
  });
  watch(
    () => props.entitySearch,
    state => {
      if (!state) return;
      Object.assign(fields, {
        query: state.attachmentQuery,
        category: state.attachmentCategory,
        description: state.attachmentDescription,
        dateFrom: state.attachmentDateFrom,
        dateTo: state.attachmentDateTo,
        version: state.attachmentVersion,
        vendor: state.attachmentVendor,
        platform: state.attachmentPlatform,
        os: state.attachmentOS,
        osVersion: state.attachmentOSVersion,
        architecture: state.attachmentArchitecture,
      });
    },
    { immediate: true }
  );
  const auth = useAuthContext();
  const prefs = useViewPreferences();
  let scope = 0;
  const catalog = shallowRef<AttachmentCatalog>();
  const pending = ref(false);
  const error = ref("");
  let sequence = 0;
  async function loadCatalog() {
    if (catalog.value) return;
    const ticket = scope;
    const result = await api.items.attachments.catalog(true);
    if (ticket === scope && !result.error) catalog.value = result.data;
  }

  async function apply() {
    const ticket = ++sequence;
    error.value = "";
    const id = props.entityId;
    if (!id) {
      emit("applied", { ...fields });
      return;
    }
    if (Object.values(fields).every(value => !value)) {
      emit("filtered", null);
      return;
    }
    pending.value = true;
    try {
      const ids = new Set<string>();
      let offset = 0;
      while (true) {
        const result = await api.items.attachments.search({ ...fields, offset, limit: 100 }, id);
        if (ticket !== sequence || id !== props.entityId) return;
        if (result.error) {
          error.value = t("items.toast.failed_load_items");
          return;
        }
        for (const attachment of result.data.items) ids.add(attachment.id);
        offset += result.data.items.length;
        if (offset >= result.data.total || result.data.items.length === 0) break;
      }
      emit("filtered", ids);
    } finally {
      if (ticket === sequence) pending.value = false;
    }
  }

  function clear() {
    for (const field of Object.keys(fields) as (keyof typeof fields)[]) fields[field] = "";
    pending.value = false;
    void apply();
  }

  watch([() => props.entityId, () => prefs.value.collectionId, () => auth.sessionVersion], () => {
    scope++;
    catalog.value = undefined;
    if (props.entityId) clear();
    else if (props.entitySearch) void loadCatalog();
  });
</script>

<template>
  <details class="rounded border bg-card p-3" @toggle="loadCatalog">
    <summary class="cursor-pointer text-sm font-medium">
      {{ $t(entitySearch ? "attachment_catalog.filter_items" : "attachment_catalog.search_attachments") }}
    </summary>
    <div class="mt-2 grid gap-2 sm:grid-cols-2">
      <Label class="grid gap-1"
        >{{ $t("components.item.upload_controls.category") }}
        <FormSelect
          v-model="fields.category"
          :options="[
            { value: '', label: $t('attachment_catalog.show_all') },
            ...(catalog?.builtins ?? []).map(entry => ({
              value: entry.id,
              label: $t(`attachment_catalog.labels.${entry.id}`),
            })),
            ...(catalog?.custom ?? []).map(entry => ({ value: entry.id, label: entry.name })),
          ]"
        />
      </Label>
      <Label
        v-for="[field, label] in [
          ['query', 'search_attachments'],
          ['description', 'description'],
          ['dateFrom', 'date_from'],
          ['dateTo', 'date_to'],
          ['version', 'version'],
          ['vendor', 'fields.vendor'],
          ['osVersion', 'os_version'],
        ] as const"
        :key="field"
        class="grid gap-1"
      >
        {{ $t(`attachment_catalog.${label}`) }}
        <Input v-model="fields[field]" :type="field.startsWith('date') ? 'date' : 'text'" />
      </Label>
      <Label
        v-for="[field, options] in [
          ['platform', catalog?.platforms],
          ['os', catalog?.operatingSystems],
          ['architecture', catalog?.architectures],
        ] as const"
        :key="field"
        class="grid gap-1"
      >
        {{ $t(`attachment_catalog.${field}`) }}
        <FormSelect
          v-model="fields[field]"
          :options="[
            { value: '', label: $t('attachment_catalog.show_all') },
            ...(options ?? []).map(option => ({
              value: option,
              label: $t(`attachment_catalog.target_values.${option}`),
            })),
          ]"
        />
      </Label>
      <Button variant="outline" type="button" :disabled="pending" @click="apply">{{
        $t(entitySearch ? "attachment_catalog.apply_filter" : "attachment_catalog.search_attachments")
      }}</Button>
      <Button type="button" variant="outline" @click="clear">{{
        $t(entitySearch ? "attachment_catalog.clear_filter" : "attachment_catalog.show_all")
      }}</Button>
      <p v-if="error" role="alert">{{ error }}</p>
      <p v-if="entitySearch" class="text-sm sm:col-span-2">
        <NuxtLink class="underline" to="/attachment-search">{{ $t("attachment_catalog.browse_attachments") }}</NuxtLink>
      </p>
    </div>
  </details>
</template>
