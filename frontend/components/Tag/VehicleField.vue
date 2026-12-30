<script setup lang="ts">
  import { Checkbox } from "@/components/ui/checkbox";
  import { Label } from "@/components/ui/label";

  const isVehicle = defineModel<boolean>({ required: true });
  const id = useId();
</script>

<template>
  <div class="flex items-start gap-2 py-1 coarse:items-center">
    <Checkbox :id="id" v-model="isVehicle" :aria-describedby="`${id}-hint`" />
    <div class="flex flex-col">
      <Label :for="id">{{ $t("tags.is_vehicle") }}</Label>
      <span :id="`${id}-hint`" class="text-xs text-muted-foreground">{{ $t("tags.is_vehicle_hint") }}</span>
    </div>
  </div>
</template>
