<script setup lang="ts">
  import CableScopeSelect from "~/components/Profile/CableScopeSelect.vue";
  import { TabsContent, TabsRoot } from "reka-ui";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import type { Detail } from "~~/components/global/DetailsSection/types";
  import MdiLoading from "~icons/mdi/loading";
  import MdiCellphone from "~icons/mdi/cellphone";
  import MdiDelete from "~icons/mdi/delete";
  import MdiFill from "~icons/mdi/fill";
  import MdiKeyVariant from "~icons/mdi/key-variant";
  import MdiContentCopy from "~icons/mdi/content-copy";
  import MdiShieldAccount from "~icons/mdi/shield-account";
  import MdiTranslate from "~icons/mdi/translate";
  import type { DetailTab } from "~/composables/use-detail-tabs";
  import DetailTabList from "~/components/Detail/TabList.vue";
  import { Switch } from "@/components/ui/switch";
  import { Button } from "@/components/ui/button";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import LanguageSelector from "~/components/App/LanguageSelector.vue";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import ThemePicker from "~/components/App/ThemePicker.vue";
  import ItemDuplicateSettings from "~/components/Item/DuplicateSettings.vue";
  import FormPassword from "~/components/Form/Password.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import DetailsSection from "@/components/global/DetailsSection/DetailsSection.vue";
  import DateTime from "@/components/global/DateTime.vue";
  import ProfileWorkloadIdentity from "~/components/Profile/WorkloadIdentity.vue";
  import ProfileOfflineData from "~/components/Profile/OfflineData.vue";
  import ProfileProductLookupSettings from "~/components/Profile/ProductLookupSettings.vue";
  import ProfilePasskeys from "~/components/Profile/Passkeys.vue";
  import ProfileListSettings from "~/components/Profile/ListSettings.vue";
  import PasswordScore from "~/components/global/PasswordScore.vue";
  import { parseDateOnly } from "~~/lib/datelib/dateOnly";
  import { apiLog } from "~~/lib/diagnostics/api-log";
  import { PASSWORD_MIN_LENGTH, PASSWORD_RULES } from "~/lib/passwords";
  import type { APIKeyOut } from "~~/lib/api/types/data-contracts";

  const { t } = useI18n();

  definePageMeta({
    middleware: ["auth"],
  });
  usePageTitle(() => t("menu.profile"));

  const api = useUserApi();
  const confirm = useConfirm();

  const { openDialog, closeDialog, activeDialog, registerOpenDialogCallback } = useDialog();

  const preferences = useViewPreferences();

  const tabs = shallowRef<DetailTab[]>([
    { id: "account", label: "profile.tabs.account" },
    { id: "display", label: "profile.tabs.display" },
    { id: "adding", label: "profile.tabs.adding" },
    { id: "api", label: "profile.tabs.api" },
    { id: "device", label: "profile.tabs.device" },
  ]);
  // Signing in with SSO to link it leads back here without a tab, and so to the account.
  const { selectedTab, selectTab } = useDetailTabs(tabs, "account");

  const auth = useAuthContext();

  const details = computed(() => {
    return [
      {
        name: "global.name",
        text: auth.user?.name || t("global.unknown"),
      },
      {
        name: "global.email",
        text: auth.user?.email || t("global.unknown"),
      },
    ] as Detail[];
  });

  async function deleteProfile() {
    const result = await confirm.open({
      title: t("profile.delete_account"),
      message: t("profile.delete_account_confirm"),
      tone: "destructive",
    });

    if (result.isCanceled) {
      return;
    }

    const session = auth.sessionVersion;
    const response = await api.user.delete().catch(() => null);
    if (auth.sessionVersion !== session) return;
    if (response?.response?.status !== 204) {
      toast.error(t("profile.toast.failed_delete_account"));
      return;
    }

    toast.success(t("profile.toast.account_deleted"));
    await auth.invalidateSession();
    apiLog.clear();
    await navigateTo("/");
  }

  const passwordChange = reactive({
    loading: false,
    current: "",
    new: "",
    isValid: false,
  });

  function clearPasswordFields() {
    passwordChange.current = "";
    passwordChange.new = "";
    passwordChange.isValid = false;
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.ChangePassword, clearPasswordFields);
    onUnmounted(cleanup);
  });
  watch(
    activeDialog,
    (next, previous) => {
      if (previous === DialogID.ChangePassword && next !== DialogID.ChangePassword) clearPasswordFields();
    },
    { flush: "sync" }
  );
  onBeforeUnmount(clearPasswordFields);

  async function changePassword() {
    passwordChange.loading = true;
    if (!passwordChange.isValid) {
      passwordChange.loading = false;
      return;
    }

    const { error } = await api.user.changePassword(passwordChange.current, passwordChange.new);

    if (error) {
      toast.error(t("profile.toast.failed_change_password"));
      passwordChange.loading = false;
      return;
    }

    toast.success(t("profile.toast.password_changed"));
    closeDialog(DialogID.ChangePassword);
    passwordChange.new = "";
    passwordChange.current = "";
    passwordChange.loading = false;
  }

  async function logoutAllDevices() {
    const result = await confirm.open({
      title: t("profile.logout_all_devices"),
      message: t("profile.logout_all_confirm"),
      tone: "default",
    });
    if (result.isCanceled) {
      return;
    }

    const { error } = await api.user.logoutAll();
    if (error) {
      toast.error(t("profile.toast.failed_logout_all"));
      return;
    }

    // Every session token was revoked server-side, including this one, so clear
    // the local session and send the user back to the login flow.
    toast.success(t("profile.toast.logout_all_success"));
    auth.invalidateSession();
    apiLog.clear();
    navigateTo("/");
  }

  // ---------------------------------------------------------------------------
  // API keys

  const apiKeys = ref<APIKeyOut[]>([]);
  const apiKeysLoading = ref(false);
  const apiKeysFailed = ref(false);

  async function loadApiKeys() {
    apiKeysLoading.value = true;
    apiKeysFailed.value = false;
    try {
      const { data, error } = await api.user.listApiKeys();
      if (error) {
        apiKeysFailed.value = true;
        return;
      }
      apiKeys.value = data ?? [];
    } catch {
      apiKeysFailed.value = true;
    } finally {
      apiKeysLoading.value = false;
    }
  }

  onMounted(() => {
    void loadApiKeys();
  });

  const apiKeyForm = reactive({
    cableScope: "none" as "none" | "read" | "write",
    name: "",
    setExpiration: false,
    expiresAt: "",
    submitting: false,
  });

  function openCreateApiKey() {
    apiKeyForm.cableScope = "none";
    apiKeyForm.name = "";
    apiKeyForm.setExpiration = false;
    apiKeyForm.expiresAt = "";
    apiKeyForm.submitting = false;
    openDialog(DialogID.CreateApiKey);
  }

  const newApiKeyToken = ref<string | null>(null);

  async function submitCreateApiKey() {
    if (!apiKeyForm.name.trim() || apiKeyForm.submitting) return;

    let expiresAt: string | null = null;
    if (apiKeyForm.setExpiration) {
      const localExpiry = parseDateOnly(apiKeyForm.expiresAt);
      if (!localExpiry) {
        toast.error(t("profile.toast.api_key_invalid_expiry"));
        return;
      }
      localExpiry.setHours(23, 59, 59, 999);
      expiresAt = localExpiry.toISOString();
    }
    apiKeyForm.submitting = true;

    const { data, error } = await api.user.createApiKey({
      cableScope: apiKeyForm.cableScope,
      name: apiKeyForm.name.trim(),
      expiresAt,
    });

    apiKeyForm.submitting = false;

    if (error || !data) {
      toast.error(t("profile.toast.failed_api_key_create"));
      return;
    }

    closeDialog(DialogID.CreateApiKey);
    newApiKeyToken.value = data.token;
    openDialog(DialogID.CreateApiKeyResult);
    toast.success(t("profile.toast.api_key_created"));
    await loadApiKeys();
  }

  async function copyApiKey() {
    if (!newApiKeyToken.value) return;
    try {
      await navigator.clipboard.writeText(newApiKeyToken.value);
      toast.success(t("profile.api_key_copied"));
    } catch {
      // Clipboard API can be blocked by the browser; surface no error toast,
      // the user can still copy manually from the visible field.
    }
  }

  function dismissApiKeyResult() {
    closeDialog(DialogID.CreateApiKeyResult);
    newApiKeyToken.value = null;
  }

  async function revokeApiKey(key: APIKeyOut) {
    const result = await confirm.open({
      title: t("confirm.revoke_api_key"),
      message: t("profile.api_key_delete_confirm"),
      tone: "destructive",
    });
    if (result.isCanceled) return;

    const { error } = await api.user.deleteApiKey(key.id);
    if (error) {
      toast.error(t("profile.toast.failed_api_key_delete"));
      return;
    }
    toast.success(t("profile.toast.api_key_deleted"));
    await loadApiKeys();
  }

  // --- Single sign-on (OIDC) linking ---------------------------------------
  const route = useRoute();
  const router = useRouter();
  const publicApi = usePublicApi();

  const { data: serverStatus } = useAsyncData("profile-status", async () => {
    const { data, error } = await publicApi.status();
    return error ? null : data;
  });
  const { data: self, refresh: refreshSelf } = useAsyncData("profile-self", async () => {
    const { data } = await api.user.self();
    return data?.item ?? null;
  });

  const ssoAvailable = computed(() => !!serverStatus.value?.oidc?.enabled && !!serverStatus.value?.oidc?.initialized);
  const ssoLinked = computed(() => !!self.value?.oidcSubject);
  const hasPassword = computed(() => self.value?.hasPassword === true);
  const canLinkSso = computed(() => ssoAvailable.value && !ssoLinked.value && hasPassword.value);
  const canUnlinkSso = computed(
    () => ssoLinked.value && hasPassword.value && (ssoAvailable.value || !!serverStatus.value?.oidc?.allowLocal)
  );

  const ssoConfirm = reactive({
    mode: "link" as "link" | "unlink",
    password: "",
    loading: false,
  });

  function openSsoConfirm(mode: "link" | "unlink") {
    ssoConfirm.mode = mode;
    ssoConfirm.password = "";
    ssoConfirm.loading = false;
    openDialog(DialogID.OIDCConfirm);
  }

  async function submitSsoConfirm() {
    const linking = ssoConfirm.mode === "link";
    if (ssoConfirm.loading || !ssoConfirm.password || !(linking ? canLinkSso.value : canUnlinkSso.value)) return;
    const failure = linking ? "profile.toast.failed_sso_link" : "profile.toast.failed_sso_unlink";
    ssoConfirm.loading = true;
    try {
      const result = await (linking
        ? api.user.startOidcLink(ssoConfirm.password)
        : api.user.unlinkOidc(ssoConfirm.password));
      if (result.error) {
        const body = result.data as { error?: string } | undefined;
        const mismatch = result.response?.status === 422 && body?.error === "oidc_password_mismatch";
        toast.error(t(mismatch ? "profile.toast.sso_wrong_password" : failure));
        return;
      }
      if (linking) {
        const authUrl = result.data?.authUrl;
        if (!authUrl) {
          toast.error(t(failure));
          return;
        }
        window.location.href = authUrl;
        return;
      }
      toast.success(t("profile.toast.sso_unlinked"));
      closeDialog(DialogID.OIDCConfirm);
      await refreshSelf();
    } catch {
      toast.error(t(failure));
    } finally {
      ssoConfirm.password = "";
      ssoConfirm.loading = false;
    }
  }

  // Report the outcome of a link flow, which returns here from the provider.
  onMounted(() => {
    const linked = route.query.oidc_linked;
    const linkError = route.query.oidc_error;
    if (!linked && typeof linkError !== "string") {
      return;
    }

    if (linked) {
      toast.success(t("profile.toast.sso_linked"));
    } else if (typeof linkError === "string" && linkError.startsWith("oidc_link_")) {
      toast.error(t(`profile.toast.${linkError}`));
    }

    const query = { ...route.query };
    delete query.oidc_linked;
    delete query.oidc_error;
    router.replace({ query });
  });
