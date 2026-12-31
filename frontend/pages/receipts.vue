<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { sha256 } from "@noble/hashes/sha2.js";
  import { bytesToHex } from "@noble/hashes/utils.js";
  import MdiUpload from "~icons/mdi/upload";
  import MdiChevronRight from "~icons/mdi/chevron-right";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import BaseContainer from "~/components/Base/Container.vue";
  import Detail from "~/components/Receipt/Detail.vue";
  import { isOwner, read } from "~/components/Enrich/shared";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { Badge } from "~/components/ui/badge";
  import { Card } from "~/components/ui/card";
  import type { ReceiptOut, PaginationResultReceiptOut } from "~/lib/api/types/data-contracts";

  definePageMeta({ middleware: ["auth"] });
  const { t } = useI18n();
  usePageTitle(() => t("receipts.title"));
  const { tenant, session, readOnly } = useGarageContext();
  const auth = useAuthContext();
  const app = useNuxtApp();
  const route = useRoute();
  const router = useRouter();
  const selected = computed(() => route.query.id);
  const fileInput = ref<HTMLInputElement>();
  const owner = ref(false);
  const assigned = ref<boolean>();
  const search = ref("");
  const page = ref(1);
  const result = ref<PaginationResultReceiptOut>();
  const detail = ref<ReceiptOut>();
  const pages = computed(() => (result.value ? Math.ceil(result.value.total / result.value.pageSize) : 0));
  const failed = ref(false);
  const busy = ref(false);
  const notice = ref("");
  const revision = ref(0);
  let scope: AbortController;
  function refresh() {
    revision.value++;
  }
  let activeLoad: Promise<void> | undefined;
  onPageRefresh(async () => {
    refresh();
    await nextTick();
    await activeLoad;
    if (failed.value) throw new Error("Receipt refresh failed");
  });

  watch(
    [tenant, session, () => auth.sessionVersion, selected],
    ([gid, user], previous, cleanup) => {
      scope = new AbortController();
      const current = scope;
      cleanup(() => current.abort());
      owner.value = false;
      assigned.value = undefined;
      busy.value = false;
      notice.value = "";
      if (previous[0] !== gid || previous[1] !== user || previous[2] !== auth.sessionVersion) {
        search.value = "";
        page.value = 1;
      }
      if (!gid || !user) return;
      void app
        .runWithContext(() => isOwner(useUserApi(gid), gid, auth.user?.id))
        .then(value => {
          if (!current.signal.aborted) owner.value = value;
        })
        .catch(() => {});
    },
    { immediate: true, flush: "sync" }
  );

  watch(search, () => {
    page.value = 1;
  });
  watch(
    [tenant, session, () => auth.sessionVersion, selected, page, search, revision],
    (values, previous, cleanup) => {
      const [gid, user, , id] = values;
      const controller = new AbortController();
      const { signal } = controller;
      let timer: ReturnType<typeof setTimeout>;
      cleanup(() => {
        controller.abort();
        clearTimeout(timer);
      });
      activeLoad = undefined;
      // Keep the current view during a refresh, never across collections or filters.
      if (previous.slice(0, -1).some((v, i) => v !== values[i])) {
        result.value = undefined;
        detail.value = undefined;
      }
      failed.value = false;
      if (!gid || !user) return;
      async function load(group: string) {
        try {
          if (id != null && (typeof id !== "string" || !/^[a-f\d]{8}(?:-[a-f\d]{4}){3}-[a-f\d]{12}$/i.test(id)))
            throw new Error();
          const api = await app.runWithContext(() => useUserApi(group).receipts);
          if (signal.aborted) return;
          const status = api
            .status(group, signal)
            .then(read)
            .catch(() => undefined);
          const item = id ? read(await api.get(group, id, signal)) : undefined;
          const list = id
            ? undefined
            : read(await api.list(group, { q: search.value.trim(), page: page.value, pageSize: 20 }, signal));
          const parser = await status;
          if (signal.aborted) return;
          assigned.value = parser?.parserAssigned;
          detail.value = item;
          result.value = list;
          if (list && page.value > Math.max(1, pages.value)) {
            page.value = Math.max(1, pages.value);
            return;
          }
          const pending = (item ? [item] : (list?.items ?? [])).some(row =>
            ["uploaded", "parsing"].includes(row.state)
          );
          if (pending) timer = setTimeout(() => void load(group), assigned.value ? 4000 : 30000);
        } catch {
          if (!signal.aborted) failed.value = true;
        }
      }
      if (search.value && !id && previous[5] !== search.value) timer = setTimeout(() => void load(gid), 250);
      else activeLoad = load(gid);
    },
    { immediate: true }
  );

  async function upload(event: Event) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = "";
    const group = tenant.value;
    if (!file || !group || busy.value || readOnly.value) return;
    const { signal } = scope;
    const api = useUserApi(group).receipts;
    busy.value = true;
    notice.value = "checking";
    try {
      if (!file.size || file.size > 25 * 1024 * 1024) throw new Error();
      const digest = bytesToHex(sha256(new Uint8Array(await file.arrayBuffer())));
      if (signal.aborted) return;
      const found = read(await api.contains(group, digest, signal));
      if (signal.aborted) return;
      const duplicate = found.contains || read(await api.upload(group, file, signal)).duplicate;
      if (signal.aborted) return;
      notice.value = duplicate ? "duplicate" : "saved";
      search.value = "";
      page.value = 1;
      refresh();
    } catch {
      if (!signal.aborted) notice.value = "upload_error";
    } finally {
      if (!signal.aborted) busy.value = false;
    }
  }

  async function action(kind: "download" | "delete" | "reparse") {
    const item = detail.value;
    const group = tenant.value;
    if (!item || !group || busy.value || (kind !== "download" && readOnly.value)) return;
    const { signal } = scope;
    const api = useUserApi(group).receipts;
    busy.value = true;
    notice.value = "";
    try {
      if (kind === "download") {
        const blob = read(await api.original(group, item.id, signal));
        if (!blob || signal.aborted) return;
        const link = document.createElement("a");
        link.href = URL.createObjectURL(blob);
        link.download = item.filename;
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 30000);
        return;
      }
      const reply = await api[kind](group, item.id, signal);
      if (signal.aborted) return;
      if (reply.status === 409) {
        const code = (reply.data as unknown as { code?: string })?.code;
        notice.value = code === "receipt_attached" || code === "receipt_unchecked" ? code : "locked";
        refresh();
        return;
      }
      read(reply);
      if (kind === "delete") {
        search.value = "";
        page.value = 1;
        await router.replace("/receipts");
      } else refresh();
    } catch {
      if (!signal.aborted) notice.value = "action_error";
    } finally {
      if (!signal.aborted) busy.value = false;
    }
  }
