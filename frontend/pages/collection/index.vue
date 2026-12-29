<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import BaseContainer from "@/components/Base/Container.vue";
  import { Card } from "@/components/ui/card";
  import { Button, ButtonGroup } from "@/components/ui/button";
  import { toast } from "@/components/ui/sonner";

  import MdiAccountMultiple from "~icons/mdi/account-multiple";
  import MdiEmailPlus from "~icons/mdi/email-plus";
  import MdiBell from "~icons/mdi/bell";
  import MdiCog from "~icons/mdi/cog";
  import MdiShape from "~icons/mdi/shape";
  import MdiWrench from "~icons/mdi/wrench";
  import MdiLogout from "~icons/mdi/logout";
  import MdiDelete from "~icons/mdi/delete";
  import type { GroupMemberSummary } from "~/lib/api/types/data-contracts";
  import { collectionMembersKey, collectionRequestError } from "~/composables/use-collection-members";
  import { hasLiveCollectionSelection } from "~/composables/use-collections";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  useHead({ title: `HomeBox | ${t("menu.collection")}` });

  const route = useRoute();
  const nuxt = useNuxtApp();
  const auth = useAuthContext();
  const confirm = useConfirm();

  const currentPath = computed(() => route.path);

  const tabs = computed(() => [
    {
      id: "members",
      label: "collection.tabs.members",
      to: "/collection/members",
      icon: MdiAccountMultiple,
    },
    {
      id: "invites",
      label: "collection.tabs.invites",
      to: "/collection/invites",
      icon: MdiEmailPlus,
    },
    {
      id: "notifiers",
      label: "collection.tabs.notifiers",
      to: "/collection/notifiers",
      icon: MdiBell,
    },
    {
      id: "settings",
      label: "collection.tabs.settings",
      to: "/collection/settings",
      icon: MdiCog,
    },
    {
      id: "entity-types",
      label: "collection.tabs.entity_types",
      to: "/collection/entity-types",
      icon: MdiShape,
    },
    {
      id: "attachment-categories",
      label: "attachment_catalog.category_management",
      to: "/collection/attachment-categories",
      icon: MdiShape,
    },
    {
      id: "tools",
      label: "collection.tabs.tools",
      to: "/collection/tools",
      icon: MdiWrench,
    },
  ]);

  const {
    collections,
    selectedCollection,
    selectedId,
    selectionRevision,
    clear: clearCollection,
    load: reloadCollections,
  } = useCollections();

  const members = ref<GroupMemberSummary[]>([]);
  const membersLoading = ref(false);
  const membersError = ref<string | null>(null);
  const liveMembers = ref(false);
  const actionLoading = ref(false);
  let memberRequest: AbortController | undefined;
  let scopeRevision = 0;
  let disposed = false;

  const currentUserId = computed(() => auth.user?.id ?? "");
  const actor = computed(() => (liveMembers.value ? members.value.find(m => m.id === currentUserId.value) : undefined));
  const hasOtherOwner = computed(() => members.value.some(m => m.id !== currentUserId.value && m.role === "owner"));
  const primaryAction = computed(() => {
    if (!actor.value || !selectedCollection.value) return null;
    if (
      actor.value.role === "owner" &&
      hasLiveCollectionSelection(actor.value.id, selectedCollection.value.id) &&
      collections.value.length > 1
    ) {
      return "delete";
    }
    return hasOtherOwner.value ? "leave" : null;
  });
  const primaryLabel = computed(() =>
    t(
      primaryAction.value === "delete"
        ? "collection.delete_collection"
        : primaryAction.value === "leave"
          ? "collection.leave_collection"
          : "collection.action_unavailable"
    )
  );

  function requestError(response: { data: unknown; status: number }) {
    return collectionRequestError(response, t("errors.api_failure"));
  }

  async function loadMembers() {
    memberRequest?.abort();
    const id = selectedCollection.value?.id;
    const session = auth.sessionVersion;
    members.value = [];
    membersError.value = null;
    liveMembers.value = false;
    membersLoading.value = !!id;
    if (!id) return;

    const controller = new AbortController();
    memberRequest = controller;
    const current = () =>
      !disposed && !controller.signal.aborted && selectedId.value === id && auth.sessionVersion === session;
    try {
      const res = await nuxt.runWithContext(() => useUserApi(id).group.getMembers(id, controller.signal));
      if (!current() || res.refused) return;
      if (res.error || !Array.isArray(res.data)) {
        membersError.value = requestError(res);
        return;
      }
      members.value = res.data;
      liveMembers.value = !res.fromCache;
    } catch (e) {
      if (current()) membersError.value = e instanceof Error ? e.message : String(e);
    } finally {
      if (current()) membersLoading.value = false;
    }
  }

  watch(
    [() => selectedCollection.value?.id, () => auth.sessionVersion],
    () => {
      scopeRevision++;
      void loadMembers();
    },
    {
      immediate: true,
      flush: "sync",
    }
  );
  onBeforeUnmount(() => {
    disposed = true;
    memberRequest?.abort();
  });

  function allowsRemoval(id: string) {
    if (!actor.value || members.value.length < 2 || !members.value.some(member => member.id === id)) return false;
    return id === actor.value.id ? hasOtherOwner.value : actor.value.role === "owner";
  }

  async function mutateMembers(action: "delete" | "leave" | "remove", target: string) {
    const id = selectedCollection.value?.id;
    const user = actor.value?.id;
    const session = auth.sessionVersion;
    const revision = scopeRevision;
    if (!id || !user || actionLoading.value) return;
    const allowed = () => (action === "delete" ? primaryAction.value === "delete" : allowsRemoval(target));
    if (!allowed()) return;
    const current = () =>
      !disposed &&
      scopeRevision === revision &&
      selectedId.value === id &&
      auth.sessionVersion === session &&
      currentUserId.value === user;

    actionLoading.value = true;
    try {
      const [title, message] = {
        delete: ["collection.delete_collection", "collection.delete_confirm"] as const,
        leave: ["collection.leave_collection", "collection.leave_confirm"] as const,
        remove: ["confirm.remove_member", "collection.members.remove_confirm"] as const,
      }[action];
      const result = await confirm.open({ title: t(title), message: t(message), tone: "destructive" });
      if (result.isCanceled || !current() || !allowed()) return;

      const res = await nuxt.runWithContext(() => {
        const group = useUserApi(id).group;
        return action === "delete" ? group.delete(id) : group.removeMember(target, id);
      });
      if (!current() || res.refused) return;
      if (res.error) {
        toast.error(requestError(res));
        return;
      }
      if (action === "remove") {
        members.value = members.value.filter(member => member.id !== target);
        toast.success(t("collection.members.removed"));
      } else {
        toast.success(t(action === "delete" ? "collection.deleted_collection" : "collection.left_collection"));
        clearCollection();
        const selection = selectionRevision.value;
        await reloadCollections();
        if (!disposed && auth.sessionVersion === session && selectionRevision.value === selection) {
          window.location.reload();
        }
      }
    } catch (e) {
      if (current()) toast.error(e instanceof Error ? e.message : String(e));
    } finally {
      if (!disposed) actionLoading.value = false;
    }
  }

  function handleCollectionPrimaryAction() {
    if (primaryAction.value) return mutateMembers(primaryAction.value, currentUserId.value);
  }

  provide(collectionMembersKey, {
    members: shallowReadonly(members),
    loading: shallowReadonly(membersLoading),
    error: shallowReadonly(membersError),
    load: loadMembers,
    canRemove: id => !actionLoading.value && allowsRemoval(id),
    remove: id => mutateMembers(id === currentUserId.value ? "leave" : "remove", id),
  });
