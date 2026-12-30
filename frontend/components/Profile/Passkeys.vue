<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiDelete from "~icons/mdi/delete";
  import MdiFingerprint from "~icons/mdi/fingerprint";
  import MdiLoading from "~icons/mdi/loading";
  import { Button } from "@/components/ui/button";
  import { Badge } from "@/components/ui/badge";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import DateTime from "@/components/global/DateTime.vue";
  import { createPasskeyCredential, isPasskeyCancelled, isWebAuthnSupported } from "~/lib/webauthn";
  import { utf8Length } from "~/lib/utils";
  import type { PasskeyOut } from "~~/lib/api/classes/users";
  import type { PasskeyStatus } from "~~/lib/api/public";

  const { t } = useI18n();
  const nuxt = useNuxtApp();
  const auth = useAuthContext();
  const publicApi = usePublicApi();
  const confirm = useConfirm();
  const { activeDialog, openDialog, closeDialog } = useDialog();

  const status = ref<PasskeyStatus | null>(null);
  const statusKnown = ref(false);
  const isDemo = ref(false);
  const passkeys = ref<PasskeyOut[]>([]);
  const loading = ref(false);
  const loadFailed = ref(false);
  const webAuthnSupported = ref(false);
  const deleting = shallowReactive(new Set<string>());
  const form = reactive({ name: "", submitting: false, invalidName: false });
  let loadRevision = 0;
  let disposed = false;
  let registration: AbortController | undefined;

  const showCard = computed(() => loadFailed.value || Boolean(status.value?.initialized || passkeys.value.length > 0));
  const canDelete = computed(() => statusKnown.value && !isDemo.value);
  const canAddPasskey = computed(() =>
    Boolean(canDelete.value && status.value?.enabled && status.value.initialized && webAuthnSupported.value)
  );

  async function load() {
    if (disposed || !auth.isAuthorized()) return;
    const revision = ++loadRevision;
    const session = auth.sessionVersion;
    const current = () => !disposed && revision === loadRevision && session === auth.sessionVersion;
    loading.value = true;
    statusKnown.value = false;
    try {
      const api = await nuxt.runWithContext(() => useUserApi());
      const [statusResult, listResult] = await Promise.allSettled([publicApi.status(), api.user.listPasskeys()]);
      if (!current()) return;
      if (statusResult.status === "fulfilled" && !statusResult.value.error && statusResult.value.data) {
        statusKnown.value = true;
        status.value = statusResult.value.data.passkeys ?? null;
        isDemo.value = Boolean(statusResult.value.data.demo);
      }
      const listOk = listResult.status === "fulfilled" && !listResult.value.error;
      if (listOk) passkeys.value = listResult.value.data ?? [];
      loadFailed.value = !statusKnown.value || !listOk;
    } catch {
      if (current()) loadFailed.value = true;
    } finally {
      if (current()) loading.value = false;
    }
  }

  onMounted(() => {
    webAuthnSupported.value = isWebAuthnSupported();
    void load();
  });
  onBeforeUnmount(() => {
    disposed = true;
    registration?.abort();
    closeDialog(DialogID.CreatePasskey);
  });
  watch(
    () => auth.sessionVersion,
    () => {
      loadRevision++;
      registration?.abort();
      closeDialog(DialogID.CreatePasskey);
      passkeys.value = [];
      deleting.clear();
      status.value = null;
      statusKnown.value = false;
      loadFailed.value = false;
      loading.value = false;
      void load();
    },
    { flush: "sync" }
  );
  watch(
    activeDialog,
    active => {
      if (active !== DialogID.CreatePasskey) registration?.abort();
    },
    { flush: "sync" }
  );

  function openCreate() {
    if (!canAddPasskey.value || form.submitting) return;
    form.name = "";
    form.invalidName = false;
    openDialog(DialogID.CreatePasskey);
  }

  async function submitCreate() {
    if (!canAddPasskey.value || form.submitting) return;
    const label = form.name.trim() || t("profile.passkeys.default_name");
    form.invalidName = utf8Length(label) > 255 || label.includes("\0");
    if (form.invalidName) return;

    const session = auth.sessionVersion;
    const controller = new AbortController();
    registration = controller;
    const sameSession = () => !disposed && session === auth.sessionVersion;
    const current = () => sameSession() && !controller.signal.aborted && activeDialog.value === DialogID.CreatePasskey;
    form.submitting = true;
    try {
      const api = await nuxt.runWithContext(() => useUserApi());
      if (!current()) return;
      const begin = await api.user.passkeyRegisterBegin();
      if (!current()) return;
      if (begin.error || !begin.data) {
        toast.error(t("profile.passkeys.toast.failed_create"));
        return;
      }

      const credential = await createPasskeyCredential(begin.data.options, controller.signal);
      if (!current()) return;
      const finish = await api.user.passkeyRegisterFinish(begin.data.challengeId, label, credential);
      if (!sameSession()) return;
      if (finish.error) {
        if (current()) toast.error(t("profile.passkeys.toast.failed_create"));
        return;
      }

      if (current()) {
        closeDialog(DialogID.CreatePasskey);
        toast.success(t("profile.passkeys.toast.created"));
      }
      await load();
    } catch (error) {
      if (current() && !isPasskeyCancelled(error)) toast.error(t("profile.passkeys.toast.failed_create"));
    } finally {
      if (registration === controller) {
        registration = undefined;
        form.submitting = false;
      }
    }
  }

  async function remove(pk: PasskeyOut) {
    if (!canDelete.value || deleting.has(pk.id)) return;
    const session = auth.sessionVersion;
    const sameSession = () => !disposed && session === auth.sessionVersion;
    const current = () => sameSession() && canDelete.value && passkeys.value.some(value => value.id === pk.id);
    deleting.add(pk.id);
    try {
      const api = await nuxt.runWithContext(() => useUserApi());
      if (!current()) return;
      const result = await confirm.open({
        title: t("confirm.remove_passkey"),
        message: t("profile.passkeys.delete_confirm"),
        tone: "destructive",
      });
      if (result.isCanceled || !current()) return;

      const response = await api.user.deletePasskey(pk.id);
      if (!sameSession()) return;
      if (response.status === 404) {
        await load();
      } else if (response.status === 409) {
        toast.error(t("profile.passkeys.toast.last_method"));
      } else if (response.error) {
        toast.error(t("profile.passkeys.toast.failed_delete"));
      } else {
        loadRevision++;
        passkeys.value = passkeys.value.filter(value => value.id !== pk.id);
        toast.success(t("profile.passkeys.toast.deleted"));
        await load();
      }
    } catch {
      if (sameSession()) toast.error(t("profile.passkeys.toast.failed_delete"));
    } finally {
      if (sameSession()) deleting.delete(pk.id);
    }
  }
