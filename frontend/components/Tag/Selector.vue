<template>
  <div class="flex flex-col gap-1">
    <Label :for="id" class="px-1">
      {{ props.name ?? $t("global.tags") }}
    </Label>

    <TagsInput
      v-model="selectedTags"
      class="w-full gap-0 px-0"
      :display-value="v => (typeof v === 'string' ? catalogById.get(v)?.name : undefined) ?? 'Loading...'"
    >
      <div class="flex flex-wrap items-center gap-2 overflow-hidden px-3">
        <TagsInputItem v-for="item in selectedTags" :key="item" :value="item" class="h-auto overflow-hidden text-wrap">
          <span
            v-if="catalogById.get(item)?.color"
            class="ml-2 size-4 shrink-0 rounded-full"
            :style="{ backgroundColor: catalogById.get(item)?.color }"
          />
          <TagsInputItemText class="py-0.5" />
          <TagsInputItemDelete />
        </TagsInputItem>
      </div>

      <ComboboxRoot
        v-model:open="open"
        :model-value="selectedTags"
        class="w-full"
        multiple
        :ignore-filter="true"
        :reset-search-term-on-blur="false"
        :reset-search-term-on-select="false"
      >
        <ComboboxAnchor as-child>
          <ComboboxInput
            :id="id"
            v-model="searchTerm"
            :placeholder="$t('components.tag.selector.select_tags')"
            class="min-h-6 w-full flex-1 bg-transparent px-3 text-base focus:outline-none md:text-sm"
            :class="selectedTags.length > 0 ? 'mt-2' : ''"
            @focus="open = true"
            @click="open = true"
            @keydown.enter.prevent
            @keydown.backspace="removeLastWhenEmpty"
          />
        </ComboboxAnchor>

        <ComboboxPortal>
          <ComboboxContent :side-offset="4" position="popper" class="z-50">
            <CommandList
              position="popper"
              class="mt-2 w-[--reka-popper-anchor-width] rounded-md border bg-popover text-popover-foreground shadow-md outline-none data-[state=open]:animate-in data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:fade-in-0 data-[state=closed]:zoom-out-95 data-[state=open]:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2"
            >
              <CommandEmpty />
              <CommandGroup>
                <CommandItem
                  v-for="tag in filteredTags"
                  :key="tag.value"
                  :value="tag.value"
                  @select.prevent="chooseTag(tag.value)"
                >
                  <span
                    class="mr-2 size-4 shrink-0 rounded-full align-middle"
                    :class="{ border: catalogById.get(tag.value)?.color }"
                    :style="{ backgroundColor: catalogById.get(tag.value)?.color }"
                  />
                  <div class="flex flex-col gap-1">
                    <span>{{ tag.label }}</span>
                    <span v-if="tag.ancestors" class="text-xs italic text-muted-foreground">{{ tag.ancestors }}</span>
                  </div>
                </CommandItem>
              </CommandGroup>
            </CommandList>
          </ComboboxContent>
        </ComboboxPortal>
      </ComboboxRoot>
    </TagsInput>
  </div>
