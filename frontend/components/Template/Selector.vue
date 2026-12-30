<template>
  <!-- Compact mode: a small button -->
  <!-- The tooltip sits on the button itself, so it also shows on keyboard focus.
       The popover gets an explicit anchor: otherwise its trigger, nested in the
       tooltip trigger, would register with the tooltip and the list would open
       off-screen. -->
  <Popover v-if="compact" v-model:open="open">
    <PopoverAnchor as-child>
      <span class="inline-flex">
        <TooltipProvider :delay-duration="0">
          <Tooltip>
            <TooltipTrigger as-child>
              <PopoverTrigger as-child>
                <Button
                  :id="id"
                  variant="outline"
                  size="sm"
                  role="combobox"
                  :aria-expanded="open"
                  :aria-label="$t('components.template.apply_template')"
                  :class="value ? 'border-primary text-primary' : ''"
                >
                  <MdiFileDocumentOutline aria-hidden="true" />
                  {{ $t("components.entity.create_modal.template") }}
                </Button>
              </PopoverTrigger>
            </TooltipTrigger>
            <TooltipContent>
              <p>{{ $t("components.template.apply_template") }}</p>
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      </span>
    </PopoverAnchor>
    <PopoverContent class="w-72 p-0" align="end">
      <Command :ignore-filter="true" :model-value="selectedId">
        <CommandInput
          v-model="search"
          :placeholder="$t('components.template.selector.search')"
          :display-value="_ => ''"
        />
        <p v-if="!filteredTemplates.length" class="py-6 text-center text-sm" role="status">
          {{ $t("components.template.selector.not_found") }}
        </p>
        <CommandList>
          <CommandGroup>
            <CommandItem
              v-for="template in filteredTemplates"
              :key="template.id"
              :value="template.id"
              @select="selectTemplate(template)"
            >
              <Check :class="cn('mr-2 h-4 w-4', value?.id === template.id ? 'opacity-100' : 'opacity-0')" />
              <div class="flex w-full flex-col">
                <div>{{ template.name }}</div>
                <div v-if="template.description" class="mt-1 line-clamp-1 text-xs text-muted-foreground">
                  {{ template.description }}
                </div>
              </div>
            </CommandItem>
          </CommandGroup>
          <CommandSeparator v-if="showClear && filteredTemplates.length" />
          <CommandGroup v-if="showClear">
            <CommandItem value="clear-selection" @select="clearSelection">
              <div class="flex w-full">
                {{ $t("components.template.selector.clear") }}
              </div>
            </CommandItem>
          </CommandGroup>
        </CommandList>
      </Command>
    </PopoverContent>
  </Popover>

  <!-- Full mode: label + full-width button -->
  <div v-else class="flex flex-col gap-1">
    <Label :for="id" class="px-1">{{ $t("components.template.selector.label") }}</Label>

    <Popover v-model:open="open">
      <PopoverTrigger as-child>
        <Button
          :id="id"
          variant="outline"
          role="combobox"
          :aria-expanded="open"
          :class="cn('w-full justify-between', !value?.name && 'text-placeholder')"
        >
          {{ value && value.name ? value.name : $t("components.template.selector.select") }}
          <ChevronsUpDown class="ml-2 size-4 shrink-0 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent class="w-[--reka-popper-anchor-width] p-0">
        <Command :ignore-filter="true" :model-value="selectedId">
          <CommandInput
            v-model="search"
            :placeholder="$t('components.template.selector.search')"
            :display-value="_ => ''"
          />
          <p v-if="!filteredTemplates.length" class="py-6 text-center text-sm" role="status">
            {{ $t("components.template.selector.not_found") }}
          </p>
          <CommandList>
            <CommandGroup>
              <CommandItem
                v-for="template in filteredTemplates"
                :key="template.id"
                :value="template.id"
                @select="selectTemplate(template)"
              >
                <Check :class="cn('mr-2 h-4 w-4', value?.id === template.id ? 'opacity-100' : 'opacity-0')" />
                <div class="flex w-full flex-col">
                  <div>{{ template.name }}</div>
                  <div v-if="template.description" class="mt-1 line-clamp-1 text-xs text-muted-foreground">
                    {{ template.description }}
                  </div>
                </div>
              </CommandItem>
            </CommandGroup>
            <CommandSeparator v-if="showClear && filteredTemplates.length" />
            <CommandItem v-if="showClear" value="clear-selection" @select="clearSelection">
              <X :class="cn('mr-2 h-4 w-4')" />
              <div class="flex w-full">
                <span>{{ $t("components.template.selector.clear") }}</span>
              </div>
            </CommandItem>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  </div>
</template>

<script setup lang="ts">
  import { Check, ChevronsUpDown, X } from "lucide-vue-next";
  import fuzzysort from "fuzzysort";
  import { Button } from "~/components/ui/button";
  import {
    Command,
    CommandGroup,
    CommandInput,
    CommandItem,
    CommandList,
    CommandSeparator,
  } from "~/components/ui/command";
  import { Label } from "~/components/ui/label";
  import { PopoverAnchor } from "reka-ui";
  import { Popover, PopoverContent, PopoverTrigger } from "~/components/ui/popover";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "~/components/ui/tooltip";
  import { cn } from "~/lib/utils";
  import type { EntityTemplateSummary } from "~~/lib/api/types/data-contracts";
  import MdiFileDocumentOutline from "~icons/mdi/file-document-outline";

  type Props = {
    modelValue?: EntityTemplateSummary | null;
    compact?: boolean;
  };

  const props = defineProps<Props>();
  const emit = defineEmits(["update:modelValue", "template-selected"]);

  const { compact } = toRefs(props);
  const open = ref(false);
  const search = ref("");
  const id = useId();
  const value = useVModel(props, "modelValue", emit);
  const selectedId = computed(() => value.value?.id ?? "");

  const api = useUserApi();

  const { data: templates } = useAsyncData("templates-selector", async () => {
    const { data, error } = await api.templates.getAll();
    if (error) {
      return [];
    }
    return data;
  });

  function selectTemplate(template: EntityTemplateSummary) {
    if (value.value?.id !== template.id) {
      value.value = template;
      emit("template-selected", template);
    }
    open.value = false;
  }

  function clearSelection() {
    value.value = null;
    emit("template-selected", null);
    search.value = "";
    open.value = false;
  }

  const query = computed(() => search.value.trim());
  const showClear = computed(() => !!value.value && !query.value);
  const filteredTemplates = computed(() => {
    if (!templates.value) return [];
    const filtered = fuzzysort.go(query.value, templates.value, { key: "name", all: true }).map(i => i.obj);
    return filtered;
  });

  watch(
    () => value.value,
    () => {
      if (!value.value) {
        search.value = "";
      }
    }
  );
</script>
