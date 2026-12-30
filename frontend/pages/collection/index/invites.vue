<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
  import { Button } from "@/components/ui/button";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import MdiPlus from "~icons/mdi/plus";
  import MdiDelete from "~icons/mdi/delete";
  import MdiLinkPlus from "~icons/mdi/link-plus";
  import { toast } from "@/components/ui/sonner";
  import { useUserApi } from "~/composables/use-api";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import CopyText from "@/components/global/CopyText.vue";
  import type { GroupInvitation, RepoGroupInvitation } from "~~/lib/api/types/data-contracts";
  import { collectionMembersKey, collectionRequestError } from "~/composables/use-collection-members";

  definePageMeta({
    middleware: ["auth"],
  });

  type Invitation = GroupInvitation | (RepoGroupInvitation & { token?: never });

  const { t } = useI18n();

  usePageTitle(() => t("collection.tabs.invites"));

  const nuxt = useNuxtApp();
  const { openDialog, closeDialog } = useDialog();
  const confirm = useConfirm();
  const { selectedId } = useCollections();
  const auth = useAuthContext();
  const role = inject(collectionMembersKey)?.role;
  // The server takes no invite from anyone else, nor lets them delete one.
  const readsOnly = computed(() => role?.value === "member");
  const localInvites = ref<GroupInvitation[]>([]);
  const baseUrl = new URL(useAppBase(), window.location.origin).toString();
  const loading = ref(true);
  const invites = ref<RepoGroupInvitation[]>([]);
  const error = ref<string | null>(null);
  const removing = ref<string | null>(null);
  const deleted = new Set<string>();
  const now = ref(Date.now());
  let scopeRevision = 0;
  let request: AbortController | undefined;

  function expiry(invite: Invitation) {
    return invite.expiresAt ? new Date(invite.expiresAt).getTime() : Number.POSITIVE_INFINITY;
  }

  const allInvites = computed<Invitation[]>(() => {
    const merged = new Map<string, Invitation>(localInvites.value.map(invite => [invite.id, invite]));
    for (const invite of invites.value) {
      const local = merged.get(invite.id);
      merged.set(invite.id, local?.token ? { ...invite, token: local.token } : invite);
    }
    return [...merged.values()].filter(invite => invite.uses > 0 && expiry(invite) > now.value);
  });

  const showTokenWarning = computed(() => allInvites.value.some(invite => Boolean(invite.token)));
  const updateClock = () => (now.value = Date.now());
  watch(
    allInvites,
    (active, _, onCleanup) => {
      const soonest = Math.min(...active.map(expiry));
      if (!Number.isFinite(soonest)) return;
      const timer = window.setTimeout(updateClock, Math.min(2_147_483_647, Math.max(1, soonest - Date.now())));
      onCleanup(() => window.clearTimeout(timer));
    },
    { immediate: true }
  );
  useEventListener(window, "focus", () => {
    updateClock();
    if (!loading.value && selectedId.value) void loadInvites();
  });

  function requestError(res: { data: unknown; status: number }) {
    return collectionRequestError(res, t("errors.api_failure"));
  }

  async function loadInvites() {
    request?.abort();
    const id = selectedId.value;
    const revision = scopeRevision;
    loading.value = !!id;
    error.value = null;
    if (!id) return;
    const controller = new AbortController();
    request = controller;
    const localBeforeRequest = new Set(localInvites.value.map(invite => invite.id));
    const current = () => revision === scopeRevision && !controller.signal.aborted;
    try {
      const res = await nuxt.runWithContext(() => useUserApi(id).group.getInvitations(controller.signal));
      if (!current() || res.refused) return;
      if (res.error || !Array.isArray(res.data)) {
        error.value = requestError(res);
        return;
      }
      const localIds = new Set(localInvites.value.map(invite => invite.id));
      invites.value = res.data.filter(invite => !deleted.has(invite.id) && !(res.fromCache && localIds.has(invite.id)));
      if (!res.fromCache) {
        const listed = new Set(invites.value.map(invite => invite.id));
        localInvites.value = localInvites.value.filter(
          invite => !localBeforeRequest.has(invite.id) || listed.has(invite.id)
        );
        invites.value.forEach(invite => {
          const local = localInvites.value.find(candidate => candidate.id === invite.id);
          if (!local) return;
          local.uses = invite.uses;
          local.expiresAt = invite.expiresAt;
        });
      }
      updateClock();
    } catch (e) {
      if (current()) error.value = e instanceof Error ? e.message : String(e);
    } finally {
      if (current()) loading.value = false;
    }
  }

  function handleOpenCreate(like?: Invitation) {
    const collectionId = selectedId.value;
    if (!collectionId || loading.value) return;
    const revision = scopeRevision;
    openDialog(DialogID.CreateGroupInvite, {
      params: {
        collectionId,
        sessionVersion: auth.sessionVersion,
        like: like?.expiresAt ? { uses: like.uses, expiresAt: like.expiresAt } : undefined,
      },
      onClose: result => {
        if (!result || revision !== scopeRevision) return;
        localInvites.value = [result, ...localInvites.value.filter(invite => invite.id !== result.id)];
        updateClock();
      },
    });
  }

  async function handleDelete(invite: Invitation) {
    const id = selectedId.value;
    const revision = scopeRevision;
    if (!invite.id || !id || removing.value) return;
    const current = () => revision === scopeRevision;
    removing.value = invite.id;
    try {
      const answer = await confirm.open({
        title: t("confirm.delete_invite"),
        message: t("collection.invites_delete_confirm"),
        tone: "destructive",
      });
      if (answer.isCanceled || !current() || !allInvites.value.some(row => row.id === invite.id)) return;

      const res = await nuxt.runWithContext(() => useUserApi(id).group.deleteInvitation(invite.id));
      if (!current() || res.refused) return;
      if (res.error) {
        toast.error(requestError(res));
        return;
      }
      deleted.add(invite.id);
      invites.value = invites.value.filter(row => row.id !== invite.id);
      localInvites.value = localInvites.value.filter(row => row.id !== invite.id);
    } catch (e) {
      if (current()) toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      if (current()) removing.value = null;
    }
  }

  watch(
    [selectedId, () => auth.sessionVersion],
    () => {
      scopeRevision++;
      localInvites.value = [];
      invites.value = [];
      removing.value = null;
      deleted.clear();
      void loadInvites();
    },
    { immediate: true, flush: "sync" }
  );

  // "Add invite" on Members leads here with ?add=1. It counts once, and only for an owner.
  const route = useRoute();
  const router = useRouter();
  watch(
    [() => route.query.add, loading, () => role?.value, selectedId],
    async ([add, isLoading, known, id]) => {
      if (add === undefined || isLoading || !known || !id) return;
      const revision = scopeRevision;
      const { add: _, ...query } = route.query;
      await router.replace({ query, hash: route.hash });
      if (known === "owner" && revision === scopeRevision) handleOpenCreate();
    },
    { immediate: true }
  );
  onBeforeUnmount(() => {
    scopeRevision++;
    // Only this list can show the link of a new invite.
    closeDialog(DialogID.CreateGroupInvite);
    request?.abort();
  });