</template>
<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { ComboboxAnchor, ComboboxContent, ComboboxInput, ComboboxPortal, ComboboxRoot } from "reka-ui";
  import { computed, onScopeDispose, ref, watch } from "vue";
  import { joinPath } from "~/lib/path";
  import { utf8Length } from "~/lib/utils";
  import fuzzysort from "fuzzysort";
  import { toast } from "@/components/ui/sonner";
  import { CommandEmpty, CommandGroup, CommandItem, CommandList } from "~/components/ui/command";
  import { TagsInput, TagsInputItem, TagsInputItemDelete, TagsInputItemText } from "@/components/ui/tags-input";
  import type { TagOut } from "~/lib/api/types/data-contracts";
  import { Label } from "@/components/ui/label";

  const { t } = useI18n();

  const id = useId();

  const nuxt = useNuxtApp();
  const auth = useAuthContext();
  const { tenant, readOnly } = useGarageContext();
  const tagStore = useTagStore();

  const emit = defineEmits(["update:modelValue", "creating", "created"]);
  const props = defineProps({
    modelValue: {
      type: Array as () => string[],
      default: null,
    },
    tags: {
      type: Array as () => TagOut[],
      required: true,
    },
    name: {
      type: String,
      required: false,
      default: undefined,
    },
    // The catalog is complete for chip labels, breadcrumbs and duplicate
    // detection. Availability is a separate restriction on selectable IDs.
    eligibleTagIds: { type: Array as () => string[], default: undefined },
    excludedTagIds: { type: Array as () => string[], default: undefined },
    allowCreate: { type: Boolean, default: true },
  });

  const model = useVModel(props, "modelValue", emit);
  const createdTags = ref<TagOut[]>([]);
  const catalogById = computed(() => new Map([...createdTags.value, ...props.tags].map(tag => [tag.id, tag])));
  watch(
    () => props.tags,
    tags => {
      // The returned create response fills the gap until the reactive store
      // catches up. Once observed there, the store owns later updates/deletions.
      const known = new Set(tags.map(tag => tag.id));
      createdTags.value = createdTags.value.filter(tag => !known.has(tag.id));
    }
  );
  const selectable = (id: string) =>
    catalogById.value.has(id) &&
    (!props.eligibleTagIds || props.eligibleTagIds.includes(id)) &&
    !props.excludedTagIds?.includes(id);
  const selectedTags = computed<string[]>({
    get: () => model.value ?? [],
    set: next => {
      if (!Array.isArray(next)) return;
      // TagsInput also supports free text; a tag picker only accepts known,
      // eligible IDs (and retains existing chips until explicitly removed).
      model.value = [
        ...new Set(next.filter(id => typeof id === "string" && (selectedTags.value.includes(id) || selectable(id)))),
      ];
    },
  });
  const open = ref(false);
  const searchTerm = ref("");
  const creating = ref(false);
  let request: AbortController | undefined;

  function clearPending() {
    request?.abort();
    request = undefined;
    if (creating.value) {
      creating.value = false;
      emit("creating", false);
    }
    createdTags.value = [];
    searchTerm.value = "";
    open.value = false;
  }

  watch(
    [tenant, () => auth.sessionVersion],
    ([current, session], [before, sessionBefore]) => {
      // That the collection is known now is no switch, so what was typed stays.
      if (current && !before && session === sessionBefore) return;
      clearPending();
    },
    { flush: "sync" }
  );
  onScopeDispose(clearPending);

  function removeLastWhenEmpty(event: KeyboardEvent) {
    if (event.isComposing || searchTerm.value || !selectedTags.value.length) return;
    selectedTags.value = selectedTags.value.slice(0, -1);
  }

  const getTagAncestors = (tagId: string): string => {
    const tag = catalogById.value.get(tagId);
    if (!tag) return "";

    const ancestors: string[] = [];
    let currentId: string | null | undefined = tag.parentId;

    const seen = new Set<string>([tagId]);
    while (currentId && !seen.has(currentId)) {
      seen.add(currentId);
      const parent = catalogById.value.get(currentId);
      if (!parent) break;
      ancestors.unshift(parent.name);
      currentId = parent.parentId;
    }

    return joinPath(ancestors);
  };

  // Before the tags are here nobody can tell whether a name is a new one.
  const catalogKnown = computed(() => tagStore.allTags !== null || tagStore.failed);
  const canCreate = computed(() => props.allowCreate && catalogKnown.value);
  const nameExists = (name: string) =>
    [...catalogById.value.values()].some(tag => tag.name.trim().toLowerCase() === name.trim().toLowerCase());
  const filteredTags = computed(() => {
    const term = searchTerm.value.trim();
    const candidates = [...catalogById.value.values()].filter(tag => selectable(tag.id));
    const matches = term
      ? fuzzysort.go(term, candidates, { key: "name", all: true }).map(result => result.obj)
      : candidates;
    const filtered = matches
      .filter(tag => !selectedTags.value.includes(tag.id))
      .map(tag => ({
        value: tag.id,
        label: tag.name,
        ancestors: getTagAncestors(tag.id),
      }));
    if (canCreate.value && !creating.value && term && !catalogById.value.has(term) && !nameExists(term)) {
      filtered.push({ value: "create-item", label: `${t("global.add")} ${term}`, ancestors: "" });
    }
    return filtered;
  });

  function chooseTag(id: string) {
    if (id === "create-item") {
      if (props.allowCreate) void createAndAdd(searchTerm.value);
    } else if (selectable(id) && !selectedTags.value.includes(id)) {
      selectedTags.value = [...selectedTags.value, id];
      searchTerm.value = "";
    }
  }

  async function createAndAdd(search: string) {
    const group = tenant.value;
    const session = auth.sessionVersion;
    const name = search.trim();
    if (
      !group ||
      readOnly.value ||
      !canCreate.value ||
      creating.value ||
      !name ||
      catalogById.value.has(name) ||
      nameExists(name)
    )
      return;
    if (utf8Length(name) > 255) {
      toast.error(t("components.tag.selector.name_too_long"));
      return;
    }
    const controller = new AbortController();
    const current = () =>
      request === controller && !controller.signal.aborted && group === tenant.value && auth.sessionVersion === session;
    request = controller;
    creating.value = true;
    emit("creating", true);
    try {
      const api = await nuxt.runWithContext(() => useUserApi(group));
      if (!current()) return;
      const { error, data } = await api.tags.create({ name, color: "", description: "", icon: "" }, controller.signal);
      if (!current()) return;
      if (error || typeof data?.id !== "string" || !data.id || typeof data.name !== "string") {
        toast.error(t("components.tag.create_modal.toast.create_failed"));
        return;
      }
      if (props.allowCreate) {
        createdTags.value = [...createdTags.value, data];
        emit("created", data.id);
        selectedTags.value = [...selectedTags.value, data.id];
      }
      if (searchTerm.value === search) searchTerm.value = "";
      toast.success(t("components.tag.create_modal.toast.create_success"));
      void tagStore.refresh(true).catch(error => console.error("Could not refresh tags", error));
    } catch {
      if (current()) toast.error(t("components.tag.create_modal.toast.create_failed"));
    } finally {
      if (current()) {
        request = undefined;
        creating.value = false;
        emit("creating", false);
      }
    }
  }
</script>
