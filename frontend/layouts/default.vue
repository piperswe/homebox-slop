<template>
  <div id="app">
    <!-- Bypass the sidebar and header (WCAG 2.4.1); visible only when focused. -->
    <!-- Handled in script: with the <base href> used for sub-path serving, a plain
         "#main-content" link would load the start page instead. -->
    <a
      href="#main-content"
      class="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-50 focus:rounded-md focus:bg-background focus:px-4 focus:py-2 focus:text-foreground focus:shadow-lg focus:ring-2 focus:ring-ring"
      @click.prevent="skipToContent"
    >
      {{ $t("components.app.skip_to_content") }}
    </a>
    <!--
    Confirmation Modal is a singleton used by all components so we render
    it here to ensure it's always available. Possibly could move this further
    up the tree
    -->
    <ModalConfirm />
    <OutdatedModal v-if="status" :status="status" />
    <OfflineBanner />
    <EntityCreateModal />
    <MaintenanceEditModal />
    <EnrichStartDialog />
    <WipeInventoryDialog />
    <TagCreateModal />
    <LabelTemplatePrintDialog />
    <ItemBarcodeModal />
    <ItemProductFindModal />
    <AppQuickMenuModal :actions="quickMenuActions" />
    <AppScannerModal />
    <AppPullToRefresh />
    <CollectionCreateModal />
    <CollectionJoinModal />
    <CollectionInviteCreateModal />
    <SidebarProvider :default-open="sidebarState">
      <Sidebar collapsible="icon" class="sidebar-safe-area" :mobile-title="$t('global.main_navigation')">
        <!--
          The whole navigation scrolls as one. Only the menu used to scroll, so on
          short screens (phones in landscape) the header took almost all the
          height and the menu shrank to a sliver.
        -->
        <nav
          :aria-label="$t('global.main_navigation')"
          class="flex size-full min-h-0 flex-col overflow-y-auto overscroll-contain pb-[env(safe-area-inset-bottom,0px)] pt-[env(safe-area-inset-top,0px)] [[data-mobile=true]_&]:pl-[env(safe-area-inset-left,0px)]"
        >
          <SidebarHeader>
            <Tooltip>
              <TooltipTrigger as-child>
                <p
                  class="truncate px-2 text-sm font-medium text-sidebar-foreground/80 group-data-[collapsible=icon]:hidden"
                  data-testid="sidebar-greeting"
                >
                  {{ greeting }}
                </p>
              </TooltipTrigger>
              <TooltipContent side="right" :aria-label="greeting" class="max-w-xs [overflow-wrap:anywhere]">
                {{ greeting }}
              </TooltipContent>
            </Tooltip>

            <CollectionSelector />

            <DropdownMenu>
              <div v-write-guard>
                <DropdownMenuTrigger as-child>
                  <SidebarMenuButton
                    class="h-9 justify-center bg-primary text-primary-foreground drop-shadow-md hover:bg-primary/90 active:bg-primary/90 active:text-primary-foreground group-data-[collapsible=icon]:justify-start [[data-mobile=true]_&]:h-11"
                    :tooltip="$t('global.add')"
                    :hotkey="$t('components.app.sidebar.shortcut', { keys: 'Ctrl+`' })"
                  >
                    <MdiPlus />
                    <span>
                      {{ $t("global.add") }}
                    </span>
                  </SidebarMenuButton>
                </DropdownMenuTrigger>
              </div>
              <!-- The dialog it opened has the focus: taking it back would close a list opened there. -->
              <DropdownMenuContent
                class="z-40 min-w-[var(--reka-dropdown-menu-trigger-width)]"
                @close-auto-focus="activeDialog && $event.preventDefault()"
              >
                <DropdownMenuItem
                  v-for="btn in dropdown"
                  :key="btn.id"
                  class="cursor-pointer gap-4 text-lg"
                  :aria-keyshortcuts="btn.shortcut"
                  @click="openCreate(btn)"
                >
                  {{ btn.name.value }}
                  <Shortcut
                    v-if="btn.shortcut"
                    class="ml-auto shrink-0"
                    aria-hidden="true"
                    :keys="btn.shortcut.replace('Shift', '⇧').split('+')"
                  />
                </DropdownMenuItem>
                <QuickAddMenuItem />
              </DropdownMenuContent>
            </DropdownMenu>
          </SidebarHeader>

          <SidebarContent class="flex-none gap-0 overflow-visible">
            <SidebarGroup v-for="group in groups" :key="group.id" class="py-1" :data-nav-group="group.id">
              <template v-if="group.label">
                <SidebarGroupLabel class="h-6 group-data-[collapsible=icon]:hidden" aria-hidden="true">
                  {{ $t(group.label) }}
                </SidebarGroupLabel>
                <SidebarSeparator class="mb-2 hidden group-data-[collapsible=icon]:block" />
              </template>
              <SidebarMenu class="gap-0.5" :aria-label="group.label && $t(group.label)">
                <SidebarMenuItem v-for="entry in group.sections" :key="entry.id">
                  <SidebarMenuLink v-bind="linkProps(entry)">
                    <component :is="icons[entry.id]" />
                    <span>{{ $t(entry.label) }}</span>
                  </SidebarMenuLink>
                  <SidebarMenuBadge v-if="entry.id === 'inbox' && inboxCount > 0" class="bg-sidebar-accent">{{
                    inboxCount
                  }}</SidebarMenuBadge>
                </SidebarMenuItem>

                <!-- makes scanner accessible easily if using legacy header -->
                <SidebarMenuItem v-if="group.id === 'tools' && preferences.displayLegacyHeader">
                  <SidebarMenuButton
                    :class="rowClass"
                    :tooltip="$t('menu.scanner')"
                    @click.prevent="openDialog(DialogID.Scanner)"
                  >
                    <MdiQrcodeScan />
                    <span>{{ $t("menu.scanner") }}</span>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              </SidebarMenu>
            </SidebarGroup>
          </SidebarContent>

          <SidebarFooter class="mt-auto gap-0.5 py-1">
            <SidebarSeparator class="mb-1" />
            <SidebarMenu class="gap-0.5">
              <Collapsible v-for="entry in settingsSections" :key="entry.id" as-child class="group/collapsible">
                <SidebarMenuItem>
                  <div class="flex gap-1">
                    <SidebarMenuLink v-bind="linkProps(entry)">
                      <component :is="icons[entry.id]" />
                      <span>{{ $t(entry.label) }}</span>
                    </SidebarMenuLink>
                    <!-- Icon-only sidebar: no room for the toggle, and the sub-menu is
                         already hidden there, so it would have no effect. -->
                    <CollapsibleTrigger v-if="entry.id === 'collection'" as-child>
                      <SidebarMenuButton
                        class="size-8 justify-center group-data-[collapsible=icon]:hidden [[data-mobile=true]_&]:size-11"
                        :aria-label="$t('components.app.sidebar.toggle_section', { name: $t(entry.label) })"
                      >
                        <MdiChevronRight
                          class="transition-transform duration-200 group-data-[state=open]/collapsible:rotate-90"
                          aria-hidden="true"
                        />
                      </SidebarMenuButton>
                    </CollapsibleTrigger>
                  </div>
                  <CollapsibleContent v-if="entry.id === 'collection'">
                    <SidebarMenuSub class="mr-0 gap-0.5 pr-0">
                      <SidebarMenuSubItem v-for="tab in collectionTabs" :key="tab.id">
                        <SidebarMenuLink
                          :href="tab.to"
                          :class="[rowClass, 'h-7', collectionTab === tab.id && activeClass]"
                          :aria-current="ariaCurrent(collectionTab === tab.id, tab.to, route.path)"
                        >
                          <span>{{ $t(tab.label) }}</span>
                        </SidebarMenuLink>
                      </SidebarMenuSubItem>
                    </SidebarMenuSub>
                  </CollapsibleContent>
                </SidebarMenuItem>
              </Collapsible>
            </SidebarMenu>
            <!-- Signing out has to reach the server, or the session would live on. -->
            <div v-write-guard>
              <SidebarMenuButton
                :class="rowClass"
                :tooltip="$t('global.sign_out')"
                data-testid="logout-button"
                :disabled="signingOut"
                @click="logout"
              >
                <MdiLogout />
                <span>
                  {{ $t("global.sign_out") }}
                </span>
              </SidebarMenuButton>
            </div>
          </SidebarFooter>
        </nav>

        <SidebarRail />
      </Sidebar>
      <SidebarInset class="min-h-dvh max-w-full overflow-hidden bg-background-accent">
        <div class="relative flex h-full flex-col justify-center pb-[var(--bottom-nav-height)]">
          <div v-if="legacyHeader">
            <AppHeaderDecor class="-mt-10 hidden lg:block" aria-hidden="true" />
            <div class="absolute left-2 top-2 hidden items-center gap-2 lg:flex">
              <SidebarTrigger variant="default" />
              <AppHistoryNavigation />
            </div>
          </div>
          <!-- Its height is --header-height(-mobile), which sticky toolbars and jump targets also use. -->
          <header
            data-no-pull-refresh
            class="sticky top-0 z-20 flex h-[var(--header-height-mobile)] translate-y-[-0.5px] items-center gap-2 bg-secondary p-2 pt-[calc(0.5rem+env(safe-area-inset-top,0px))] shadow-md sm:h-[var(--header-height)]"
            :class="{
              'lg:hidden': legacyHeader,
            }"
          >
            <SidebarTrigger variant="default" />
            <!-- On phones the open search box takes the place of these. -->
            <div class="flex min-w-0 items-center gap-2" :class="{ 'max-sm:hidden': searchOpen }">
              <AppHistoryNavigation />
              <NuxtLink to="/home" class="min-w-0" :aria-label="$t('menu.home')">
                <AppHeaderText class="h-6 max-w-full" preserveAspectRatio="xMinYMid meet" aria-hidden="true" />
              </NuxtLink>
            </div>
            <div class="grow" :class="{ 'max-sm:hidden': searchOpen }" />
            <!-- The Search page has its own box. -->
            <template v-if="!onSearchPage">
              <Input
                id="header-search"
                ref="searchInput"
                v-model:model-value="search"
                class="h-9 min-w-0 grow sm:max-w-sm"
                :class="{ 'max-sm:hidden': !searchOpen }"
                :placeholder="$t('global.search')"
                :aria-label="$t('global.search')"
                type="search"
                @keyup.enter="triggerSearch"
                @keydown.esc="closeSearch"
              />
              <Button
                ref="searchButton"
                size="icon"
                class="shrink-0"
                :aria-label="$t('global.search')"
                :aria-expanded="phone ? searchOpen : undefined"
                :aria-controls="phone ? 'header-search' : undefined"
                @click="phone && !searchOpen ? openSearch() : triggerSearch()"
              >
                <MdiMagnify aria-hidden="true" />
              </Button>
              <Button
                v-if="searchOpen"
                size="icon"
                class="shrink-0 sm:hidden"
                :aria-label="$t('components.app.header.close_search')"
                @click="closeSearch"
              >
                <MdiClose aria-hidden="true" />
              </Button>
            </template>
            <Button size="icon" class="shrink-0" :aria-label="$t('menu.scanner')" @click="openDialog(DialogID.Scanner)">
              <MdiQrcodeScan aria-hidden="true" />
            </Button>
          </header>

          <!-- SidebarInset already is the <main> landmark. -->
          <div id="main-content" class="flex flex-col outline-none" tabindex="-1">
            <slot />
          </div>
          <div class="grow" />
        </div>
      </SidebarInset>
      <AppBottomTabBar :create-actions="createActions" />
    </SidebarProvider>
  </div>
