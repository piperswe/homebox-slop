<script setup lang="ts">
  import { Check, ChevronsUpDown } from "lucide-vue-next";
  import { Button } from "~/components/ui/button";
  import { Command, CommandGroup, CommandInput, CommandItem, CommandList } from "~/components/ui/command";
  import { Label } from "~/components/ui/label";
  import { Popover, PopoverContent, PopoverTrigger } from "~/components/ui/popover";
  import { deviceZone, listedZones, searchZones } from "~/lib/time-zones";
  import { cn } from "~/lib/utils";

  const props = defineProps<{ label: string; /** What applies without a choice. */ none: string }>();
  /** Empty for no choice. A zone that this browser does not list stays as it is until another one is chosen. */
  const zone = defineModel<string>({ required: true });

  /** Also when the choice is the one that was there. */
  const emit = defineEmits<{ choose: [] }>();

  const id = useId();
  const open = ref(false);
  const search = ref("");
  watch(open, isOpen => {
    if (isOpen) search.value = "";
  });

  // Reka takes no empty value for an option.
  const NONE = "none";
  const device = deviceZone();
  const zones = [...new Set([device, ...listedZones()])];
  const options = computed(() => {
    const all = zone.value && !zones.includes(zone.value) ? [zone.value, ...zones] : zones;
    return searchZones(search.value, all);
  });
  const showNone = computed(() => props.none.toLowerCase().includes(search.value.trim().toLowerCase()));
  const name = (value: string) => value.replaceAll("_", " ");

  function choose(value: string) {
    zone.value = value;
    emit("choose");
    open.value = false;
  }
</script>

<template>
  <div class="flex flex-col gap-1">
    <Label :for="id" class="px-1">{{ label }}</Label>
    <Popover v-model:open="open">
      <PopoverTrigger as-child>
        <Button
          :id="id"
          type="button"
          variant="outline"
          role="combobox"
          :aria-expanded="open"
          :class="cn('w-full justify-between font-normal', !zone && 'text-placeholder')"
        >
          <span class="min-w-0 truncate">{{ zone ? name(zone) : none }}</span>
          <ChevronsUpDown class="ml-2 size-4 shrink-0 opacity-50" aria-hidden="true" />
        </Button>
      </PopoverTrigger>
      <PopoverContent class="w-[--reka-popper-anchor-width] p-0">
        <Command :ignore-filter="true" :model-value="zone || NONE">
          <CommandInput
            v-model="search"
            :placeholder="$t('components.form.time_zone.search')"
            :display-value="_ => ''"
          />
          <p v-if="!options.length && !showNone" class="py-6 text-center text-sm" role="status">
            {{ $t("components.form.time_zone.not_found") }}
          </p>
          <CommandList>
            <CommandGroup>
              <CommandItem v-if="showNone" :value="NONE" @select.prevent="choose('')">
                <Check :class="cn('mr-2 size-4 shrink-0', zone ? 'opacity-0' : 'opacity-100')" />
                {{ none }}
              </CommandItem>
              <CommandItem v-for="option in options" :key="option" :value="option" @select.prevent="choose(option)">
                <Check :class="cn('mr-2 size-4 shrink-0', zone === option ? 'opacity-100' : 'opacity-0')" />
                {{ name(option) }}
                <span v-if="option === device" class="ml-auto pl-2 text-muted-foreground">
                  {{ $t("components.form.time_zone.this_device") }}
                </span>
              </CommandItem>
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  </div>
</template>
