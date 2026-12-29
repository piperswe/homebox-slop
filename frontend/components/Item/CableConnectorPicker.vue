<script setup lang="ts">
  import { Check, ChevronDown } from "lucide-vue-next";
  import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "~/components/ui/command";
  import { Popover, PopoverContent, PopoverTrigger } from "~/components/ui/popover";
  import type { CablesConnector } from "~/lib/api/types/data-contracts";
  import { filterConnectors } from "~/lib/cable-connectors";
  import { controlBlocked } from "~/lib/form-select";
  import { cn } from "~/lib/utils";

  defineOptions({ inheritAttrs: false });
  // `any` adds an empty choice, which is not the same as the connector "unknown".
  const props = defineProps<{
    connectors: readonly CablesConnector[];
    any?: string;
  }>();
  const selected = defineModel<string>({ required: true });
  const emit = defineEmits<{ change: [key: string] }>();
  const { connectorLabel } = useCableDisplay();

  // List items cannot have an empty value.
  const ANY = "any";
  const open = ref(false);
  const search = ref("");
  const trigger = useTemplateRef<HTMLButtonElement>("trigger");
  const label = computed(() =>
    props.any !== undefined && !selected.value ? props.any : connectorLabel(selected.value, props.connectors)
  );
  const matches = computed(() => filterConnectors(props.connectors, search.value));

  function setOpen(value: boolean) {
    if (value && controlBlocked(trigger.value)) return;
    open.value = value;
    search.value = "";
  }

  function choose(key: string) {
    const changed = key !== selected.value && !controlBlocked(trigger.value);
    setOpen(false);
    if (!changed) return;
    selected.value = key;
    emit("change", key);
  }
</script>

<template>
  <Popover :open="open" @update:open="setOpen">
    <PopoverTrigger as-child>
      <button
        ref="trigger"
        v-bind="$attrs"
        type="button"
        role="combobox"
        :aria-expanded="open"
        :data-value="selected"
        class="cable-field flex items-center justify-between text-start"
        @keydown.down.prevent="setOpen(true)"
      >
        <span class="min-w-0 truncate">{{ label }}</span>
        <ChevronDown class="size-4 shrink-0 opacity-50" />
      </button>
    </PopoverTrigger>
    <PopoverContent class="w-[--reka-popper-anchor-width] min-w-56 p-0">
      <Command :ignore-filter="true" :model-value="selected || ANY">
        <CommandInput v-model="search" :placeholder="$t('cables.ui.search_connectors')" :display-value="_ => ''" />
        <CommandEmpty>{{ $t("cables.ui.no_connector") }}</CommandEmpty>
        <!-- The list is a layer of its own and would keep Escape to itself. -->
        <CommandList @escape-key-down="setOpen(false)">
          <CommandGroup>
            <CommandItem v-if="any !== undefined && !search" :value="ANY" data-value="" @select.prevent="choose('')">
              <Check :class="cn('mr-2 size-4 shrink-0', selected && 'opacity-0')" />
              {{ any }}
            </CommandItem>
            <CommandItem
              v-for="connector in matches"
              :key="connector.key"
              :value="connector.key"
              :data-value="connector.key"
              @select.prevent="choose(connector.key)"
            >
              <Check :class="cn('mr-2 size-4 shrink-0', selected !== connector.key && 'opacity-0')" />
              {{ connector.label }}
            </CommandItem>
          </CommandGroup>
        </CommandList>
      </Command>
    </PopoverContent>
  </Popover>
</template>
