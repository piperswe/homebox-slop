<script setup lang="ts">
  import { Button } from "~/components/ui/button";
  import type { DetailReference } from "~/lib/api/types/data-contracts";
  import { itemPath, type ItemTab } from "~/lib/item-detail";
  const props = defineProps<{ owner: string; file: string }>();
  const { items } = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const open = ref(false);
  const rows = shallowRef<DetailReference[]>([]);
  const next = ref("");
  const failed = ref(false);
  const busy = ref(false);
  let active: AbortController | undefined;
  function clear() {
    active?.abort();
    rows.value = [];
    next.value = "";
    failed.value = false;
    busy.value = false;
  }
  async function load(cursor = "") {
    clearRequest();
    const group = tenant.value;
    if (!group || readOnly.value || !open.value) return;
    const ctl = new AbortController();
    active = ctl;
    busy.value = true;
    try {
      const result = await items.fileUses(props.owner, props.file, group, cursor, ctl.signal);
      if (ctl.signal.aborted) return;
      if (
        result.error ||
        result.data.ownerId !== props.owner ||
        result.data.attachmentId !== props.file ||
        result.data.groupId !== group
      )
        throw new Error();
      rows.value = [...(cursor ? rows.value : []), ...result.data.uses];
      next.value = result.data.nextCursor || "";
    } catch {
      if (!ctl.signal.aborted) {
        clear();
        failed.value = true;
      }
    } finally {
      if (!ctl.signal.aborted) busy.value = false;
    }
  }
  function clearRequest() {
    active?.abort();
    failed.value = false;
  }
  watch(
    [tenant, session, readOnly, () => props.owner, () => props.file],
    () => {
      open.value = false;
      clear();
    },
    { flush: "sync" }
  );
  watch(open, value => (value ? load() : clear()));
  onPageRefresh(() => load());
  onScopeDispose(() => active?.abort());
  function destination(row: DetailReference) {
    const tabs: Record<string, ItemTab> = {
      issue: "issues",
      observation: "issues",
      project: "issues",
      task: "issues",
      inspection: "issues",
      document: "files",
      cable: "specifications",
      draft: "more",
      capture: "more",
      historical: "service",
      invoice: "service",
      visit: "service",
    };
    const tab = tabs[row.kind] ?? "ownership";
    return itemPath(
      "",
      row.itemId,
      { tab, section: tab === "more" ? "imports" : tab === "specifications" ? "evidence" : undefined },
      row.kind === "visit" ? { kind: "visit", id: row.recordId } : undefined
    );
  }
</script>
<template>
  <div v-if="!readOnly" class="w-full text-sm">
    <Button size="sm" variant="link" type="button" class="px-0" :aria-expanded="open" @click="open = !open">{{
      $t("detail_tabs.uses.title")
    }}</Button>
    <div v-if="open" class="space-y-2 rounded-md border p-3">
      <NuxtLink :to="itemPath('', owner)" class="underline">{{ $t("detail_tabs.uses.owner") }}</NuxtLink>
      <ul class="flex flex-wrap gap-2">
        <li v-for="row in rows" :key="row.kind + row.id">
          <NuxtLink :to="destination(row)" class="inline-flex min-h-10 items-center rounded-md border px-3">{{
            $t("detail_tabs.uses." + row.kind)
          }}</NuxtLink>
        </li>
      </ul>
      <p v-if="busy" role="status">{{ $t("global.loading") }}</p>
      <div v-else-if="failed" role="alert">
        {{ $t("detail_tabs.uses.failed") }}
        <Button variant="outline" type="button" @click="load()">{{ $t("global.retry") }}</Button>
      </div>
      <p v-else-if="!rows.length">{{ $t("detail_tabs.uses.empty") }}</p>
      <Button v-if="next && !busy" type="button" variant="outline" @click="load(next)">{{
        $t("garage.load_more")
      }}</Button>
    </div>
  </div>
</template>
