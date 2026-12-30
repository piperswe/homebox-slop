<script setup lang="ts">
  import CableScopeSelect from "~/components/Profile/CableScopeSelect.vue";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiDelete from "~icons/mdi/delete";
  import MdiContentCopy from "~icons/mdi/content-copy";
  import MdiLoading from "~icons/mdi/loading";
  import MdiPlus from "~icons/mdi/plus";
  import MdiClose from "~icons/mdi/close";
  import MdiServerNetwork from "~icons/mdi/server-network";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import FormTextField from "~/components/Form/TextField.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import DateTime from "@/components/global/DateTime.vue";
  import { utf8Length } from "~/lib/utils";
  import { route } from "~~/lib/api/base";
  import type { FederatedCredentialOut, WorkloadIdentityConfigOut } from "~~/lib/api/types/data-contracts";

  const { t } = useI18n();
  const nuxt = useNuxtApp();
  const auth = useAuthContext();
  const confirm = useConfirm();
  const { activeDialog, openDialog, closeDialog } = useDialog();

  const config = ref<WorkloadIdentityConfigOut | null>(null);
  const credentials = ref<FederatedCredentialOut[]>([]);
  const loading = ref(false);
  const loadFailed = ref(false);
  const verified = ref(false);
  const deleting = shallowReactive(new Set<string>());
  let loadRevision = 0;
  let dialogRevision = 0;
  let disposed = false;

  const exchangeUrl = computed(() => {
    if (typeof window === "undefined") return route("/users/token-exchange");
    return new URL(route("/users/token-exchange"), window.location.origin).toString();
  });

  async function load() {
    if (disposed || !auth.isAuthorized()) return;
    const revision = ++loadRevision;
    const session = auth.sessionVersion;
    const current = () => !disposed && revision === loadRevision && session === auth.sessionVersion;
    loading.value = true;
    verified.value = false;
    loadFailed.value = false;
    try {
      const api = await nuxt.runWithContext(() => useUserApi());
      const status = await api.user.workloadIdentityConfig();
      if (!current()) return;
      if (status.error || !status.data) {
        loadFailed.value = true;
        return;
      }
      config.value = status.data;
      if (!status.data.enabled) {
        credentials.value = [];
        return;
      }

      const list = await api.user.listFederatedCredentials();
      if (!current()) return;
      if (list.error) {
        loadFailed.value = true;
        return;
      }
      credentials.value = list.data ?? [];
      verified.value = true;
    } catch {
      if (current()) loadFailed.value = true;
    } finally {
      if (current()) loading.value = false;
    }
  }

  onMounted(() => void load());
  onBeforeUnmount(() => {
    disposed = true;
    closeDialog(DialogID.CreateFederatedCredential);
  });
  watch(
    activeDialog,
    active => {
      if (active !== DialogID.CreateFederatedCredential) {
        dialogRevision++;
        form.submitting = false;
      }
    },
    { flush: "sync" }
  );
  watch(
    () => auth.sessionVersion,
    () => {
      closeDialog(DialogID.CreateFederatedCredential);
      loadRevision++;
      deleting.clear();
      config.value = null;
      credentials.value = [];
      verified.value = false;
      loading.value = false;
      loadFailed.value = false;
      void load();
    },
    { flush: "sync" }
  );

  type ConditionRow = { key: string; value: string };

  const form = reactive({
    cableScope: "none" as "none" | "read" | "write",
    name: "",
    issuer: "",
    subject: "",
    audience: "",
    conditions: [] as ConditionRow[],
    submitting: false,
  });

  const conditions = computed(() =>
    form.conditions
      .map(({ key, value }) => [key.trim(), value] as const)
      .filter(([key, value]) => key !== "" || value !== "")
  );
  const duplicateCondition = computed(
    () => new Set(conditions.value.map(([key]) => key)).size !== conditions.value.length
  );
  const fields = computed(() => ({
    name: form.name.trim(),
    issuer: form.issuer,
    subject: form.subject.trim(),
    audience: form.audience.trim(),
  }));
  const invalidLength = computed(
    () =>
      utf8Length(fields.value.name) > 255 ||
      utf8Length(fields.value.issuer) > 2048 ||
      utf8Length(fields.value.subject) > 1024 ||
      utf8Length(fields.value.audience) > 1024 ||
      conditions.value.length > 16 ||
      conditions.value.some(([key, value]) => [...key].length > 255 || [...value].length > 1024)
  );
  const canSubmit = computed(
    () =>
      verified.value &&
      !form.submitting &&
      !invalidLength.value &&
      !duplicateCondition.value &&
      Object.values(fields.value).every(Boolean) &&
      conditions.value.every(([key, value]) => key !== "" && value !== "")
  );

  function openCreate() {
    if (!verified.value || form.submitting) return;
    form.cableScope = "none";
    form.name = "";
    form.issuer = config.value?.allowedIssuers.length === 1 ? config.value.allowedIssuers[0]! : "";
    form.subject = "";
    form.audience = typeof window === "undefined" ? "" : window.location.origin;
    form.conditions = [];
    form.submitting = false;
    openDialog(DialogID.CreateFederatedCredential);
  }

  async function submitCreate() {
    if (!canSubmit.value) return;
    const session = auth.sessionVersion;
    const revision = dialogRevision;
    const sameSession = () => !disposed && auth.sessionVersion === session;
    const current = () =>
      sameSession() && revision === dialogRevision && activeDialog.value === DialogID.CreateFederatedCredential;
    const payload = {
      ...fields.value,
      cableScope: form.cableScope,
      claimConditions: Object.fromEntries(conditions.value),
    };
    form.submitting = true;

    try {
      const api = await nuxt.runWithContext(() => useUserApi());
      if (!current()) return;
      const { data, error } = await api.user.createFederatedCredential(payload);
      if (!sameSession()) return;
      if (error || !data) {
        if (current()) toast.error(t("profile.workload_identity.toast.failed_create"));
        return;
      }
      if (current()) {
        closeDialog(DialogID.CreateFederatedCredential);
        toast.success(t("profile.workload_identity.toast.created"));
      }
      await load();
    } catch {
      if (current()) toast.error(t("profile.workload_identity.toast.failed_create"));
    } finally {
      if (current()) form.submitting = false;
    }
  }

  async function remove(cred: FederatedCredentialOut) {
    if (!verified.value || deleting.has(cred.id)) return;
    const session = auth.sessionVersion;
    const sameSession = () => !disposed && auth.sessionVersion === session;
    deleting.add(cred.id);
    try {
      const api = await nuxt.runWithContext(() => useUserApi());
      if (!sameSession()) return;
      const result = await confirm.open({
        title: t("confirm.delete_federated_credential"),
        message: t("profile.workload_identity.delete_confirm"),
        tone: "destructive",
      });
      if (
        result.isCanceled ||
        !sameSession() ||
        !verified.value ||
        !credentials.value.some(value => value.id === cred.id)
      )
        return;
      const { error } = await api.user.deleteFederatedCredential(cred.id);
      if (!sameSession()) return;
      if (error) {
        toast.error(t("profile.workload_identity.toast.failed_delete"));
        return;
      }
      loadRevision++;
      credentials.value = credentials.value.filter(value => value.id !== cred.id);
      toast.success(t("profile.workload_identity.toast.deleted"));
      await load();
    } catch {
      if (sameSession()) toast.error(t("profile.workload_identity.toast.failed_delete"));
    } finally {
      if (sameSession()) deleting.delete(cred.id);
    }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(t("profile.api_key_copied"));
    } catch {
      // The clipboard can be blocked by the browser; the text stays visible
      // for manual copying.
    }
  }

  function example(cred: FederatedCredentialOut) {
    return [
      `curl -s -X POST '${exchangeUrl.value}' \\`,
      `  -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange \\`,
      `  -d subject_token_type=urn:ietf:params:oauth:token-type:jwt \\`,
      `  -d client_id=${cred.id} \\`,
      `  --data-urlencode "subject_token=$WORKLOAD_JWT"`,
    ].join("\n");
  }