</script>

<template>
  <div v-if="showCard">
    <Dialog :dialog-id="DialogID.CreatePasskey">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ $t("profile.passkeys.create") }}</DialogTitle>
        </DialogHeader>

        <form class="flex flex-col gap-3" @submit.prevent="submitCreate">
          <FormTextField
            v-model="form.name"
            :label="$t('profile.passkeys.name')"
            :placeholder="$t('profile.passkeys.name_placeholder')"
            data-testid="passkey-name-input"
          />

          <p v-if="form.invalidName" role="alert" class="text-sm text-destructive">
            {{ $t("profile.passkeys.invalid_name") }}
          </p>
          <DialogFooter>
            <Button
              v-write-guard
              :disabled="form.submitting || !canAddPasskey"
              type="submit"
              data-testid="passkey-submit-button"
            >
              <MdiLoading v-if="form.submitting" class="animate-spin" />
              {{ $t("profile.passkeys.create") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <BaseCard plain-title>
      <template #title>
        <BaseSectionHeader>
          <MdiFingerprint class="-mt-1 mr-2" aria-hidden="true" />
          <span>{{ $t("profile.passkeys.title") }}</span>
          <template #description>{{ $t("profile.passkeys.sub") }}</template>
        </BaseSectionHeader>
      </template>

      <div class="px-4 pb-4">
        <p v-if="loadFailed" role="alert" class="mb-3 text-sm text-destructive">
          {{ $t("profile.passkeys.toast.failed_load") }}
          <Button type="button" variant="outline" size="sm" :disabled="loading" @click="load">
            {{ $t("components.overview.retry") }}
          </Button>
        </p>
        <div class="mx-1 divide-y rounded-md border">
          <p v-if="!loading && !loadFailed && passkeys.length === 0" class="p-2 text-center text-sm">
            {{ $t("profile.passkeys.none") }}
          </p>
          <article v-for="pk in passkeys" :key="pk.id" class="p-2" data-testid="passkey-row">
            <div class="flex flex-wrap items-center gap-2">
              <p class="mr-auto flex items-center gap-2 text-lg">
                <span>{{ pk.name }}</span>
                <Badge v-if="pk.backupState" variant="secondary">{{ $t("profile.passkeys.synced") }}</Badge>
                <Badge v-if="pk.cloneWarning" variant="destructive">{{ $t("profile.passkeys.clone_warning") }}</Badge>
              </p>
              <Button
                v-if="!isDemo"
                v-write-guard
                variant="destructive-outline"
                size="icon"
                :aria-label="$t('global.delete')"
                data-testid="passkey-delete-button"
                :disabled="!canDelete || deleting.has(pk.id)"
                @click="remove(pk)"
              >
                <MdiDelete />
              </Button>
            </div>
            <div class="flex flex-wrap justify-between gap-x-4 gap-y-1 py-1 text-sm text-muted-foreground">
              <p>
                {{ $t("profile.passkeys.created") }}:
                <DateTime format="relative" datetime-type="time" :date="pk.createdAt" />
              </p>
              <p>
                {{ $t("profile.passkeys.last_used") }}:
                <template v-if="pk.lastUsedAt">
                  <DateTime format="relative" datetime-type="time" :date="pk.lastUsedAt" />
                </template>
                <template v-else>{{ $t("profile.api_key_never_used") }}</template>
              </p>
            </div>
          </article>
        </div>

        <p v-if="status && !status.enabled" class="mt-3 text-sm text-muted-foreground">
          {{ $t("profile.passkeys.disabled_local_login") }}
        </p>
        <p v-else-if="!webAuthnSupported" class="mt-3 text-sm text-muted-foreground">
          {{ $t("profile.passkeys.unsupported") }}
        </p>

        <div class="mt-4">
          <Button
            v-write-guard
            variant="outline"
            size="sm"
            :disabled="!canAddPasskey || form.submitting"
            data-testid="add-passkey-button"
            @click="openCreate"
          >
            {{ $t("profile.passkeys.create") }}
          </Button>
        </div>
      </div>
    </BaseCard>
  </div>
</template>
