<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import { Button } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import MdiDelete from "~icons/mdi/delete";
  import { collectionMembersKey } from "~/composables/use-collection-members";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  useHead({ title: `HomeBox | ${t("collection.tabs.members")}` });

  const state = inject(collectionMembersKey);
  if (!state) throw new Error("Collection member state is unavailable");
  const { members, loading, error, load, canRemove, remove } = state;
</script>

<template>
  <div class="space-y-4">
    <AppPageHeader :level="2" :title="$t('collection.tabs.members')" class="mb-0" />
    <div v-if="loading" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
      {{ $t("global.loading") }}
    </div>

    <div v-else-if="error" class="space-y-2 rounded-md border bg-card p-4 text-sm">
      <p role="alert">{{ error }}</p>
      <Button variant="outline" size="sm" @click="load">{{ $t("global.retry") }}</Button>
    </div>

    <div v-else>
      <div v-if="!members.length" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
        {{ $t("collection.members.empty") }}
      </div>

      <div v-else class="scroll-bg overflow-x-auto rounded-md border bg-card">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{{ $t("collection.members.name") }}</TableHead>
              <TableHead class="hidden sm:table-cell">{{ $t("collection.members.email") }}</TableHead>
              <TableHead class="text-right sm:w-32">
                <span class="sr-only">{{ $t("global.actions") }}</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="user in members" :key="user.id">
              <TableCell>
                <div class="min-w-0">
                  {{ user.name }}
                  <!-- On a phone, a column of its own would push the button out of view. -->
                  <span class="block text-muted-foreground sm:hidden">{{ user.email }}</span>
                </div>
              </TableCell>
              <TableCell class="hidden sm:table-cell">{{ user.email }}</TableCell>
              <TableCell>
                <div class="ml-auto">
                  <TooltipProvider :delay-duration="0">
                    <Tooltip>
                      <TooltipTrigger as-child>
                        <Button
                          v-write-guard
                          variant="destructive"
                          size="icon"
                          :aria-label="$t('global.delete')"
                          :disabled="!canRemove(user.id)"
                          @click="remove(user.id)"
                        >
                          <MdiDelete class="size-4" />
                        </Button>
                      </TooltipTrigger>
                      <TooltipContent>
                        {{ $t("global.delete") }}
                      </TooltipContent>
                    </Tooltip>
                  </TooltipProvider>
                </div>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </div>
    </div>
  </div>
</template>
