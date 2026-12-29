<script setup lang="ts">
  import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import type { SetupChoice } from "~/lib/item-detail";

  const props = defineProps<{
    itemId: string;
    itemName: string;
    choices: SetupChoice[];
  }>();
  const { closeDialog } = useDialog();
  const route = useRoute();
  const groups = computed(() =>
    [
      {
        title: "item_setup.becomes",
        choices: ["vehicle", "cable", "wheels"] as const,
      },
      {
        title: "item_setup.keeps",
        choices: ["equipment", "ownership", "issues", "plans"] as const,
      },
    ]
      .map(group => ({
        ...group,
        choices: group.choices.filter(choice => props.choices.includes(choice)),
      }))
      .filter(group => group.choices.length)
  );

  async function open(choice: SetupChoice) {
    const path = "/item/" + props.itemId;
    closeDialog(DialogID.ItemSetup);
    if (choice === "vehicle") {
      await navigateTo({
        path: path + "/edit",
        query: { setup: "vehicle" },
        state: { itemReturn: route.fullPath },
      });
      return;
    }
    const target = {
      cable: "?tab=equipment#cable-profile",
      wheels: "?tab=equipment&section=wheels",
      equipment: "?tab=equipment",
      ownership: "?tab=ownership&section=warranties",
      issues: "?tab=issues",
      plans: "?tab=maintenance&section=plans",
    }[choice];
    await navigateTo(path + target);
  }
</script>

<template>
  <Dialog :dialog-id="DialogID.ItemSetup">
    <DialogContent class="max-h-[calc(100dvh-2rem)] overflow-y-auto">
      <DialogHeader>
        <DialogTitle>{{ $t("item_setup.title", { name: itemName }) }}</DialogTitle>
        <DialogDescription>{{ $t("item_setup.description") }}</DialogDescription>
      </DialogHeader>
      <section v-for="group in groups" :key="group.title" class="space-y-2">
        <h3 class="text-sm font-semibold">{{ $t(group.title) }}</h3>
        <button
          v-for="choice in group.choices"
          :key="choice"
          v-write-guard
          type="button"
          class="block w-full rounded-md border p-3 text-left hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          @click="open(choice)"
        >
          <span class="block font-medium">{{ $t(`item_setup.choices.${choice}.label`) }}</span>
          <span class="block text-sm text-muted-foreground">{{ $t(`item_setup.choices.${choice}.hint`) }}</span>
        </button>
      </section>
    </DialogContent>
  </Dialog>
</template>
