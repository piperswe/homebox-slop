<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import { Badge } from "@/components/ui/badge";
  import { Button, buttonVariants } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import MdiAccountRemove from "~icons/mdi/account-remove";
  import MdiLogout from "~icons/mdi/logout";
  import MdiPlus from "~icons/mdi/plus";
  import { collectionMembersKey } from "~/composables/use-collection-members";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  usePageTitle(() => t("collection.tabs.members"));

  const state = inject(collectionMembersKey);
  if (!state) throw new Error("Collection member state is unavailable");
  const { members, loading, error, load, role, busy, canRemove, remove } = state;
  const auth = useAuthContext();

  const rows = computed(() =>
    members.value.map(member => {
      const self = member.id === auth.user?.id;
      return {
        ...member,
        self,
        role: t(member.role === "owner" ? "collection.members.owner" : "collection.members.member"),
        // Nobody removes the last owner, and only an owner removes others.
        action: canRemove(member.id)
          ? self
            ? t("collection.leave_collection")
            : t("collection.members.remove", { name: member.name })
          : "",
      };
    })
  );
</script>

<template>
  <div class="space-y-4">
    <AppPageHeader :level="2" :title="$t('collection.tabs.members')" class="mb-0">
      <template v-if="role === 'owner'" #actions>
        <!-- The link of an invite is shown there, and only once. -->
        <NuxtLink v-write-guard to="/collection/invites?add=1" :class="buttonVariants()">
          <MdiPlus aria-hidden="true" />
          {{ $t("collection.create_invite") }}
        </NuxtLink>
      </template>
    </AppPageHeader>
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
        <Table class="[&_th]:hyphens-none [&_th]:[overflow-wrap:normal]">
          <TableHeader>
            <TableRow>
              <TableHead>{{ $t("collection.members.name") }}</TableHead>
              <TableHead class="hidden sm:table-cell">{{ $t("collection.members.email") }}</TableHead>
              <TableHead class="hidden sm:table-cell">{{ $t("collection.members.role") }}</TableHead>
              <TableHead class="w-16 text-right sm:w-32">
                <span class="sr-only">{{ $t("global.actions") }}</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="user in rows" :key="user.id">
              <TableCell>
                <div class="min-w-0 [overflow-wrap:anywhere]">
                  {{ user.name }}
                  <Badge v-if="user.self" variant="outline" class="ml-1">{{ $t("collection.members.you") }}</Badge>
                  <!-- On a phone, columns of their own would push the button out of view. -->
                  <span class="block text-muted-foreground sm:hidden">{{ user.email }}</span>
                  <span class="block text-muted-foreground sm:hidden">{{ user.role }}</span>
                </div>
              </TableCell>
              <TableCell class="hidden sm:table-cell">{{ user.email }}</TableCell>
              <TableCell class="hidden sm:table-cell">{{ user.role }}</TableCell>
              <TableCell class="text-right">
                <TooltipProvider v-if="user.action" :delay-duration="0">
                  <Tooltip>
                    <TooltipTrigger as-child>
                      <Button
                        v-write-guard
                        variant="destructive-outline"
                        size="icon"
                        :aria-label="user.action"
                        :disabled="busy"
                        @click="remove(user.id)"
                      >
                        <component :is="user.self ? MdiLogout : MdiAccountRemove" class="size-4" />
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>{{ user.action }}</TooltipContent>
                  </Tooltip>
                </TooltipProvider>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </div>
    </div>
  </div>
</template>