</template>

<script lang="ts" setup>
  import EnrichStartDialog from "~/components/Enrich/StartDialog.vue";
  import { useI18n } from "vue-i18n";
  import { useMediaQuery } from "@vueuse/core";
  import { useTagStore } from "~/stores/tags";
  import { useLocationStore } from "~~/stores/locations";
  import { useEntityTypeStore } from "~~/stores/entityTypes";

  import MdiReceipt from "~icons/mdi/receipt-text-outline";
  import MdiInbox from "~icons/mdi/inbox";
  import MdiHome from "~icons/mdi/home";
  import MdiCameraBurst from "~icons/mdi/camera-burst";
  import QuickAddMenuItem from "~/components/QuickAdd/MenuItem.vue";
  import MdiFileTree from "~icons/mdi/file-tree";
  import MdiCashMultiple from "~icons/mdi/cash-multiple";
  import MdiCrosshairsGps from "~icons/mdi/crosshairs-gps";
  import MdiTagMultiple from "~icons/mdi/tag-multiple";
  import MdiMagnify from "~icons/mdi/magnify";
  import MdiQrcodeScan from "~icons/mdi/qrcode-scan";
  import MdiAccount from "~icons/mdi/account";
  import MdiCog from "~icons/mdi/cog";
  import MdiCableData from "~icons/mdi/cable-data";
  import MdiGarage from "~icons/mdi/garage";
  import MdiWrench from "~icons/mdi/wrench";
  import MdiShieldCheck from "~icons/mdi/shield-check";
  import MdiCalendarClock from "~icons/mdi/calendar-clock";
  import MdiPlus from "~icons/mdi/plus";
  import MdiLogout from "~icons/mdi/logout";
  import MdiClose from "~icons/mdi/close";
  import MdiLabel from "~icons/mdi/label";
  import MdiFileDocumentMultiple from "~icons/mdi/file-document-multiple";
  import MdiChevronRight from "~icons/mdi/chevron-right";

  import {
    Sidebar,
    SidebarContent,
    SidebarFooter,
    SidebarGroup,
    SidebarGroupLabel,
    SidebarHeader,
    SidebarInset,
    SidebarMenu,
    SidebarMenuSub,
    SidebarMenuSubItem,
    SidebarMenuButton,
    SidebarMenuItem,
    SidebarMenuLink,
    SidebarProvider,
    SidebarMenuBadge,
    SidebarRail,
    SidebarSeparator,
    SidebarTrigger,
  } from "@/components/ui/sidebar";
  import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
  } from "@/components/ui/dropdown-menu";
  import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
  import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
  import { Shortcut } from "~/components/ui/shortcut";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { Input } from "~/components/ui/input";
  import { Button } from "~/components/ui/button";
  import { DialogID, type NoParamDialogIDs } from "~/components/ui/dialog-provider/utils";
  import ModalConfirm from "~/components/ModalConfirm.vue";
  import OutdatedModal from "~/components/App/OutdatedModal.vue";
  import OfflineBanner from "~/components/App/OfflineBanner.vue";
  import { toast } from "@/components/ui/sonner";
  import { onReconnect, onVerifiedReachability, useConnectivity } from "~~/composables/use-connectivity";
  import EntityCreateModal from "~/components/Entity/CreateModal.vue";
  import MaintenanceEditModal from "~/components/Maintenance/EditModal.vue";
  import WipeInventoryDialog from "~/components/WipeInventoryDialog.vue";
  import TagCreateModal from "~/components/Tag/CreateModal.vue";
  import LabelTemplatePrintDialog from "~/components/LabelTemplate/PrintDialog.vue";
  import ItemBarcodeModal from "~/components/Item/BarcodeModal.vue";
  import ItemProductFindModal from "~/components/Item/ProductFindModal.vue";
  import AppQuickMenuModal from "~/components/App/QuickMenuModal.vue";
  import AppScannerModal from "~/components/App/ScannerModal.vue";
  import AppBottomTabBar from "~/components/App/BottomTabBar.vue";
  import AppPullToRefresh from "~/components/App/PullToRefresh.vue";
  import AppHeaderDecor from "~/components/App/HeaderDecor.vue";
  import AppHistoryNavigation from "~/components/App/HistoryNavigation.vue";
  import AppHeaderText from "~/components/App/HeaderText.vue";
  import CollectionSelector from "~/components/Collection/Selector.vue";
  import CollectionCreateModal from "~/components/Collection/CreateModal.vue";
  import CollectionJoinModal from "~/components/Collection/JoinModal.vue";
  import CollectionInviteCreateModal from "~/components/Collection/InviteCreateModal.vue";

  import {
    ariaCurrent,
    collectionTabFor,
    collectionTabs,
    navigationGroups,
    quickAddSection,
    sectionFor,
    settingsSections,
    type Section,
    type SectionId,
    samePath,
  } from "~~/lib/navigation";

  function skipToContent() {
    const main = document.getElementById("main-content");
    main?.focus();
    main?.scrollIntoView();
  }
  const { t } = useI18n();
  const authCtx = useAuthContext();
  const greeting = computed(() => t("global.welcome", { username: authCtx.user?.name || "User" }));

  const { activeDialog, openDialog } = useDialog();
  const { readOnly } = useConnectivity();

  const preferences = useViewPreferences();
  const { load: loadCollections } = useCollections();

  // get sidebar state from cookies
  const sidebarState = useCookie("sidebar:state", {
    readonly: true,
    decode: value => value !== "false",
  });

  const pubApi = usePublicApi();
  const { data: status } = useAsyncData(async () => {
    const { data, error } = await pubApi.status();

    return error ? null : data;
  });

  const search = ref("");

  const triggerSearch = () => {
    if (search.value) {
      navigateTo({
        path: "/search",
        query: { q: search.value },
      });
      search.value = "";
      searchOpen.value = false;
      // remove focus from input
      if (document.activeElement && "blur" in document.activeElement) {
        (document.activeElement as HTMLElement).blur();
      }
    }
  };

  // Phones have room for the box only once it is asked for.
  const phone = useMediaQuery("(max-width: 639.98px)");
  const searchOpen = ref(false);
  const searchInput = ref<{ $el?: HTMLElement } | null>(null);
  const searchButton = ref<{ $el?: HTMLElement } | null>(null);

  async function openSearch() {
    searchOpen.value = true;
    await nextTick();
    searchInput.value?.$el?.focus();
  }

  async function closeSearch() {
    if (!searchOpen.value) return;
    searchOpen.value = false;
    await nextTick();
    searchButton.value?.$el?.focus();
  }

  // Preload currency format
  useFormatCurrency();

  type DropdownItem = {
    id: number;
    name: ComputedRef<string>;
    shortcut: string;
    dialogId: DialogID;
  };

  const dropdown: DropdownItem[] = [
    {
      id: 0,
      name: computed(() => t("menu.create_item")),
      shortcut: "Shift+1",
      dialogId: DialogID.CreateEntity,
    },
    {
      id: 1,
      name: computed(() => t("menu.create_location")),
      shortcut: "Shift+2",
      dialogId: DialogID.CreateEntity,
    },
    {
      id: 2,
      name: computed(() => t("menu.create_tag")),
      shortcut: "Shift+3",
      dialogId: DialogID.CreateTag,
    },
  ];

  function openCreate(btn: DropdownItem) {
    if (btn.dialogId === DialogID.CreateEntity) {
      openDialog(btn.dialogId, { params: { baseType: btn.id === 0 ? "item" : "location" } });
    } else {
      openDialog(btn.dialogId as NoParamDialogIDs);
    }
  }

  const createActions = computed(() =>
    dropdown.map(btn => ({ id: btn.id, label: btn.name.value, run: () => openCreate(btn) }))
  );

  const route = useRoute();
  // A page that fills the screen is measured against the standard header.
  const legacyHeader = computed(() => preferences.value.displayLegacyHeader && !route.meta.fullHeight);
  const router = useRouter();

  const onSearchPage = computed(() => samePath(route.path, "/search"));
  watch(
    () => route.path,
    () => (searchOpen.value = false)
  );

  const inboxCount = useInboxCount();
  const icons: Record<SectionId, Component> = {
    home: MdiHome,
    inbox: MdiInbox,
    receipts: MdiReceipt,
    search: MdiMagnify,
    locations: MdiFileTree,
    tags: MdiTagMultiple,
    templates: MdiFileDocumentMultiple,
    garage: MdiGarage,
    cables: MdiCableData,
    maintenance: MdiWrench,
    warranties: MdiCalendarClock,
    insurance: MdiShieldCheck,
    value: MdiCashMultiple,
    "box-finder": MdiCrosshairsGps,
    "label-templates": MdiLabel,
    "quick-add": MdiCameraBurst,
    collection: MdiCog,
    profile: MdiAccount,
  };

  const { tenant: garageTenant, session: garageSession } = useGarageContext();
  const garageNavigation = useGarageNavigation();
  const cableNavigation = useCableNavigation();
  const cachedGroup = useCachedGroupScope();
  const app = useNuxtApp();
  watch(
    [garageTenant, garageSession, () => authCtx.sessionVersion, readOnly],
    ([tenant, session], _, onCleanup) => {
      cachedGroup.value = null;
      if (!tenant || !session) return;

      const request = new AbortController();
      const { signal } = request;
      let pending = false;
      let retried = false;
      let timer: ReturnType<typeof setTimeout> | undefined;
      let stopRecovery: (() => void) | undefined;

      async function load() {
        if (pending || signal.aborted) return;
        pending = true;
        try {
          const client = await app.runWithContext(() => useUserApi(tenant));
          if (signal.aborted || !tenant || !session) return;
          const recovering = !!stopRecovery;
          const response = await client.group.get(tenant, recovering, signal);
          if (signal.aborted) return;
          if (!response.error && response.data?.id === tenant) {
            cachedGroup.value = response.fromCache ? { tenant, session } : null;
            if (response.fromCache && !recovering) {
              stopRecovery ??= onVerifiedReachability(() => void load());
            } else {
              stopRecovery?.();
              stopRecovery = undefined;
            }
            garageNavigation.setEnabled(tenant, response.data.garage.enabled);
            cableNavigation.setEnabled(tenant, response.data.cablesEnabled);
          } else if (response.networkError) {
            stopRecovery ??= onVerifiedReachability(() => void load());
          } else if (response.status && response.status >= 500 && !retried) {
            retried = true;
            timer = setTimeout(() => void load(), 250);
          }
        } catch (err) {
          if (!signal.aborted) console.error("Collection feature lookup failed", err);
        } finally {
          pending = false;
        }
      }

      onCleanup(() => {
        request.abort();
        clearTimeout(timer);
        stopRecovery?.();
      });
      void load();
    },
    { immediate: true, flush: "sync" }
  );
  const groups = computed(() =>
    navigationGroups.map(group => {
      const sections = group.sections.filter(
        ({ id }) =>
          (id !== "garage" || garageNavigation.enabled.value) && (id !== "cables" || cableNavigation.enabled.value)
      );
      // Quick Add is in the Create menus, which are disabled while read-only. Photos
      // and reports that were not sent are kept there, so it must stay reachable.
      if (group.id === "tools" && readOnly.value) sections.unshift(quickAddSection);
      return { ...group, sections };
    })
  );

  const pageSection = useNavigationSection();
  const activeSection = computed(() => pageSection.value ?? sectionFor(route.path));
  const collectionTab = computed(() => collectionTabFor(route.path));

  const activeClass = "bg-accent font-medium text-accent-foreground";
  const rowClass = "[&>svg]:size-5 [[data-mobile=true]_&]:h-11 [[data-mobile=true]_&]:text-base";

  function linkProps(entry: Section) {
    const active = activeSection.value === entry.id;
    return {
      href: entry.to,
      tooltip: t(entry.label),
      class: [rowClass, active && activeClass],
      "aria-current": ariaCurrent(active, entry.to, route.path),
    };
  }

  const quickMenuSections = computed(() => [
    ...groups.value.flatMap(group => group.sections.filter(({ id }) => id !== "quick-add")),
    quickAddSection,
    ...settingsSections,
  ]);
  const quickMenuActions = computed(() => [
    ...dropdown.map(v => ({
      text: v.name.value,
      dialogId: v.dialogId,
      shortcut: v.shortcut,
      id: v.id,
      type: "create" as const,
    })),
    ...quickMenuSections.value.map(v => ({
      text: t(v.label),
      href: v.to,
      type: "navigate" as const,
    })),
  ]);

  const tagStore = useTagStore();
  tagStore.ensureAllTagsFetched();

  const locationStore = useLocationStore();
  const refreshLocations = () => void locationStore.refreshRequested().catch(() => {});

  const entityTypeStore = useEntityTypeStore();
  entityTypeStore.ensureFetched();

  onMounted(() => {
    void loadCollections();

    // Auto-open JoinModal when invitation token is in URL
    const token = route.query.token;
    const joinFromToken = () => {
      if (typeof token !== "string" || token.length === 0) return;
      // Remove token from browser URL
      const url = new URL(window.location.href);
      url.searchParams.delete("token");
      window.history.replaceState(history.state, "", url.toString());

      // Sync router's state to clear route.query.token
      const { token: _, ...cleanQuery } = route.query;
      router.replace({ query: cleanQuery });

      openDialog(DialogID.JoinCollection, {
        params: { inviteCode: token },
      });
    };
    // Offline the invitation stays in the URL until the server is back.
    if (readOnly.value) {
      const stop = onReconnect(() => {
        stop();
        joinFromToken();
      });
      onScopeDispose(stop);
    } else {
      joinFromToken();
    }
  });

  onServerEvent(ServerEvent.TagMutation, () => {
    tagStore.refresh();
  });

  onServerEvent(ServerEvent.EntityMutation, refreshLocations);
  onServerEvent(ServerEvent.ImportMutation, () => {
    refreshLocations();
    // Restore may remap IDs; stale types cannot remain usable in create forms.
    void entityTypeStore.reloadAfterImport().catch(error => console.error("Entity types refresh failed", error));
  });

  const signingOut = ref(false);

  async function logout() {
    if (signingOut.value) return;
    signingOut.value = true;
    const session = authCtx.sessionVersion;
    try {
      const client = await app.runWithContext(() => useUserApi());
      if (authCtx.sessionVersion !== session) return;
      const result = await authCtx.logout(client);
      if (result.error) {
        if (authCtx.sessionVersion === session) toast.error(t("profile.toast.failed_logout"));
        return;
      }
      if (!authCtx.isAuthorized()) await navigateTo("/");
    } catch {
      if (authCtx.sessionVersion === session) toast.error(t("profile.toast.failed_logout"));
    } finally {
      signingOut.value = false;
    }
  }
</script>
