<template>
  <Popover v-model:open="open">
    <!-- Inside the tooltip the popover would take the tooltip's anchor and open off screen. -->
    <PopoverAnchor as-child>
      <div class="min-w-0">
        <Tooltip>
          <TooltipTrigger as-child>
            <PopoverTrigger as-child>
              <Button
                variant="outline"
                role="combobox"
                :aria-expanded="open"
                :size="collapsed ? 'icon' : undefined"
                :class="
                  collapsed
                    ? 'size-10'
                    : cn(
                        'w-full min-w-0 justify-between drop-shadow-md',
                        isMobile && 'h-11',
                        !selectedCollection?.name && 'text-placeholder'
                      )
                "
                :aria-label="t('components.collection.selector.select_collection')"
                :aria-describedby="nameId"
              >
                <MdiHomeGroup v-if="collapsed" class="size-5" />
                <template v-else>
                  <span class="min-w-0 truncate">{{ name }}</span>
                  <ChevronsUpDown class="ml-2 size-4 shrink-0 opacity-50" />
                </template>
              </Button>
            </PopoverTrigger>
          </TooltipTrigger>
          <!-- The phone sheet focuses this button as it opens, which would show the tooltip each time. -->
          <!-- Without the label, screen readers keep the text it had when it opened. -->
          <TooltipContent
            v-if="!open && !isMobile"
            side="right"
            :aria-label="name"
            class="max-w-xs [overflow-wrap:anywhere]"
          >
            {{ name }}
          </TooltipContent>
        </Tooltip>
      </div>
    </PopoverAnchor>
    <!-- The accessible name says what the control does, so the choice is its description. -->
    <span :id="nameId" class="hidden">{{ name }}</span>
    <PopoverContent :class="[collapsed ? 'min-w-48 p-0' : 'w-[--reka-popper-anchor-width] p-0']">
      <Command :model-value="selectedCollection?.id ?? ''" :ignore-filter="true">
        <CommandInput
          v-model="search"
          :placeholder="t('components.collection.selector.search_collections')"
          :display-value="_ => ''"
        />
        <CommandEmpty>{{ t("components.collection.selector.no_collection_found") }}</CommandEmpty>
        <CommandList>
          <CommandGroup
            v-if="filteredCollections.length > 0"
            :heading="t('components.collection.selector.your_collections')"
          >
            <CommandItem
              v-for="collection in filteredCollections"
              :key="collection.id"
              :value="collection.id"
              @select="selectCollection(collection)"
            >
              <Check
                :class="
                  cn('mr-2 size-4 shrink-0', selectedCollection?.id === collection.id ? 'opacity-100' : 'opacity-0')
                "
              />
              <span class="min-w-0 flex-1 [overflow-wrap:anywhere]">{{ collection.name }}</span>
            </CommandItem>
          </CommandGroup>
        </CommandList>
        <div class="grid border-t p-1">
          <Button
            variant="ghost"
            type="button"
            class="justify-start"
            @click="openCollectionDialog(DialogID.CreateCollection)"
          >
            <Plus class="mr-2 size-4" /> {{ t("components.collection.selector.create_collection") }}
          </Button>
          <Button
            variant="ghost"
            type="button"
            class="justify-start"
            @click="openCollectionDialog(DialogID.JoinCollection)"
          >
            <UserPlus class="mr-2 size-4" /> {{ t("components.collection.selector.join_collection") }}
          </Button>
          <Button as-child variant="ghost" class="justify-start">
            <NuxtLink to="/collection/members" @click="open = false">
              <Settings class="mr-2 size-4" />
              {{ t("components.collection.selector.collection_options") }}
            </NuxtLink>
          </Button>
        </div>
      </Command>
    </PopoverContent>
  </Popover>
</template>

<script setup lang="ts">
  import { Check, ChevronsUpDown, Plus, UserPlus, Settings } from "lucide-vue-next";
  import MdiHomeGroup from "~icons/mdi/home-group";
  import fuzzysort from "fuzzysort";
  import { Button } from "~/components/ui/button";
  import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "~/components/ui/command";
  import { Popover, PopoverAnchor, PopoverContent, PopoverTrigger } from "~/components/ui/popover";
  import { Tooltip, TooltipContent, TooltipTrigger } from "~/components/ui/tooltip";
  import { cn } from "~/lib/utils";
  import { ref, computed, watch, onMounted } from "vue";
  import { useSidebar } from "@/components/ui/sidebar/utils";
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { useDialog } from "~/components/ui/dialog-provider";

  const { openDialog } = useDialog();

  const { t } = useI18n();

  const open = ref(false);
  const search = ref("");

  const { collections, selectedCollection, load, set } = useCollections();
  const collectionsList = computed(() => collections.value);

  function openCollectionDialog(id: DialogID.CreateCollection | DialogID.JoinCollection) {
    open.value = false;
    openDialog(id);
  }

  async function selectCollection(collection: CollectionSummary) {
    open.value = false;
    if (selectedCollection.value?.id === collection.id) return;
    // A page with unsaved work may ask its owner first.
    if (!(await mayIssueCollectionSwitch())) return;
    set(collection.id);
    window.location.reload();
  }

  // The phone sheet is never collapsed, whatever the desktop sidebar's saved state.
  const { state, isMobile } = useSidebar();
  const collapsed = computed(() => state.value === "collapsed" && !isMobile.value);

  const nameId = useId();
  const name = computed(() => selectedCollection.value?.name || t("components.collection.selector.select_collection"));

  const filteredCollections = computed(() => {
    const filtered = fuzzysort
      .go(search.value.trim(), collectionsList.value, { key: "name", all: true })
      .map(i => i.obj);
    return filtered;
  });

  // Reset search when value is cleared
  watch(
    () => selectedCollection.value?.id,
    () => {
      if (!selectedCollection.value) {
        search.value = "";
      }
    }
  );

  onMounted(() => {
    load();
  });
</script>
