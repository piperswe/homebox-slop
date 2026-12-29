<script setup lang="ts">
  import { useEventBus } from "@vueuse/core";
  import FormSelect from "~/components/Form/Select.vue";
  import type { FormSelectOption } from "~/lib/form-select";
  import { useI18n } from "vue-i18n";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import { Button } from "~/components/ui/button";
  import {
    builtinAttachmentCategories,
    type AttachmentCatalog,
    type AttachmentPreferences,
  } from "~/lib/attachments/organization";

  const selected = defineModel<string>({ required: true });
  const props = defineProps<{
    /** Offer to file each upload by its own kind instead of one category. */
    automatic?: boolean;
  }>();
  const emit = defineEmits<{ catalog: [catalog: AttachmentCatalog] }>();
  const api = useUserApi();
  const { t } = useI18n();
  const tenant = useViewPreferences();
  const auth = useAuthContext();
  const error = ref(false);
  const bus = useEventBus<{ tenant?: string | null; session: number; preferences: AttachmentPreferences }>(
    "attachment-preferences"
  );
  const { readOnly } = useConnectivity();
  const search = ref("");
  const showAll = ref(false);
  const catalog = shallowRef<AttachmentCatalog>();
  const preferences = shallowRef<AttachmentPreferences>({ favorites: [], hidden: [], revision: 0 });
  const id = useId();
  const items = computed(() => [
    ...(catalog.value?.builtins ?? builtinAttachmentCategories).map(category => ({
      ...category,
      label: t(`attachment_catalog.labels.${category.id}`),
      archived: false,
    })),
    ...(catalog.value?.custom ?? []).map(category => ({
      id: category.id,
      group: category.group,
      label: category.name,
      heading: category.name,
      archived: category.archived,
    })),
  ]);
  const visible = computed(() => {
    const query = search.value.trim().normalize("NFKC").toLocaleLowerCase();
    return items.value.filter(category => {
      if (category.id === selected.value) return true;
      return (
        !category.archived &&
        (showAll.value || !preferences.value.hidden.includes(category.id)) &&
        (!query || category.label.normalize("NFKC").toLocaleLowerCase().includes(query) || category.id.includes(query))
      );
    });
  });
  const favorites = computed(() =>
    preferences.value.favorites.flatMap(id => visible.value.filter(category => category.id === id))
  );
  const groups = computed(() =>
    [...new Set(visible.value.map(category => category.group))]
      .map(key => ({
        key,
        options: visible.value.filter(
          category => category.group === key && !preferences.value.favorites.includes(category.id)
        ),
      }))
      .filter(group => group.options.length)
  );
  const options = computed<FormSelectOption<string>[]>(() => [
    ...(props.automatic ? [{ value: "", label: t("attachment_catalog.automatic") }] : []),
    ...[
      { label: t("attachment_catalog.favorites"), options: favorites.value },
      ...groups.value.map(group => ({
        label: t(`attachment_catalog.groups.${group.key}`),
        options: group.options,
      })),
    ].flatMap(group =>
      group.options.map(category => ({ value: category.id, label: category.label, group: group.label }))
    ),
  ]);
  const current = computed(() => items.value.find(item => item.id === selected.value));
  let refreshID = 0;
  async function refresh() {
    const ticket = ++refreshID;
    catalog.value = undefined;
    preferences.value = { favorites: [], hidden: [], revision: 0 };
    const [categories, preferencesResult] = await Promise.all([
      api.items.attachments.catalog(true),
      api.items.attachments.preferences(),
    ]);
    if (ticket !== refreshID) return;
    if (!categories.error) {
      catalog.value = categories.data;
      emit("catalog", categories.data);
    }
    if (!preferencesResult.error) preferences.value = preferencesResult.data;
  }
  watch([() => tenant.value.collectionId, () => auth.sessionVersion], () => void refresh(), { immediate: true });
  onBeforeUnmount(() => {
    refreshID++;
  });

  bus.on(event => {
    if (
      event.tenant === tenant.value.collectionId &&
      event.session === auth.sessionVersion &&
      event.preferences.revision >= preferences.value.revision
    )
      preferences.value = event.preferences;
  });

  async function save(favorites: string[], hidden: string[], reset = false) {
    const ticket = refreshID;
    error.value = false;
    const result = reset
      ? await api.items.attachments.resetPreferences(preferences.value.revision)
      : await api.items.attachments.savePreferences({
          favorites,
          hidden,
          revision: preferences.value.revision,
        });
    if (ticket !== refreshID) return;
    if (!result.error) {
      preferences.value = result.data;
      bus.emit({ tenant: tenant.value.collectionId, session: auth.sessionVersion, preferences: result.data });
    } else {
      error.value = true;
      await refresh();
    }
  }

  function toggleFavorite() {
    const value = selected.value;
    const favorites = preferences.value.favorites.includes(value)
      ? preferences.value.favorites.filter(id => id !== value)
      : [...preferences.value.favorites, value];
    return save(
      favorites,
      preferences.value.hidden.filter(id => id !== value)
    );
  }

  function toggleHidden() {
    const value = selected.value;
    const hidden = preferences.value.hidden.includes(value)
      ? preferences.value.hidden.filter(id => id !== value)
      : [...preferences.value.hidden, value];
    return save(
      preferences.value.favorites.filter(id => id !== value),
      hidden
    );
  }

  function moveFavorite(offset: number) {
    const favorites = [...preferences.value.favorites];
    const index = favorites.indexOf(selected.value);
    const neighbor = favorites[index + offset];
    if (index < 0 || !neighbor) return;
    favorites[index + offset] = selected.value;
    favorites[index] = neighbor;
    return save(favorites, preferences.value.hidden);
  }