</script>

<template>
  <div class="space-y-4">
    <AppPageHeader :level="2" :title="$t('collection.tabs.invites')" class="mb-0">
      <template v-if="!readsOnly" #actions>
        <Button v-write-guard :disabled="loading || !selectedId" @click="handleOpenCreate()">
          <MdiPlus />
          {{ $t("collection.create_invite") }}
        </Button>
      </template>
    </AppPageHeader>
    <p v-if="readsOnly" class="text-sm text-muted-foreground">{{ $t("collection.invites_owner_only") }}</p>

    <div v-if="loading" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
      {{ $t("global.loading") }}
    </div>

    <div v-else class="space-y-3">
      <div v-if="showTokenWarning" class="rounded-md bg-secondary p-3 text-xs font-bold text-secondary-foreground">
        {{ $t("collection.invite_token_warning") }}
      </div>

      <div v-if="error" class="space-y-2 rounded-md border bg-card p-4 text-sm">
        <p role="alert">{{ error }}</p>
        <Button variant="outline" size="sm" @click="loadInvites">{{ $t("global.retry") }}</Button>
      </div>

      <div v-if="!error && !allInvites.length" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
        {{ $t("collection.no_invites") }}
      </div>

      <div v-else-if="allInvites.length" class="scroll-bg overflow-x-auto rounded-md border bg-card">
        <Table class="[&_th]:hyphens-none [&_th]:[overflow-wrap:normal]">
          <TableHeader>
            <TableRow>
              <TableHead>{{ $t("collection.invite_token") }}</TableHead>
              <TableHead class="hidden sm:table-cell">{{ $t("collection.expires_at") }}</TableHead>
              <TableHead class="hidden sm:table-cell">{{ $t("collection.remaining_uses") }}</TableHead>
              <TableHead class="text-right sm:w-40">
                <span class="sr-only">{{ $t("global.actions") }}</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="inv in allInvites" :key="inv.id || inv.token">
              <TableCell>
                <div class="min-w-0">
                  <span class="break-all font-mono text-xs">
                    <template v-if="inv.token">
                      {{ inv.token }}
                    </template>
                    <span v-else class="font-sans text-muted-foreground">
                      {{ $t("collection.invite_token_hidden") }}
                    </span>
                  </span>
                  <!-- On a phone, columns of their own would push the buttons out of view. -->
                  <span class="mt-1 block text-sm text-muted-foreground sm:hidden">
                    {{ $t("collection.expires_at") }}: {{ fmtDate(inv.expiresAt, "human", "datetime") }}
                  </span>
                  <span class="block text-sm text-muted-foreground sm:hidden">
                    {{ $t("collection.remaining_uses") }}: {{ inv.uses }}
                  </span>
                </div>
              </TableCell>
              <TableCell class="hidden sm:table-cell">
                {{ fmtDate(inv.expiresAt, "human", "datetime") }}
              </TableCell>
              <TableCell class="hidden sm:table-cell">
                {{ inv.uses }}
              </TableCell>
              <TableCell>
                <div class="flex items-center justify-end gap-2">
                  <CopyText
                    v-if="inv.token"
                    :text="`${baseUrl}?token=${inv.token}`"
                    :icon-size="16"
                    :tooltip="$t('collection.copy_invite')"
                  />
                  <Button
                    v-else-if="!readsOnly"
                    v-write-guard
                    variant="outline"
                    size="sm"
                    @click="handleOpenCreate(inv)"
                  >
                    <MdiLinkPlus aria-hidden="true" />
                    {{ $t("collection.new_invite_link") }}
                  </Button>
                  <TooltipProvider v-if="!readsOnly" :delay-duration="0">
                    <Tooltip>
                      <TooltipTrigger as-child>
                        <Button
                          v-write-guard
                          variant="destructive-outline"
                          size="icon"
                          :aria-label="$t('global.delete')"
                          :disabled="removing !== null"
                          @click="handleDelete(inv)"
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
