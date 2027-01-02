<script setup lang="ts">
  import {
    Breadcrumb,
    BreadcrumbItem,
    BreadcrumbLink,
    BreadcrumbList,
    BreadcrumbSeparator,
  } from "@/components/ui/breadcrumb";

  /** Where a record is: links to everything it is in, the outermost first. */
  defineProps<{ parts: { id: string; name: string; type: string }[] }>();
</script>

<template>
  <Breadcrumb v-if="parts.length" class="min-w-0 max-w-full">
    <BreadcrumbList>
      <BreadcrumbItem v-for="(part, idx) in parts" :key="part.id" class="min-w-0">
        <BreadcrumbLink as-child class="text-muted-foreground hover:underline">
          <NuxtLink class="min-w-0 [overflow-wrap:anywhere]" :to="`/${part.type}/${part.id}`">{{ part.name }}</NuxtLink>
        </BreadcrumbLink>
        <BreadcrumbSeparator v-if="idx < parts.length - 1" />
      </BreadcrumbItem>
    </BreadcrumbList>
  </Breadcrumb>
</template>
