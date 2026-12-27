<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID, type NoParamDialogIDs } from "@/components/ui/dialog-provider/utils";
  import {
    CommandDialog,
    CommandEmpty,
    CommandGroup,
    CommandInput,
    CommandItem,
    CommandList,
    CommandSeparator,
  } from "~/components/ui/command";
  import { Shortcut } from "~/components/ui/shortcut";
  import { useDialog, useDialogHotkey } from "~/components/ui/dialog-provider";

  export type QuickMenuAction =
    | { text: string; href: string; type: "navigate" }
    | { text: string; dialogId: DialogID; shortcut: string; type: "create"; id?: number };

  const props = defineProps({
    actions: {
      type: Array as PropType<QuickMenuAction[]>,
      required: false,
      default: () => [],
    },
  });

  const { t } = useI18n();
  const { closeDialog, openDialog } = useDialog();

  useDialogHotkey(DialogID.QuickMenu, { code: "Backquote", ctrl: true });

  function runCreate(action: Extract<QuickMenuAction, { type: "create" }>) {
    if (action.dialogId === DialogID.CreateEntity) {
      if (action.id !== 0 && action.id !== 1) return;
      openDialog(DialogID.CreateEntity, { params: { baseType: action.id === 0 ? "item" : "location" } });
    } else {
      openDialog(action.dialogId as NoParamDialogIDs);
    }
  }

  function onKeydown(event: KeyboardEvent) {
    if (event.key === "Escape") {
      event.preventDefault();
      closeDialog(DialogID.QuickMenu);
      return;
    }
    if (!event.shiftKey || event.ctrlKey || event.altKey || event.metaKey || event.repeat) return;
    const action = props.actions
      .filter(action => action.type === "create")
      .find(action => event.code === `Digit${action.shortcut.replace("Shift+", "")}`);
    if (action) {
      event.preventDefault();
      event.stopPropagation();
      runCreate(action);
    }
  }

  // The combobox input must reference its listbox; the generated aria-controls
  // is empty here, so point it at the rendered list explicitly.
  const listRef = ref<{ $el?: HTMLElement } | null>(null);
  const listId = computed(() => listRef.value?.$el?.id || undefined);
</script>

<template>
  <CommandDialog :dialog-id="DialogID.QuickMenu" :title="t('components.quick_menu.title')">
    <CommandInput
      :placeholder="t('components.quick_menu.shortcut_hint')"
      :aria-label="t('components.quick_menu.title')"
      :aria-controls="listId"
      @keydown="onKeydown"
    />
    <CommandList ref="listRef" :aria-label="t('components.quick_menu.title')">
      <CommandSeparator />
      <CommandEmpty>{{ t("components.quick_menu.no_results") }}</CommandEmpty>
      <CommandGroup :heading="t('global.create')">
        <CommandItem
          v-for="(create, i) in props.actions.filter(item => item.type === 'create')"
          :key="`$global.create_${i + 1}`"
          :value="create.text"
          :aria-label="create.text"
          :aria-keyshortcuts="create.shortcut"
          @select="
            e => {
              e.preventDefault();
              runCreate(create);
            }
          "
        >
          {{ create.text }}
          <Shortcut v-if="'shortcut' in create" class="ml-auto" size="sm" :keys="create.shortcut.split('+')" />
        </CommandItem>
      </CommandGroup>
      <CommandSeparator />
      <CommandGroup :heading="t('global.navigate')">
        <CommandItem
          v-for="(navigate, i) in props.actions.filter(item => item.type === 'navigate')"
          :key="navigate.text"
          :value="`global.navigate_${i + 1}`"
          @select="
            () => {
              closeDialog(DialogID.QuickMenu);
              navigateTo(navigate.href);
            }
          "
        >
          {{ navigate.text }}
        </CommandItem>
        <CommandItem
          value="scanner"
          @select="
            () => {
              closeDialog(DialogID.QuickMenu);
              openDialog(DialogID.Scanner);
            }
          "
        >
          {{ t("menu.scanner") }}
        </CommandItem>
      </CommandGroup>
    </CommandList>
  </CommandDialog>
</template>
