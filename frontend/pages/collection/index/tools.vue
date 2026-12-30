<template>
  <div>
    <AppImportDialog />
    <BaseContainer class="m-0 flex flex-col gap-4 px-0">
      <AppPageHeader :level="2" :title="$t('collection.tabs.tools')" class="mb-0" />
      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiDatabase class="mr-2" />
            <span> {{ $t("tools.import_export") }} </span>
            <template #description>
              {{ $t("tools.import_export_sub") }}
            </template>
          </BaseSectionHeader>
        </template>
        <div class="divide-y border-t px-6 pb-3">
          <DetailAction v-write-guard :disabled="!collection" @action="openDialog(DialogID.Import)">
            <template #title> {{ $t("tools.import_export_set.import") }} </template>
            <!-- eslint-disable-next-line vue/no-v-html -->
            <div v-html="DOMPurify.sanitize($t('tools.import_export_set.import_sub'))" />
            <template #button> {{ $t("tools.import_export_set.import_button") }} </template>
          </DetailAction>
          <DetailAction :disabled="!collection" @action="getExportCSV()">
            <template #title>{{ $t("tools.import_export_set.export") }}</template>
            {{ $t("tools.import_export_set.export_sub") }}
            <template #button> {{ $t("tools.import_export_set.export_button") }} </template>
          </DetailAction>
        </div>
      </BaseCard>
      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiPackageVariant class="mr-2" />
            <span> {{ $t("tools.backups") }} </span>
            <template #description> {{ $t("tools.backups_sub") }} </template>
          </BaseSectionHeader>
        </template>
        <div class="divide-y border-t px-6 pb-3">
          <DetailAction v-write-guard :disabled="!collection" @action="startBackup">
            <template #title>{{ $t("tools.backups_set.create") }}</template>
            {{ $t("tools.backups_set.create_sub") }}
            <template #button> {{ $t("tools.backups_set.create_button") }} </template>
          </DetailAction>
          <div class="py-3">
            <table
              v-if="backups.length > 0"
              class="w-full text-sm [&_td:not(:last-child)]:pr-2 [&_th:not(:last-child)]:pr-2 [&_th]:hyphens-none [&_th]:[overflow-wrap:normal]"
            >
              <thead>
                <tr class="text-left text-muted-foreground">
                  <th class="py-1">{{ $t("tools.backups_set.table.created") }}</th>
                  <th class="py-1">{{ $t("tools.backups_set.table.status") }}</th>
                  <th class="py-1">{{ $t("tools.backups_set.table.size") }}</th>
                  <th class="py-1 text-right">{{ $t("tools.backups_set.table.actions") }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="b in backups" :key="b.id" class="border-t">
                  <td class="py-2">{{ formatCreated(b.createdAt) }}</td>
                  <td class="py-2">
                    <span>{{ b.status }}</span>
                    <span v-if="b.status === 'running'"> ({{ b.progress }}%)</span>
                    <span v-if="b.status === 'failed' && b.error" class="block break-words text-xs text-destructive">
                      {{ b.error }}
                    </span>
                  </td>
                  <td class="py-2">{{ b.status === "completed" ? formatBytes(b.sizeBytes) : "—" }}</td>
                  <td class="space-x-2 py-2 text-right">
                    <a
                      v-if="b.status === 'completed' && b.kind === 'export' && b.sizeBytes > 0 && b.artifactPath"
                      :href="downloadUrl(b.id)"
                      class="text-primary underline"
                      :download="`homebox-export-${b.id}.zip`"
                    >
                      {{ $t("tools.backups_set.download") }}
                    </a>
                    <Button v-write-guard variant="destructive-outline" size="sm" @click="deleteBackup(b.id)">
                      {{ $t("global.delete") }}
                    </Button>
                  </td>
                </tr>
              </tbody>
            </table>
            <p v-else class="text-sm text-muted-foreground">
              {{ $t("tools.backups_set.list_empty") }}
            </p>
          </div>
          <!-- The server restores for an owner only, and never in a demo. -->
          <DetailAction v-if="role !== 'member'">
            <template #title>{{ $t("tools.backups_set.restore") }}</template>
            {{ $t("tools.backups_set.restore_sub") }}
            <span v-if="status?.demo" class="mt-2 block font-medium">{{ $t("tools.demo_mode_error.restore") }}</span>
            <label class="mt-3 block max-w-sm">
              <span class="block text-sm font-medium">{{ $t("garage.restore.currency") }}</span>
              <input
                v-model="restoreCurrency"
                :disabled="!restorable"
                maxlength="10"
                class="w-full rounded-md border bg-background px-3 py-2"
              />
              <span class="block text-xs text-muted-foreground">{{ $t("garage.restore.currency_help") }}</span>
            </label>
            <template #action>
              <input
                ref="restoreInput"
                type="file"
                accept=".zip"
                class="hidden"
                tabindex="-1"
                aria-hidden="true"
                @change="onRestoreFile"
              />
              <Button
                v-write-guard
                variant="outline"
                class="min-w-52 grow"
                size="lg"
                :disabled="!restorable"
                @click="pickRestoreFile"
              >
                {{ $t("tools.backups_set.restore_button") }}
              </Button>
            </template>
          </DetailAction>
        </div>
      </BaseCard>
      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiFileChart class="mr-2" />
            <span> {{ $t("tools.reports") }} </span>
            <template #description> {{ $t("tools.reports_sub") }} </template>
          </BaseSectionHeader>
        </template>
        <div class="divide-y border-t px-6 pb-3">
          <DetailAction :disabled="!collection" @action="getBillOfMaterials()">
            <template #title>{{ $t("tools.reports_set.bill_of_materials") }}</template>
            {{ $t("tools.reports_set.bill_of_materials_sub") }}
            <template #button> {{ $t("tools.reports_set.bill_of_materials_button") }} </template>
          </DetailAction>
        </div>
      </BaseCard>
      <BaseCard plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiAlert class="mr-2" />
            <span> {{ $t("tools.actions") }} </span>
            <template #description>
              <!-- eslint-disable-next-line vue/no-v-html -->
              <div v-html="DOMPurify.sanitize($t('tools.actions_sub'))" />
            </template>
          </BaseSectionHeader>
        </template>
        <div class="divide-y border-t px-6 pb-3">
          <DetailAction v-write-guard :disabled="!collection" @action="ensureAssetIDs">
            <template #title>{{ $t("tools.actions_set.ensure_ids") }}</template>
            {{ $t("tools.actions_set.ensure_ids_sub") }}
            <template #button> {{ $t("tools.actions_set.ensure_ids_button") }} </template>
          </DetailAction>
          <DetailAction v-write-guard :disabled="!collection" @action="ensureImportRefs">
            <template #title>{{ $t("tools.actions_set.ensure_import_refs") }}</template>
            {{ $t("tools.actions_set.ensure_import_refs_sub") }}
            <template #button> {{ $t("tools.actions_set.ensure_import_refs_button") }} </template>
          </DetailAction>
          <DetailAction v-write-guard :disabled="!collection" @action="resetItemDateTimes">
            <template #title> {{ $t("tools.actions_set.zero_datetimes") }} </template>
            <!-- eslint-disable-next-line vue/no-v-html -->
            <div v-html="DOMPurify.sanitize($t('tools.actions_set.zero_datetimes_sub'))" />
            <template #button> {{ $t("tools.actions_set.zero_datetimes_button") }} </template>
          </DetailAction>
          <DetailAction v-write-guard :disabled="!collection" @action="setPrimaryPhotos">
            <template #title> {{ $t("tools.actions_set.set_primary_photo") }} </template>
            <!-- eslint-disable-next-line vue/no-v-html -->
            <div v-html="DOMPurify.sanitize($t('tools.actions_set.set_primary_photo_sub'))" />
            <template #button> {{ $t("tools.actions_set.set_primary_photo_button") }} </template>
          </DetailAction>
          <DetailAction v-write-guard :disabled="!collection" @action="createMissingThumbnails">
            <template #title> {{ $t("tools.actions_set.create_missing_thumbnails") }} </template>
            <!-- eslint-disable-next-line vue/no-v-html -->
            <div v-html="DOMPurify.sanitize($t('tools.actions_set.create_missing_thumbnails_sub'))" />
            <template #button> {{ $t("tools.actions_set.create_missing_thumbnails_button") }} </template>
          </DetailAction>
          <DetailAction v-if="aiOwner && barcodeFieldOptions.length">
            <template #title>{{ $t("tools.actions_set.copy_barcodes") }}</template>
            {{ $t("tools.actions_set.copy_barcodes_sub") }}
            <Label class="mt-3 grid max-w-sm gap-1">
              {{ $t("tools.actions_set.copy_barcodes_field") }}
              <FormSelect v-model="barcodeField" data-testid="copy-barcodes-field" :options="barcodeFieldOptions" />
            </Label>
            <template #action>
              <Button
                v-write-guard
                variant="outline"
                class="min-w-52 grow"
                size="lg"
                :disabled="!collection || !barcodeField || copyingBarcodes"
                @click="copyBarcodes"
              >
                {{ $t("tools.actions_set.copy_barcodes_button") }}
              </Button>
            </template>
          </DetailAction>
          <!-- Until the status arrives, it is not known whether this is a demo that cannot be wiped,
               and until the collection arrives, there is nothing to name in the question. -->
          <DetailAction
            v-if="role !== 'member'"
            v-write-guard
            destructive
            :disabled="statusState === 'pending' || !collection"
            @action="wipeInventory"
          >
            <template #title> {{ $t("tools.actions_set.wipe_inventory") }} </template>
            <!-- eslint-disable-next-line vue/no-v-html -->
            <div v-html="DOMPurify.sanitize($t('tools.actions_set.wipe_inventory_sub'))" />
            <template #button> {{ $t("tools.actions_set.wipe_inventory_button") }} </template>
          </DetailAction>
        </div>
      </BaseCard>
      <!-- These two may come or go once the server has answered. Last, so that nothing above them moves while it is pressed. -->
      <BaseCard v-if="aiOwner" plain-title data-ai-entry>
        <template #title>
          <BaseSectionHeader>
            <MdiShieldCheckOutline class="mr-2" />
            <span>{{ t("ai.tools_title") }}</span>
            <template #description>{{ t("ai.tools_subtitle") }}</template>
          </BaseSectionHeader>
        </template>
        <div class="divide-y border-t px-6 pb-3">
          <DetailAction to="/collection/ai">
            <template #title>{{ t("ai.title") }}</template>
            {{ t("ai.summary") }}
            <template #button>{{ t("ai.open") }}<MdiArrowRight class="ml-2" /></template>
          </DetailAction>
          <DetailAction to="/collection/enrichment">
            <template #title>{{ t("enrich_settings.title") }}</template>
            {{ t("enrich_settings.summary") }}
            <template #button>{{ t("enrich_settings.open") }}<MdiArrowRight class="ml-2" /></template>
          </DetailAction>
        </div>
      </BaseCard>
      <BaseCard v-if="indexShown" plain-title>
        <template #title>
          <BaseSectionHeader>
            <MdiDatabase class="mr-2" />
            <span>{{ $t("search_index.title") }}</span>
            <template #description>{{ $t("search_index.subtitle") }}</template>
          </BaseSectionHeader>
        </template>
        <div class="divide-y border-t px-6 pb-3">
          <DetailAction to="/reports/search-index">
            <template #title>{{ $t("search_index.title") }}</template>
            {{ $t("search_index.description") }}
            <template #button>
              {{ $t("search_index.open") }}
              <MdiArrowRight class="ml-2" />
            </template>
          </DetailAction>
        </div>
      </BaseCard>
    </BaseContainer>
  </div>
</template>

<script setup lang="ts">
  import { collectionMembersKey } from "~/composables/use-collection-members";
  import DOMPurify from "dompurify";
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { useEntityTypeStore } from "~~/stores/entityTypes";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "@/components/ui/button";
  import { Label } from "@/components/ui/label";
  import FormSelect from "@/components/Form/Select.vue";
  import MdiFileChart from "~icons/mdi/file-chart";
  import MdiArrowRight from "~icons/mdi/arrow-right";
  import MdiDatabase from "~icons/mdi/database";
  import MdiShieldCheckOutline from "~icons/mdi/shield-check-outline";
  import MdiAlert from "~icons/mdi/alert";
  import MdiPackageVariant from "~icons/mdi/package-variant";
  import { ServerEvent, onServerEvent } from "@/composables/use-server-events";
  import type { ActionsAPI } from "@/lib/api/classes/actions";
  import type { SearchIndexProgress } from "@/lib/api/classes/stats";
  import type { CollectionExport } from "@/lib/api/classes/backups";
  import { createRefreshGate } from "@/lib/refresh-gate";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import AppImportDialog from "@/components/App/ImportDialog.vue";
  import BaseContainer from "@/components/Base/Container.vue";
  import BaseCard from "@/components/Base/Card.vue";
  import BaseSectionHeader from "@/components/Base/SectionHeader.vue";
  import DetailAction from "@/components/DetailAction.vue";

  const { t } = useI18n();
  const auth = useAuthContext();
  const roster = inject(collectionMembersKey);
  const aiOwner = computed(() => roster?.members.value.some(m => m.id === auth.user?.id && m.role === "owner"));
  // What somebody may not do is left out once that is known. Until then the server decides.
  const role = computed(() => roster?.role.value);
  const prefs = useViewPreferences();
  const { selectedCollection } = useCollections();
  /** The collection these tools work on. Undefined until it is known: a request without one would change the default one. */
  const collection = computed(() =>
    selectedCollection.value && selectedCollection.value.id === prefs.value.collectionId
      ? selectedCollection.value
      : undefined
  );

  definePageMeta({
    middleware: ["auth"],
  });
  usePageTitle(() => t("collection.tabs.tools"));

  const { openDialog, closeDialog } = useDialog();

  const session = auth.sessionVersion;
  const api = useUserApi();
  const confirm = useConfirm();
  const pubApi = usePublicApi();
  const { data: status, status: statusState } = useAsyncData(async () => {
    const { data, error } = await pubApi.status();
    return error ? null : data;
  });

  const getBillOfMaterials = () => {
    if (!collection.value) return;
    const url = api.reports.billOfMaterialsURL(collection.value.id);
    window.open(url, "_blank");
  };

  const getExportCSV = () => {
    if (!collection.value) return;
    const url = api.items.exportURL(collection.value.id);
    window.open(url, "_blank");
  };

  // What was asked, chosen or requested for a collection ends with it: when another one is on screen, somebody
  // else signs in, or the page is left.
  let scope = new AbortController();
  const collectionId = computed(() => collection.value?.id);
  onScopeDispose(() => scope.abort());

  /** Asks before something is done, and takes the question back when the answer is no longer of use. */
  async function agreed(question: Parameters<typeof confirm.open>[0], signal: AbortSignal) {
    const withdraw = () => confirm.cancel(false);
    signal.addEventListener("abort", withdraw);
    try {
      const { isCanceled } = await confirm.open(question);
      return !isCanceled && !signal.aborted;
    } finally {
      signal.removeEventListener("abort", withdraw);
    }
  }

  // Of the collection on screen, and empty while another one is asked for.
  const nuxt = useNuxtApp();
  const fieldNames = shallowRef<string[]>([]);
  const searchIndex = shallowRef<SearchIndexProgress>();
  async function loadAvailable(id: string, isCurrent: () => boolean) {
    const [fields, progress] = await nuxt.runWithContext(() => {
      const own = useUserApi(id);
      return Promise.all([
        own.items.fields.getAll().catch(() => undefined),
        own.stats.searchIndex(id).catch(() => undefined),
      ]);
    });
    if (!isCurrent()) return;
    if (fields && !fields.error && Array.isArray(fields.data)) fieldNames.value = fields.data;
    if (progress && !progress.error && !progress.fromCache) searchIndex.value = progress.data;
  }
  watch(
    collectionId,
    (id, _, onCleanup) => {
      fieldNames.value = [];
      searchIndex.value = undefined;
      let current = true;
      onCleanup(() => (current = false));
      if (id) void loadAvailable(id, () => current);
    },
    { immediate: true }
  );

  /** False only when it is known that nothing is indexed here, nor about to be. */
  const indexShown = computed(() => {
    const index = searchIndex.value;
    if (!index) return true;
    const building = index.build && !["complete", "cancelled"].includes(index.build.status);
    return index.text?.enabled || index.photos?.enabled || !!building;
  });

  // - Copy product barcodes out of a custom field
  const barcodeField = ref("");
  const barcodeFieldOptions = computed(() => fieldNames.value.map(name => ({ value: name, label: name })));
  watch(barcodeFieldOptions, options => {
    if (!options.some(o => o.value === barcodeField.value)) barcodeField.value = "";
  });
  const copyingBarcodes = ref(false);

  /** Asks, and then changes the collection that was on screen when the button was pressed, or nothing. */
  async function confirmAndRun(action: {
    title: string;
    message: string;
    tone?: "default" | "destructive";
    send: (actions: ActionsAPI) => ReturnType<ActionsAPI["ensureAssetIDs"]>;
    failed: string;
    done?: string;
    busy?: Ref<boolean>;
  }) {
    const id = collectionId.value;
    if (!id) return;
    const { signal } = scope;
    // It belongs to whoever pressed the button, and refuses to work for anybody else.
    const own = useUserApi(id);
    const question = { title: action.title, message: action.message, tone: action.tone ?? "default" };
    if (!(await agreed(question, signal))) return;

    if (action.busy) action.busy.value = true;
    try {
      const result = await action.send(own.actions).catch(() => null);
      if (session !== auth.sessionVersion || prefs.value.collectionId !== id) return;
      if (!result || result.error) {
        toast.error(t(action.failed));
        return;
      }
      toast.success(t(action.done ?? "tools.toast.asset_success", { results: result.data.completed }));
    } finally {
      if (action.busy) action.busy.value = false;
    }
  }

  const copyBarcodes = () => {
    const field = barcodeField.value;
    if (!field || copyingBarcodes.value) return;
    return confirmAndRun({
      title: t("tools.actions_set.copy_barcodes"),
      message: t("tools.actions_set.copy_barcodes_confirm", { field }),
      send: actions => actions.copyBarcodes(field),
      failed: "tools.toast.failed_copy_barcodes",
      done: "tools.toast.copy_barcodes_success",
      busy: copyingBarcodes,
    });
  };

  const ensureAssetIDs = () =>
    confirmAndRun({
      title: t("tools.actions_set.ensure_ids"),
      message: t("tools.actions_set.ensure_ids_confirm"),
      send: actions => actions.ensureAssetIDs(),
      failed: "tools.toast.failed_ensure_ids",
    });

  const createMissingThumbnails = () =>
    confirmAndRun({
      title: t("tools.actions_set.create_missing_thumbnails"),
      message: t("tools.actions_set.create_missing_thumbnails_confirm"),
      send: actions => actions.createMissingThumbnails(),
      failed: "tools.toast.failed_create_missing_thumbnails",
    });

  const ensureImportRefs = () =>
    confirmAndRun({
      title: t("tools.actions_set.ensure_import_refs"),
      message: t("tools.import_export_set.import_ref_confirm"),
      send: actions => actions.ensureImportRefs(),
      failed: "tools.toast.failed_ensure_import_refs",
    });

  const resetItemDateTimes = () =>
    confirmAndRun({
      title: t("tools.actions_set.zero_datetimes"),
      message: t("tools.actions_set.zero_datetimes_confirm"),
      tone: "destructive",
      send: actions => actions.resetItemDateTimes(),
      failed: "tools.toast.failed_zero_datetimes",
    });

  const setPrimaryPhotos = () =>
    confirmAndRun({
      title: t("tools.actions_set.set_primary_photo"),
      message: t("tools.actions_set.set_primary_photo_confirm"),
      send: actions => actions.setPrimaryPhotos(),
      failed: "tools.toast.failed_set_primary_photos",
    });

  // ---------------------------------------------------------------------------
  // Backup & Restore
  // ---------------------------------------------------------------------------

  const backups = ref<CollectionExport[]>([]);
  const restorable = computed(() => !!collection.value && statusState.value !== "pending" && !status.value?.demo);
  const restoreCurrency = ref("");
  const restoreInput = ref<HTMLInputElement | null>(null);

  const backupRefreshGate = createRefreshGate();
  const entityTypeStore = useEntityTypeStore();
  let restorePickerSignal: AbortSignal | undefined;

  async function refreshBackups(polling = false) {
    const id = collectionId.value;
    const { signal } = scope;
    if (!id) return;

    await backupRefreshGate.run(async isCurrent => {
      try {
        const { data, error } = await api.backups.list(id, signal);
        if (signal.aborted || !isCurrent()) return;
        if (error || !data) {
          toast.error(t("tools.toast.backup_load_failed"), { id: "backup-load-failed" });
          return;
        }

        const isRestored = (job: CollectionExport) => job.kind === "import" && job.status === "completed";
        const completed = new Set(backups.value.filter(isRestored).map(job => job.id));
        backups.value = data.items ?? [];
        if (backups.value.some(job => isRestored(job) && !completed.has(job.id))) {
          // Also refresh types when completion was discovered by polling rather
          // than the WebSocket event; the restored archive remaps IDs.
          void entityTypeStore.reloadAfterImport().catch(error => console.error("Entity types refresh failed", error));
          const group = await api.group.get(id, true, signal);
          if (group.data && !signal.aborted) setCurrency(group.data.currency);
        }
      } catch {
        if (!signal.aborted && isCurrent())
          toast.error(t("tools.toast.backup_load_failed"), { id: "backup-load-failed" });
      }
    }, polling);
  }

  // A missed event (or a reconnect) must not leave an active job stuck.
  let backupPoll: ReturnType<typeof setInterval> | undefined;
  onMounted(() => {
    backupPoll = setInterval(() => {
      if (backups.value.some(job => job.status === "running" || job.status === "pending")) void refreshBackups(true);
    }, 3000);
  });
  onScopeDispose(() => clearInterval(backupPoll));

  watch(
    [collectionId, () => auth.sessionVersion],
    () => {
      scope.abort();
      scope = new AbortController();
      backupRefreshGate.invalidate();
      backups.value = [];
      restoreCurrency.value = "";
      // `api` belongs to the session that opened this page.
      if (auth.sessionVersion === session) void refreshBackups();
    },
    { immediate: true, flush: "sync" }
  );
  onServerEvent(ServerEvent.ExportMutation, refreshBackups);
  onServerEvent(ServerEvent.ImportMutation, refreshBackups);

  function downloadUrl(id: string): string {
    return api.backups.downloadURL(id, collectionId.value);
  }

  function formatBytes(n: number): string {
    if (!n) return "0 B";
    const units = ["B", "KB", "MB", "GB"];
    let i = 0;
    let v = n;
    while (v >= 1024 && i < units.length - 1) {
      v /= 1024;
      i++;
    }
    return `${v.toFixed(v >= 10 || i === 0 ? 0 : 1)} ${units[i]}`;
  }

  function formatCreated(iso: string | Date): string {
    return fmtDate(iso, "human", "datetime");
  }

  async function startBackup() {
    const id = collectionId.value;
    const { signal } = scope;
    if (!id) return;

    try {
      const { error } = await api.backups.startExport(id, signal);
      if (signal.aborted) return;
      if (error) {
        toast.error(t("tools.toast.backup_start_failed"));
        return;
      }
      toast.success(t("tools.toast.backup_started"));
      await refreshBackups();
    } catch {
      if (!signal.aborted) toast.error(t("tools.toast.backup_start_failed"));
    }
  }

  async function deleteBackup(backup: string) {
    const id = collectionId.value;
    const { signal } = scope;
    if (!id) return;
    const question = {
      title: t("confirm.delete_backup"),
      message: t("tools.backups_set.delete_confirm"),
      tone: "destructive" as const,
    };
    if (!(await agreed(question, signal))) return;

    try {
      const { error } = await api.backups.delete(backup, id, signal);
      if (signal.aborted) return;
      if (error) {
        toast.error(t("tools.toast.backup_delete_failed"));
        return;
      }
      await refreshBackups();
    } catch {
      if (!signal.aborted) toast.error(t("tools.toast.backup_delete_failed"));
    }
  }

  function pickRestoreFile() {
    restorePickerSignal = scope.signal;
    restoreInput.value?.click();
  }

  async function onRestoreFile(e: Event) {
    const input = e.target as HTMLInputElement;
    const file = input.files?.[0];
    // Reset so the user can re-pick the same file later if needed.
    input.value = "";
    const id = collectionId.value;
    const signal = restorePickerSignal;
    restorePickerSignal = undefined;
    if (!file || !id || !signal || signal.aborted) return;

    const currency = restoreCurrency.value.trim().toUpperCase();
    if (currency) {
      const question = {
        title: t("tools.backups_set.restore"),
        message: t("garage.restore.confirm_currency", { currency }),
        tone: "default" as const,
      };
      if (!(await agreed(question, signal))) return;
    }

    try {
      const { error, status } = await api.backups.importZip(file, currency, id, signal);
      if (signal.aborted) return;
      if (error) {
        // 409 = empty-group precondition failed.
        if (status === 409) {
          toast.error(t("tools.toast.restore_requires_empty"));
        } else {
          toast.error(t("tools.toast.restore_failed"));
        }
        return;
      }
      toast.success(t("tools.toast.restore_started"));
    } catch {
      if (!signal.aborted) toast.error(t("tools.toast.restore_failed"));
      return;
    }
    await refreshBackups();
  }

  const wipeInventory = async () => {
    if (status.value?.demo) {
      await confirm.alert({
        title: t("confirm.demo_wipe_title"),
        message: t("tools.demo_mode_error.wipe_inventory"),
      });
      return;
    }

    const target = collection.value;
    if (!target) return;
    const wipeApi = useUserApi(target.id);
    const { signal } = scope;
    const withdraw = () => closeDialog(DialogID.WipeInventory);
    signal.addEventListener("abort", withdraw);
    openDialog(DialogID.WipeInventory, {
      params: { name: target.name },
      onClose: async result => {
        signal.removeEventListener("abort", withdraw);
        if (!result || signal.aborted) return;

        const apiResult = await wipeApi.actions.wipeInventory({
          wipeTags: result.wipeTags,
          wipeLocations: result.wipeLocations,
          wipeMaintenance: result.wipeMaintenance,
        });
        if (session !== auth.sessionVersion || prefs.value.collectionId !== target.id) return;

        if (apiResult.error) {
          toast.error(t("tools.toast.failed_wipe_inventory"));
          return;
        }

        toast.success(t("tools.toast.wipe_inventory_success", { results: apiResult.data.completed }));
      },
    });
  };
</script>
