<template>
  <Popover>
    <PopoverTrigger as-child>
      <Button size="sm" variant="outline" class="group/filter">
        {{ label }} {{ len }}
        <MdiChevronDown class="transition-transform group-data-[state=open]/filter:rotate-180" />
      </Button>
    </PopoverTrigger>
    <!-- The available size keeps the search box and the checkboxes on a small screen. -->
    <PopoverContent
      class="z-40 flex max-h-[--reka-popover-content-available-height] max-w-[--reka-popover-content-available-width] flex-col p-0"
    >
      <div class="shrink-0 p-4 shadow-sm">
        <Input
          v-model="search"
          type="text"
          :placeholder="$t('components.search.filter.search_placeholder')"
          :aria-label="$t('components.search.filter.search_in', { filter: label })"
        />
      </div>
      <div class="max-h-72 min-h-0 divide-y overflow-y-auto">
        <Label
          v-for="v in selectedView"
          :key="v.id"
          class="flex cursor-pointer justify-between gap-2 px-4 py-2 text-sm hover:bg-accent hover:text-accent-foreground"
        >
          <div class="min-w-0 break-words">
            <div>{{ v.name }}</div>
            <div v-if="v.treeString && v.treeString !== v.name" class="text-xs text-muted-foreground">
              {{ v.treeString }}
            </div>
          </div>
          <Checkbox
            class="shrink-0"
            :model-value="true"
            @update:model-value="_ => (selected = selected.filter(s => s.id !== v.id))"
          />
        </Label>
        <hr v-if="selectedView.length > 0 && unselected.length > 0" />
        <Label
          v-for="v in unselected"
          :key="v.id"
          class="flex cursor-pointer justify-between gap-2 px-4 py-2 text-sm hover:bg-accent hover:text-accent-foreground"
        >
          <div class="min-w-0 break-words">
            <div>{{ v.name }}</div>
            <div v-if="v.treeString && v.treeString !== v.name" class="text-xs text-muted-foreground">
              {{ v.treeString }}
            </div>
          </div>
          <Checkbox class="shrink-0" :model-value="false" @update:model-value="_ => (selected = [...selected, v])" />
        </Label>
      </div>
    </PopoverContent>
  </Popover>
</template>

<script setup lang="ts">
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
  import { Button } from "@/components/ui/button";
  import { Checkbox } from "@/components/ui/checkbox";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";

  type Props = {
    label?: string;
    options: {
      name: string;
      id: string;
      treeString?: string;
    }[];
    modelValue?: {
      name: string;
      id: string;
      treeString?: string;
    }[];
  };

  const search = ref("");
  const searchFold = computed(() => search.value.trim().toLowerCase());

  const emit = defineEmits(["update:modelValue"]);
  const props = withDefaults(defineProps<Props>(), {
    label: "",
    modelValue: () => [],
  });

  const len = computed(() => {
    return selected.value.length > 0 ? `(${selected.value.length})` : "";
  });

  const selected = useVModel(props, "modelValue", emit);
  const matches = (option: Props["options"][number]) =>
    [option.name, option.treeString ?? ""].some(text => text.toLowerCase().includes(searchFold.value));

  // What was chosen may come from an address, which has no path; the option does.
  const optionsById = computed(() => new Map(props.options.map(option => [option.id, option])));
  const selectedView = computed(() =>
    selected.value.map(value => optionsById.value.get(value.id) ?? value).filter(matches)
  );
  const unselected = computed(() =>
    props.options.filter(option => matches(option) && selected.value.every(value => value.id !== option.id))
  );
</script>