</script>

<template>
  <div class="grid w-full gap-2">
    <Label :for="id">{{ $t("components.item.upload_controls.category") }}</Label>
    <FormSelect :id="id" v-model="selected" :options="options" />
    <p v-if="['datasheet', 'invoice', 'inspection_report'].includes(selected)" class="text-sm text-muted-foreground">
      {{ $t(`attachment_catalog.help.${selected}`) }}
    </p>
    <details class="text-sm">
      <summary class="cursor-pointer py-2 underline underline-offset-4">
        {{ $t("attachment_catalog.organize") }}
      </summary>
      <div class="grid gap-2 py-2">
        <Label :for="`${id}-search`">{{ $t("attachment_catalog.search") }}</Label>
        <Input :id="`${id}-search`" v-model="search" type="search" />
        <div class="flex flex-wrap gap-1">
          <Button type="button" size="sm" variant="outline" :aria-pressed="showAll" @click="showAll = !showAll">
            {{ $t("attachment_catalog.show_all") }}
          </Button>
          <template v-if="!readOnly && current && !current.archived">
            <Button
              type="button"
              size="sm"
              variant="outline"
              :aria-pressed="preferences.favorites.includes(selected)"
              @click="toggleFavorite"
            >
              {{ $t("attachment_catalog.favorite") }}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              :aria-pressed="preferences.hidden.includes(selected)"
              @click="toggleHidden"
            >
              {{ $t("attachment_catalog.hide") }}
            </Button>
            <template v-if="preferences.favorites.includes(selected)">
              <Button type="button" size="sm" variant="outline" @click="moveFavorite(-1)">{{
                $t("attachment_catalog.move_up")
              }}</Button>
              <Button type="button" size="sm" variant="outline" @click="moveFavorite(1)">{{
                $t("attachment_catalog.move_down")
              }}</Button>
            </template>
          </template>
          <Button v-if="!readOnly" type="button" size="sm" variant="ghost" @click="save([], [], true)">{{
            $t("attachment_catalog.reset")
          }}</Button>
          <p v-if="error" role="alert">{{ $t("attachment_catalog.preferences_error") }}</p>
        </div>
      </div>
    </details>
  </div>
</template>