</script>

<template>
  <div>
    <Dialog :dialog-id="DialogID.CreateApiKey">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("profile.api_key_create") }}</DialogTitle>
        </DialogHeader>

        <form @submit.prevent="submitCreateApiKey">
          <FormTextField
            v-model="apiKeyForm.name"
            :label="$t('profile.api_key_name')"
            :placeholder="$t('profile.api_key_name_placeholder')"
            :required="true"
            class="mb-2"
          />
          <div class="mb-2 max-w-[260px]">
            <FormCheckbox v-model="apiKeyForm.setExpiration" :label="$t('profile.api_key_set_expiration')" />
          </div>
          <p v-if="!apiKeyForm.setExpiration" class="mb-2 text-sm text-muted-foreground">
            {{ $t("profile.api_key_default_expiration") }}
          </p>
          <div v-if="apiKeyForm.setExpiration" class="mb-2">
            <label class="mb-1 block text-sm font-medium">{{ $t("profile.api_key_expires_at") }}</label>
            <input
              v-model="apiKeyForm.expiresAt"
              type="date"
              class="w-full rounded-md border bg-background px-3 py-2 text-sm"
              :required="apiKeyForm.setExpiration"
            />
          </div>
          <CableScopeSelect v-model="apiKeyForm.cableScope" />

          <DialogFooter>
            <Button v-write-guard :disabled="apiKeyForm.submitting || !apiKeyForm.name.trim()" type="submit">
              <MdiLoading v-if="apiKeyForm.submitting" class="animate-spin" />
              {{ $t("global.add") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <Dialog :dialog-id="DialogID.CreateApiKeyResult">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("profile.api_key_token_label") }}</DialogTitle>
        </DialogHeader>

        <p class="text-sm text-muted-foreground">
          {{ $t("profile.api_key_token_warning") }}
        </p>

        <div class="flex items-center gap-2">
          <input
            :value="newApiKeyToken ?? ''"
            readonly
            class="w-full rounded-md border bg-muted px-3 py-2 font-mono text-sm"
            @focus="($event.target as HTMLInputElement).select()"
          />
          <Button variant="outline" size="icon" :aria-label="$t('profile.api_key_copy')" @click="copyApiKey">
            <MdiContentCopy />
          </Button>
        </div>

        <DialogFooter>
          <Button @click="dismissApiKeyResult">{{ $t("global.close") }}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <Dialog :dialog-id="DialogID.OIDCConfirm">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {{
              ssoConfirm.mode === "link" ? $t("profile.sso_confirm_link_title") : $t("profile.sso_confirm_unlink_title")
            }}
          </DialogTitle>
        </DialogHeader>

        <form id="sso-confirm-form" name="sso-confirm" method="post" @submit.prevent="submitSsoConfirm">
          <p class="mb-2 text-sm text-muted-foreground">
            {{ $t("profile.sso_confirm_description") }}
          </p>
          <FormPassword
            id="sso-current-password"
            v-model="ssoConfirm.password"
            :label="$t('profile.current_password')"
            name="current-password"
            autocomplete="current-password"
            placeholder=""
            :required="true"
          />

          <DialogFooter class="mt-4">
            <Button v-write-guard :disabled="!ssoConfirm.password || ssoConfirm.loading" type="submit">
              <MdiLoading v-if="ssoConfirm.loading" class="animate-spin" />
              {{ ssoConfirm.mode === "link" ? $t("profile.sso_link") : $t("profile.sso_unlink") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <Dialog :dialog-id="DialogID.ChangePassword">
      <DialogContent>
        <DialogHeader>
          <DialogTitle> {{ $t("profile.change_password") }} </DialogTitle>
        </DialogHeader>

        <form id="change-password-form" name="change-password" method="post" @submit.prevent="changePassword">
          <FormPassword
            id="current-password"
            v-model="passwordChange.current"
            :label="$t('profile.current_password')"
            name="current-password"
            autocomplete="current-password"
            placeholder=""
            :required="true"
            class="mb-2"
          />
          <FormPassword
            id="new-password"
            v-model="passwordChange.new"
            :label="$t('profile.new_password')"
            name="new-password"
            autocomplete="new-password"
            placeholder=""
            :min-length="PASSWORD_MIN_LENGTH"
            :passwordrules="PASSWORD_RULES"
            :required="true"
          />
          <PasswordScore v-model:valid="passwordChange.isValid" :password="passwordChange.new" />

          <DialogFooter>
            <Button v-write-guard :disabled="!passwordChange.isValid || passwordChange.loading" type="submit">
              <MdiLoading v-if="passwordChange.loading" class="animate-spin" />
              {{ $t("global.save") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <BaseContainer class="flex flex-col gap-4">
      <AppPageHeader :title="$t('profile.user_profile')" class="mb-0">
        <template #description>{{ $t("profile.user_profile_sub") }}</template>
      </AppPageHeader>
      <TabsRoot :model-value="selectedTab" activation-mode="manual" class="space-y-4">
        <DetailTabList :tabs="tabs" :selected="selectedTab" :label="$t('profile.user_profile')" @select="selectTab" />
        <TabsContent value="account" class="space-y-4">
          <BaseCard>
            <DetailsSection :details="details" />

            <div class="flex flex-wrap gap-2 border-t p-4">
              <Button v-write-guard variant="outline" size="sm" @click="openDialog(DialogID.ChangePassword)">
                {{ $t("profile.change_password") }}
              </Button>
              <Button v-write-guard variant="outline" size="sm" @click="logoutAllDevices">
                {{ $t("profile.logout_all_devices") }}
              </Button>
            </div>
          </BaseCard>

          <BaseCard v-if="ssoAvailable || ssoLinked" plain-title>
            <template #title>
              <BaseSectionHeader>
                <MdiShieldAccount class="-mt-1 mr-2" aria-hidden="true" />
                <span>{{ $t("profile.sso") }}</span>
                <template #description>{{ $t("profile.sso_sub") }}</template>
              </BaseSectionHeader>
            </template>

            <div class="space-y-3 px-4 pb-4 text-sm">
              <p>
                {{ ssoLinked ? $t("profile.sso_linked") : $t("profile.sso_not_linked") }}
              </p>
              <p v-if="ssoLinked && !hasPassword" class="text-muted-foreground">
                {{ $t("profile.sso_no_password") }}
              </p>
              <div v-if="canLinkSso || canUnlinkSso">
                <Button v-if="canLinkSso" v-write-guard variant="outline" size="sm" @click="openSsoConfirm('link')">
                  {{ $t("profile.sso_link") }}
                </Button>
                <Button
                  v-else-if="canUnlinkSso"
                  v-write-guard
                  variant="outline"
                  size="sm"
                  @click="openSsoConfirm('unlink')"
                >
                  {{ $t("profile.sso_unlink") }}
                </Button>
              </div>
            </div>
          </BaseCard>

          <ProfilePasskeys />

          <BaseCard plain-title>
            <template #title>
              <BaseSectionHeader>
                <MdiDelete class="-mt-1 mr-2" />
                <span> {{ $t("profile.delete_account") }} </span>
                <template #description>
                  {{ $t("profile.delete_account_sub") }}
                </template>
              </BaseSectionHeader>
            </template>
            <div class="border-t-2 p-4 px-6">
              <Button v-write-guard size="sm" variant="destructive-outline" @click="deleteProfile">
                {{ $t("profile.delete_account") }}
              </Button>
            </div>
          </BaseCard>
        </TabsContent>
        <TabsContent value="display" class="space-y-4">
          <BaseCard plain-title>
            <template #title>
              <BaseSectionHeader>
                <MdiTranslate class="mr-2" aria-hidden="true" />
                <span>{{ $t("profile.language_and_formats") }}</span>
              </BaseSectionHeader>
            </template>
            <LanguageSelector />
          </BaseCard>

          <BaseCard plain-title>
            <template #title>
              <BaseSectionHeader>
                <MdiFill class="mr-2" />
                <span> {{ $t("profile.theme_settings") }} </span>
                <template #description>
                  {{ $t("profile.theme_settings_sub") }}
                </template>
              </BaseSectionHeader>
            </template>

            <div class="px-4 pb-4">
              <div class="mb-4 flex flex-col gap-4">
                <Label class="flex cursor-pointer items-center gap-2">
                  <Switch v-model="preferences.displayLegacyHeader" />
                  {{ $t("profile.old_header") }}
                </Label>
                <Label class="flex cursor-pointer items-center gap-2">
                  <Switch v-model="preferences.legacyImageFit" />
                  {{ $t("profile.crop_photos") }}
                </Label>
              </div>
              <ThemePicker />
            </div>
          </BaseCard>

          <ProfileListSettings />

          <BaseCard plain-title>
            <template #title>
              <BaseSectionHeader>
                <MdiCellphone class="mr-2" aria-hidden="true" />
                <span> {{ $t("profile.mobile_tab_bar") }} </span>
                <template #description>
                  {{ $t("profile.mobile_tab_bar_sub") }}
                </template>
              </BaseSectionHeader>
            </template>

            <div class="grid gap-3 px-4 pb-4 sm:grid-cols-2">
              <div>
                <Label for="mobileCenterAction">{{ $t("profile.mobile_center_action") }}</Label>
                <Select v-model="preferences.mobileCenterAction">
                  <SelectTrigger id="mobileCenterAction">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="add">{{ $t("components.app.bottom_tab_bar.add") }}</SelectItem>
                    <SelectItem value="scan">{{ $t("components.app.bottom_tab_bar.scan") }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div>
                <Label for="mobilePrimaryTab">{{ $t("profile.mobile_primary_tab") }}</Label>
                <Select v-model="preferences.mobilePrimaryTab">
                  <SelectTrigger id="mobilePrimaryTab">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="locations">{{ $t("menu.locations") }}</SelectItem>
                    <SelectItem value="tags">{{ $t("global.tags") }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
          </BaseCard>
        </TabsContent>
        <TabsContent value="adding" class="space-y-4">
          <BaseCard plain-title>
            <template #title>
              <BaseSectionHeader>
                <MdiContentCopy class="mr-2" aria-hidden="true" />
                <span>{{ $t("items.duplicate.title") }}</span>
                <template #description>{{ $t("items.duplicate.override_instructions") }}</template>
              </BaseSectionHeader>
            </template>
            <div class="px-4 pb-4 sm:px-6">
              <ItemDuplicateSettings v-model="preferences.duplicateSettings" />
            </div>
          </BaseCard>

          <ProfileProductLookupSettings />
        </TabsContent>
        <TabsContent value="api" class="space-y-4">
          <BaseCard plain-title>
            <template #title>
              <BaseSectionHeader>
                <MdiKeyVariant class="-mt-1 mr-2" />
                <span>{{ $t("profile.api_keys") }}</span>
                <template #description>{{ $t("profile.api_keys_sub") }}</template>
              </BaseSectionHeader>
            </template>

            <div class="px-4 pb-4">
              <div class="mx-1 divide-y rounded-md border">
                <div v-if="apiKeysFailed" class="flex flex-wrap items-center justify-between gap-2 p-2">
                  <p role="alert">{{ $t("profile.toast.failed_api_key_load") }}</p>
                  <Button variant="outline" size="sm" @click="loadApiKeys">{{ $t("global.retry") }}</Button>
                </div>
                <p v-else-if="!apiKeysLoading && apiKeys.length === 0" class="p-2 text-center text-sm">
                  {{ $t("profile.no_api_keys") }}
                </p>
                <article v-for="k in apiKeys" :key="k.id" class="p-2">
                  <div class="flex flex-wrap items-center gap-2">
                    <p class="mr-auto text-lg">{{ k.name }}</p>
                    <Button
                      v-write-guard
                      variant="destructive-outline"
                      size="icon"
                      :aria-label="$t('global.delete')"
                      @click="revokeApiKey(k)"
                    >
                      <MdiDelete />
                    </Button>
                  </div>
                  <div class="flex flex-wrap justify-between gap-x-4 gap-y-1 py-1 text-sm text-muted-foreground">
                    <p>
                      {{ $t("profile.api_key_created") }}:
                      <DateTime format="relative" datetime-type="time" :date="k.createdAt" />
                    </p>
                    <p>
                      {{ $t("profile.api_key_last_used") }}:
                      <template v-if="k.lastUsedAt">
                        <DateTime format="relative" datetime-type="time" :date="k.lastUsedAt" />
                      </template>
                      <template v-else>{{ $t("profile.api_key_never_used") }}</template>
                    </p>
                    <p>
                      {{ $t("profile.api_key_expires_at") }}:
                      <template v-if="k.expiresAt">
                        <DateTime format="human" datetime-type="date" :date="k.expiresAt" />
                      </template>
                      <template v-else>{{ $t("profile.api_key_no_expiration") }}</template>
                    </p>
                  </div>
                </article>
              </div>

              <div class="mt-4">
                <Button v-write-guard variant="outline" size="sm" @click="openCreateApiKey">
                  {{ $t("profile.api_key_create") }}
                </Button>
              </div>
            </div>
          </BaseCard>

          <ProfileWorkloadIdentity />
        </TabsContent>
        <TabsContent value="device" class="space-y-4">
          <ProfileOfflineData />

          <BaseCard plain-title>
            <template #title>
              <BaseSectionHeader>
                <span> {{ $t("diagnostics.title") }} </span>
                <template #description> {{ $t("diagnostics.subtitle") }} </template>
              </BaseSectionHeader>
            </template>
            <div class="border-t-2 p-4 px-6">
              <Button as-child size="sm" variant="outline">
                <NuxtLink to="/diagnostics">{{ $t("diagnostics.open") }}</NuxtLink>
              </Button>
            </div>
          </BaseCard>
        </TabsContent>
      </TabsRoot>
    </BaseContainer>
  </div>
</template>
