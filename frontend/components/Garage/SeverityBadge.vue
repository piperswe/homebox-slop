<script setup lang="ts">
  import { Badge } from "~/components/ui/badge";
  import MdiAlertOctagon from "~icons/mdi/alert-octagon";
  import MdiAlert from "~icons/mdi/alert";
  import MdiAlertCircleOutline from "~icons/mdi/alert-circle-outline";
  import MdiArrowDown from "~icons/mdi/arrow-down";

  const props = defineProps<{ severity: string; resolved?: boolean }>();
  const looks = {
    critical: { icon: MdiAlertOctagon, variant: "destructive" },
    high: { icon: MdiAlert, variant: "destructive" },
    moderate: { icon: MdiAlertCircleOutline, variant: "secondary" },
    low: { icon: MdiArrowDown, variant: "outline" },
  } as const;
  const look = computed(() => looks[props.severity as keyof typeof looks] ?? looks.low);
</script>

<template>
  <!-- A resolved issue keeps the word, but no longer asks for attention. -->
  <Badge :variant="resolved ? 'outline' : look.variant" class="gap-1 whitespace-nowrap">
    <component :is="look.icon" class="size-3.5" aria-hidden="true" />
    {{ $t(`garage.issues.severity.${severity}`) }}
  </Badge>
</template>