</script>

<template>
  <div v-if="config?.enabled || loadFailed">
    <Dialog v-if="config?.enabled" :dialog-id="DialogID.CreateFederatedCredential">
      <DialogContent class="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{{ $t("profile.workload_identity.create") }}</DialogTitle>
        </DialogHeader>

        <form class="flex flex-col gap-3" @submit.prevent="submitCreate">
          <FormTextField
            v-model="form.name"
            :label="$t('profile.workload_identity.name')"
            :placeholder="$t('profile.workload_identity.name_placeholder')"
            :max-length="255"
            :min-length="1"
          />

          <div class="flex flex-col gap-1.5">
            <Label for="wi-issuer" class="px-1">{{ $t("profile.workload_identity.issuer") }}</Label>
            <Select id="wi-issuer" v-model="form.issuer">
              <SelectTrigger>
                <SelectValue :placeholder="$t('profile.workload_identity.issuer_placeholder')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="iss in config.allowedIssuers" :key="iss" :value="iss">{{ iss }}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div>
            <FormTextField
              v-model="form.subject"
              :label="$t('profile.workload_identity.subject')"
              :placeholder="$t('profile.workload_identity.subject_placeholder')"
              :max-length="1024"
              :min-length="1"
            />
            <p class="mt-1 px-1 text-xs text-muted-foreground">{{ $t("profile.workload_identity.subject_help") }}</p>
          </div>

          <div>
            <FormTextField
              v-model="form.audience"
              :label="$t('profile.workload_identity.audience')"
              :max-length="1024"
              :min-length="1"
            />
            <p class="mt-1 px-1 text-xs text-muted-foreground">{{ $t("profile.workload_identity.audience_help") }}</p>
          </div>

          <div class="flex flex-col gap-1.5">
            <Label class="px-1">{{ $t("profile.workload_identity.conditions") }}</Label>
            <p class="px-1 text-xs text-muted-foreground">{{ $t("profile.workload_identity.conditions_help") }}</p>
            <div v-for="(c, i) in form.conditions" :key="i" class="flex items-center gap-2">
              <Input
                v-model="c.key"
                :placeholder="$t('profile.workload_identity.condition_claim')"
                :aria-label="$t('profile.workload_identity.condition_claim')"
              />
              <Input
                v-model="c.value"
                :placeholder="$t('profile.workload_identity.condition_value')"
                :aria-label="$t('profile.workload_identity.condition_value')"
              />
              <Button
                type="button"
                variant="ghost"
                size="icon"
                :aria-label="$t('global.delete')"
                @click="form.conditions.splice(i, 1)"
              >
                <MdiClose />
              </Button>
            </div>
            <div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                :disabled="form.conditions.length >= 16"
                @click="form.conditions.push({ key: '', value: '' })"
              >
                <MdiPlus />
                {{ $t("profile.workload_identity.add_condition") }}
              </Button>
            </div>
          </div>

          <CableScopeSelect v-model="form.cableScope" />

          <p v-if="duplicateCondition" role="alert" class="text-sm text-destructive">
            {{ $t("profile.workload_identity.duplicate_condition") }}
          </p>
          <p v-if="invalidLength" role="alert" class="text-sm text-destructive">
            {{ $t("profile.workload_identity.invalid_length") }}
          </p>
          <DialogFooter>
            <Button v-write-guard :disabled="!canSubmit" type="submit">
              <MdiLoading v-if="form.submitting" class="animate-spin" />
              {{ $t("global.add") }}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <BaseCard>
      <template #title>
        <BaseSectionHeader>
          <MdiServerNetwork class="-mt-1 mr-2" />
          <span>{{ $t("profile.workload_identity.title") }}</span>
          <template #description>{{ $t("profile.workload_identity.sub") }}</template>
        </BaseSectionHeader>
      </template>

      <div class="px-4 pb-4">
        <p v-if="loadFailed" role="alert" class="mb-3 text-sm text-destructive">
          {{ $t("profile.workload_identity.toast.failed_load") }}
          <Button type="button" variant="outline" size="sm" :disabled="loading" @click="load">
            {{ $t("components.overview.retry") }}
          </Button>
        </p>
        <div class="mx-1 divide-y rounded-md border">
          <p v-if="!loading && !loadFailed && credentials.length === 0" class="p-2 text-center text-sm">
            {{ $t("profile.workload_identity.none") }}
          </p>
          <article v-for="c in credentials" :key="c.id" class="p-2">
            <div class="flex flex-wrap items-center gap-2">
              <p class="mr-auto text-lg">{{ c.name }}</p>
              <Button
                v-write-guard
                variant="destructive-outline"
                size="icon"
                :aria-label="$t('global.delete')"
                :disabled="!verified || deleting.has(c.id)"
                @click="remove(c)"
              >
                <MdiDelete />
              </Button>
            </div>
            <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 py-1 text-sm">
              <dt class="text-muted-foreground">{{ $t("profile.workload_identity.client_id") }}</dt>
              <dd class="flex min-w-0 items-center gap-1">
                <code class="truncate">{{ c.id }}</code>
                <Button
                  variant="ghost"
                  size="icon"
                  class="size-6"
                  :aria-label="$t('profile.api_key_copy')"
                  @click="copy(c.id)"
                >
                  <MdiContentCopy class="size-3.5" />
                </Button>
              </dd>
              <dt class="text-muted-foreground">{{ $t("profile.workload_identity.issuer") }}</dt>
              <dd class="break-all">{{ c.issuer }}</dd>
              <dt class="text-muted-foreground">{{ $t("profile.workload_identity.subject") }}</dt>
              <dd class="break-all">
                <code>{{ c.subject }}</code>
              </dd>
              <dt class="text-muted-foreground">{{ $t("profile.workload_identity.audience") }}</dt>
              <dd class="break-all">{{ c.audience }}</dd>
              <template v-if="Object.keys(c.claimConditions).length > 0">
                <dt class="text-muted-foreground">{{ $t("profile.workload_identity.conditions") }}</dt>
                <dd class="break-all">
                  <code v-for="(v, k) in c.claimConditions" :key="k" class="block">{{ k }} = {{ v }}</code>
                </dd>
              </template>
              <dt class="text-muted-foreground">{{ $t("profile.api_key_last_used") }}</dt>
              <dd>
                <DateTime v-if="c.lastUsedAt" format="relative" datetime-type="time" :date="c.lastUsedAt" />
                <template v-else>{{ $t("profile.api_key_never_used") }}</template>
              </dd>
            </dl>
            <details class="text-sm">
              <summary class="cursor-pointer text-muted-foreground">
                {{ $t("profile.workload_identity.usage") }}
              </summary>
              <div class="relative mt-1">
                <pre class="overflow-x-auto rounded-md bg-muted p-2 pr-10 text-xs">{{ example(c) }}</pre>
                <Button
                  variant="ghost"
                  size="icon"
                  class="absolute right-1 top-1 size-7"
                  :aria-label="$t('profile.api_key_copy')"
                  @click="copy(example(c))"
                >
                  <MdiContentCopy class="size-4" />
                </Button>
              </div>
              <p class="mt-1 text-xs text-muted-foreground">{{ $t("profile.workload_identity.usage_help") }}</p>
            </details>
          </article>
        </div>

        <div class="mt-4">
          <Button
            v-write-guard
            variant="outline"
            size="sm"
            :disabled="!verified || form.submitting"
            @click="openCreate"
          >
            {{ $t("profile.workload_identity.create") }}
          </Button>
        </div>
      </div>
    </BaseCard>
  </div>
</template>
