<template>
  <div class="flex flex-col gap-1">
    <Label :for="id" class="px-1">
      {{ label ?? $t("components.location.selector.parent_location") }}
    </Label>

    <Popover v-model:open="open">
      <div class="relative">
        <PopoverTrigger as-child>
          <Button
            :id="id"
            ref="trigger"
            type="button"
            variant="outline"
            role="combobox"
            :aria-expanded="open"
            :aria-invalid="error ? true : undefined"
            :aria-describedby="error ? `${id}-error` : undefined"
            :class="
              cn(
                'w-full justify-between',
                !(selectedId && value?.name) && 'text-placeholder',
                error && 'border-destructive'
              )
            "
          >
            <span :class="cn('min-w-0 flex-auto truncate text-left', selectedId && 'pr-8')">
              {{ selectedId && value?.name ? value.name : $t("components.location.selector.select_location") }}
            </span>
            <ChevronsUpDown class="ml-2 size-4 shrink-0 opacity-50" />
          </Button>
        </PopoverTrigger>
        <button
          v-if="selectedId"
          type="button"
          class="absolute right-10 top-1/2 -translate-y-1/2 rounded p-1 hover:bg-primary/20"
          :aria-label="$t('components.location.selector.clear')"
          @click="clearSelection"
        >
          <X class="size-4" />
        </button>
      </div>
      <PopoverContent class="w-[--reka-popper-anchor-width] p-0">
        <Command :ignore-filter="true" :model-value="selectedId">
          <CommandInput
            v-model="search"
            :placeholder="$t('components.location.selector.search_location')"
            :display-value="_ => ''"
          />
          <CommandEmpty>{{ $t("components.location.selector.no_location_found") }}</CommandEmpty>
          <CommandList>
            <CommandGroup>
              <CommandItem
                v-for="location in filteredLocations"
                :key="location.id"
                :value="location.id"
                @select.prevent="selectLocation(location.id)"
              >
                <Check :class="cn('mr-2 h-4 w-4', selectedId === location.id ? 'opacity-100' : 'opacity-0')" />
                <div>
                  <div class="flex w-full">
                    {{ location.name }}
                  </div>
                  <div v-if="location.name !== location.treeString" class="mt-1 text-xs text-muted-foreground">
                    {{ location.treeString }}
                  </div>
                </div>
              </CommandItem>
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
    <p v-if="error" :id="`${id}-error`" role="alert" class="px-1 text-sm text-destructive">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
  import { Check, ChevronsUpDown, X } from "lucide-vue-next";
  import { Button } from "~/components/ui/button";
  import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "~/components/ui/command";
  import { Label } from "~/components/ui/label";
  import { Popover, PopoverContent, PopoverTrigger } from "~/components/ui/popover";
  import { cn } from "~/lib/utils";
  import type { EntitySummary } from "~~/lib/api/types/data-contracts";
  import { filterLocations, resolveLocationSelection, useFlatLocations } from "~~/composables/use-location-helpers";

  type Props = {
    modelValue?: EntitySummary | null;
    currentLocation?: EntitySummary | null;
    label?: string;
    /** Why the choice cannot be used as it is. */
    error?: string;
  };

  const props = defineProps<Props>();
  const emit = defineEmits(["update:modelValue", "close"]);

  const open = ref(false);
  const search = ref("");
  const id = useId();
  const trigger = useTemplateRef<InstanceType<typeof Button>>("trigger");
  defineExpose({ focus: () => (trigger.value?.$el as HTMLElement | undefined)?.focus() });
  const store = useLocationStore();
  const locations = useFlatLocations(() => props.currentLocation);
  const value = useVModel(props, "modelValue", emit);
  const selectedId = computed(() => value.value?.id ?? "");
  const summaries = computed(() => new Map(store.allLocations.map(location => [location.id, location])));

  function selectLocation(id: string) {
    // Tree entries are display projections, not EntitySummary. A stale or
    // not-yet-loaded tree must not emit a partial or excluded parent.
    const location = resolveLocationSelection(id, filteredLocations.value, summaries.value);
    if (!location) return;
    if (selectedId.value !== id) value.value = location;
    // Re-selecting (e.g. Enter on the initially highlighted location) is a
    // no-op. Clearing is explicit via the separate clear control.
    open.value = false;
  }

  function clearSelection() {
    value.value = null;
    search.value = "";
    open.value = false;
  }

  const filteredLocations = computed(() => {
    return filterLocations(search.value, locations.value).filter(location => summaries.value.has(location.id));
  });

  // A newly opened list must reveal its selected option, not a stale filter.
  watch(open, isOpen => {
    if (isOpen) return;
    search.value = "";
    emit("close");
  });
  watch(selectedId, id => {
    if (!id) search.value = "";
  });
</script>