</script>

<template>
  <BaseContainer>
    <Title>{{ t("menu.collection_options") }}</Title>

    <section>
      <Card class="p-3">
        <header>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h1 class="text-2xl">
                {{
                  selectedCollection?.name
                    ? t("collection.manage_collection") + " - " + selectedCollection.name
                    : t("global.loading")
                }}
              </h1>
            </div>
          </div>
        </header>
      </Card>

      <div class="my-3 flex items-start justify-between gap-2">
        <ButtonGroup class="min-w-0 flex-wrap">
          <Button
            v-for="tab in tabs"
            :key="tab.id"
            as-child
            :variant="tab.to === currentPath ? 'default' : 'outline'"
            size="sm"
          >
            <!-- aria-label: the text is hidden on small screens -->
            <NuxtLink :to="tab.to" class="flex items-center gap-2" :aria-label="t(tab.label)">
              <component :is="tab.icon" v-if="tab.icon" class="size-4" aria-hidden="true" />
              <span class="hidden lg:block">{{ t(tab.label) }}</span>
            </NuxtLink>
          </Button>
        </ButtonGroup>

        <div id="collection-header-actions" class="flex shrink-0 items-center gap-1">
          <Button
            v-write-guard
            variant="outline"
            size="icon"
            class="size-8"
            :aria-label="primaryLabel"
            :disabled="!primaryAction || actionLoading"
            @click="handleCollectionPrimaryAction"
          >
            <component :is="primaryAction === 'delete' ? MdiDelete : MdiLogout" class="size-4" />
          </Button>
        </div>
      </div>
    </section>

    <section>
      <div class="space-y-6">
        <NuxtPage />
      </div>
    </section>
  </BaseContainer>
</template>
