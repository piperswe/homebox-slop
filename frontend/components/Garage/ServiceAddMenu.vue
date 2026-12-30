<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiPlus from "~icons/mdi/plus";
  import { Button } from "~/components/ui/button";
  import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuGroup,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuTrigger,
  } from "~/components/ui/dropdown-menu";

  export type ServiceAddChoice = {
    id: string;
    label: string;
    help: string;
    /** Why the choice cannot be used now. */
    unavailable?: string;
  };

  defineProps<{ groups: { id: string; label: string; choices: ServiceAddChoice[] }[] }>();
  const emit = defineEmits<{ select: [id: string] }>();
  const { t } = useI18n();
  const id = useId();
  let chosen: string | undefined;

  function choose(event: Event, choice: ServiceAddChoice) {
    // The choice stays focusable, so that the reason can be read.
    if (choice.unavailable) event.preventDefault();
    else chosen = choice.id;
  }

  // The menu holds the focus until it is gone, so only now can the editor take it.
  function closed(event: Event) {
    if (!chosen) return;
    event.preventDefault();
    emit("select", chosen);
    chosen = undefined;
  }
</script>

<template>
  <DropdownMenu>
    <DropdownMenuTrigger as-child>
      <Button v-write-guard variant="outline" :aria-label="t('service_log.add.menu')">
        <MdiPlus />
        {{ t("global.add") }}
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent
      align="end"
      :collision-padding="8"
      class="max-h-[--reka-dropdown-menu-content-available-height] w-[min(24rem,calc(100vw-1rem))] overflow-y-auto"
      @close-auto-focus="closed"
    >
      <DropdownMenuGroup v-for="group in groups" :key="group.id">
        <DropdownMenuLabel>{{ group.label }}</DropdownMenuLabel>
        <DropdownMenuItem
          v-for="choice in group.choices"
          :key="choice.id"
          as-child
          class="flex-col items-start gap-0"
          @select="choose($event, choice)"
        >
          <div
            :aria-disabled="choice.unavailable ? true : undefined"
            :aria-labelledby="`${id}-${choice.id}`"
            :aria-describedby="`${id}-${choice.id}-help`"
          >
            <span
              :id="`${id}-${choice.id}`"
              class="font-medium"
              :class="{ 'text-muted-foreground': choice.unavailable }"
              >{{ choice.label }}</span
            >
            <span :id="`${id}-${choice.id}-help`" class="text-xs text-muted-foreground">{{
              choice.unavailable ?? choice.help
            }}</span>
          </div>
        </DropdownMenuItem>
      </DropdownMenuGroup>
    </DropdownMenuContent>
  </DropdownMenu>
</template>