</script>

<template>
  <BaseContainer class="flex flex-col gap-4">
    <AppPageHeader v-if="selected == null" :title="t('receipts.title')" class="mb-0">
      <template #description>{{ t("receipts.description") }}</template>
      <template #actions>
        <input
          ref="fileInput"
          type="file"
          hidden
          accept=".pdf,.jpg,.jpeg,.png,.eml,application/pdf,image/jpeg,image/png,message/rfc822"
          @change="upload"
        />
        <Button :disabled="busy || readOnly || !tenant" @click="fileInput?.click()"
          ><MdiUpload aria-hidden="true" />{{ t("receipts.upload") }}</Button
        >
      </template>
    </AppPageHeader>
    <div v-if="assigned === false" class="flex flex-wrap gap-x-2 rounded-lg bg-muted px-4 py-3 text-sm">
      <span>{{ t("receipts.unassigned") }}</span>
      <NuxtLink v-if="owner" to="/collection/ai" class="underline underline-offset-4">{{
        t("receipts.settings")
      }}</NuxtLink>
    </div>
    <p v-if="notice" role="status" class="text-sm font-medium">{{ t("receipts." + notice) }}</p>
    <div v-if="selected == null" class="flex flex-wrap items-center justify-between gap-2">
      <Input
        v-model="search"
        type="search"
        class="max-w-md"
        :aria-label="t('receipts.search')"
        :placeholder="t('receipts.search')"
      />
      <p class="text-sm text-muted-foreground">{{ t("receipts.formats") }}</p>
    </div>
    <div v-if="failed" role="alert" class="space-x-2">
      {{ t("receipts.load_error") }}
      <Button variant="outline" @click="refresh">{{ t("components.overview.retry") }}</Button>
      <NuxtLink v-if="selected != null" to="/receipts" class="underline">{{ t("receipts.title") }}</NuxtLink>
    </div>
    <Detail
      v-else-if="detail"
      :key="detail.id"
      :receipt="detail"
      :owner="owner"
      :busy="busy"
      :read-only="readOnly"
      @action="action"
    />
    <template v-else-if="result">
      <Card v-if="!result.items.length" class="border py-12 text-center text-muted-foreground">{{
        t(search ? "receipts.no_results" : "receipts.empty")
      }}</Card>
      <Card v-else class="divide-y border">
        <NuxtLink
          v-for="row in result.items"
          :key="row.id"
          :to="{ path: '/receipts', query: { id: row.id } }"
          class="flex items-center gap-3 p-4 hover:bg-muted/50 focus-visible:ring-2"
        >
          <div class="grid min-w-0 flex-1 items-center gap-2 [overflow-wrap:anywhere] sm:grid-cols-[2fr_1fr_1fr_auto]">
            <div>
              <p class="font-semibold">{{ row.merchant || row.filename }}</p>
              <p class="text-sm text-muted-foreground">{{ row.merchant ? row.filename : fmtDate(row.createdAt) }}</p>
            </div>
            <div v-if="row.state === 'parsed'" class="text-sm">
              {{ t("receipts.kinds." + row.kind) }}
              <p class="text-muted-foreground">{{ fmtDate(row.orderDate) }}</p>
            </div>
            <div v-if="row.state === 'parsed'" class="font-medium tabular-nums">
              {{ fmtMoney(row.total, row.currency) }}
              <p class="text-sm font-normal text-muted-foreground">
                {{ t("receipts.claimed", { count: row.claimedLines }) }}
              </p>
            </div>
            <Badge class="w-fit sm:col-start-4" variant="secondary">{{ t("receipts.state." + row.state) }}</Badge>
          </div>
          <MdiChevronRight aria-hidden="true" class="shrink-0 text-muted-foreground" />
        </NuxtLink>
      </Card>
      <div v-if="pages > 1" class="flex items-center justify-center gap-3 text-sm">
        <Button variant="outline" :disabled="page === 1" @click="page--">{{ t("receipts.previous") }}</Button>
        {{ t("receipts.page", { page, pages }) }}
        <Button variant="outline" :disabled="page >= pages" @click="page++">{{ t("receipts.next") }}</Button>
      </div>
    </template>
    <p v-else role="status">{{ t("global.loading") }}</p>
  </BaseContainer>
</template>
