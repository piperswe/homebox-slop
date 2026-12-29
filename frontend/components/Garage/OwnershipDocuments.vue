<script setup lang="ts">
  import FileUses from "~/components/Detail/FileUses.vue";
  import { useI18n } from "vue-i18n";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  import ItemSelector from "~/components/Item/Selector.vue";
  import DateTime from "~/components/global/DateTime.vue";
  import { FINISHED_SERVICE_HISTORY_CURSOR } from "~/lib/garage-service";
  import type {
    GarageDocumentTarget,
    GarageDocumentUpdate,
    GarageDocumentView,
    GarageOwnershipSnapshot,
    ItemAttachment,
    ServiceHistoryPage,
  } from "~~/lib/api/types/data-contracts";

  const props = defineProps<{
    tenant: string;
    itemId: string;
    ownership: GarageOwnershipSnapshot;
    showUses?: boolean;
  }>();
  const emit = defineEmits<{ changed: [] }>();
  const api = useUserApi();
  const { t } = useI18n();
  const confirm = useConfirm();
  const { tenant: activeTenant, session, readOnly } = useGarageContext();
  const categories = [
    "title",
    "purchase_agreement",
    "build_sheet",
    "window_sticker",
    "registration",
    "inspection",
    "emissions",
    "service_contract",
    "recall",
    "invoice",
    "manual",
    "photo",
    "other",
  ];
  const rows = shallowRef<GarageDocumentView[]>([]);
  const cursor = ref<string>();
  const category = ref("");
  const search = ref("");
  const loading = ref(false);
  const listFailed = ref(false);
  const attachmentFailed = ref(false);
  const error = ref("");
  const pending = ref(false);
  const draft = ref<GarageDocumentUpdate>();
  const documentId = ref<string>();
  const originalItem = ref<{ id: string; name: string } | null>(null);
  const attachments = shallowRef<ItemAttachment[]>([]);
  const attachmentOwner = computed(() =>
    draft.value && !documentId.value ? (originalItem.value?.id ?? props.itemId) : undefined
  );
  const linker = ref<string>();
  const linkedTitle = ref("");
  const linkForm = ref<HTMLFormElement>();
  const target = ref("");
  const preview = ref<string>();
  const eventTargets = shallowRef<{ label: string; target: GarageDocumentTarget }[]>([]);
  const eventPage = shallowRef<Pick<ServiceHistoryPage, "nextVisit" | "nextHistorical">>();
  const eventLoading = ref(false);
  const eventFailed = ref(false);
  const moreEvents = computed(() => !!(eventPage.value?.nextVisit || eventPage.value?.nextHistorical));
  const itemSearch = useItemSearch(api, { immediate: false });
  let page: AbortController | undefined;
  let attachmentRequest: AbortController | undefined;
  const filter = computed(() => JSON.stringify([category.value, search.value]));
  let pendingPage: { filter: string; controller: AbortController; result: Promise<boolean | undefined> } | undefined;
  let eventRequest: AbortController | undefined;
  let current = true;

  const choices = computed(() => [
    ...props.ownership.warranties.map(row => ({
      label: row.name,
      target: { kind: "coverage", id: row.id, expectedRevision: row.revision },
    })),
    ...props.ownership.terms.map(row => ({
      label: `${t(`garage.ownership.categories.${row.kind}`)} · ${row.effectiveOn}`,
      target: { kind: "renewal", id: row.id, expectedRevision: row.revision },
    })),
    ...props.ownership.provenance.map(row => ({
      label: row.subject,
      target: { kind: "provenance", id: row.id, expectedRevision: row.revision },
    })),
    ...(props.ownership.modelEvidenceTargets ?? []).map(row => ({
      label: `${row.make} ${row.model} · ${row.observedOn}`,
      target: { kind: "component_observation", id: row.id, expectedRevision: row.revision },
    })),
    ...eventTargets.value,
  ]);

  function previewURL(row: GarageDocumentView, thumbnail = false) {
    return api.garage.serviceEvidenceURL(
      props.tenant,
      row.originalItemId,
      thumbnail && row.thumbnailId ? row.thumbnailId : row.attachmentId
    );
  }

  function load(append = false) {
    const key = filter.value;
    if (!append) preview.value = undefined;
    if (!append && pendingPage?.controller === page && pendingPage?.filter === key) return pendingPage.result;
    const result = fetchPage(append, key);
    const controller = page;
    if (!append && controller) {
      pendingPage = { filter: key, controller, result };
      void result.finally(() => {
        if (pendingPage?.result === result) pendingPage = undefined;
      });
    }
    return result;
  }

  async function fetchPage(append: boolean, key: string) {
    const group = props.tenant;
    const item = props.itemId;
    const user = session.value;
    if (!current || !user || group !== activeTenant.value || readOnly.value) return;
    page?.abort();
    const ctl = new AbortController();
    page = ctl;
    loading.value = true;
    listFailed.value = false;
    const isCurrent = () =>
      current &&
      ctl === page &&
      !ctl.signal.aborted &&
      key === filter.value &&
      group === activeTenant.value &&
      group === props.tenant &&
      item === props.itemId &&
      user === session.value &&
      !readOnly.value;
    try {
      const res = await garageRequest(
        api.garage.documents(
          group,
          item,
          {
            ...(category.value ? { category: category.value } : {}),
            ...(search.value ? { search: search.value } : {}),
            ...(append && cursor.value ? { cursor: cursor.value } : {}),
          },
          ctl.signal
        ),
        ctl.signal
      );
      if (!res || !isCurrent()) return;
      if (res.error || res.data.groupId !== group || res.data.itemId !== item) {
        listFailed.value = true;
        return false;
      }
      rows.value = append ? [...rows.value, ...res.data.documents] : res.data.documents;
      cursor.value = res.data.nextCursor ?? undefined;
      return true;
    } catch {
      if (isCurrent()) {
        listFailed.value = true;
        return false;
      }
    } finally {
      if (isCurrent()) loading.value = false;
    }
  }

  async function loadAttachments(id = attachmentOwner.value) {
    attachmentRequest?.abort();
    attachments.value = [];
    attachmentFailed.value = false;
    const editing = draft.value;
    const group = props.tenant;
    const user = session.value;
    if (!id || !editing || !current || !user || group !== activeTenant.value || readOnly.value) return;
    const ctl = new AbortController();
    attachmentRequest = ctl;
    const isCurrent = () =>
      current &&
      ctl === attachmentRequest &&
      !ctl.signal.aborted &&
      group === props.tenant &&
      group === activeTenant.value &&
      user === session.value &&
      !readOnly.value &&
      draft.value === editing &&
      attachmentOwner.value === id;
    try {
      const res = await api.items.garageInventory(id, group, ctl.signal);
      if (!isCurrent()) return;
      if (res.error || res.data.id !== id) attachmentFailed.value = true;
      else attachments.value = (res.data.attachments ?? []).filter(row => row.type !== "thumbnail");
    } catch {
      if (isCurrent()) attachmentFailed.value = true;
    }
  }

  function begin(row?: GarageDocumentView) {
    if (pending.value || draft.value) return;
    error.value = "";
    closeLinks();
    originalItem.value = null;
    documentId.value = row?.id;
    draft.value = {
      attachmentId: row?.attachmentId ?? "",
      title: row?.title ?? "",
      category: row?.category ?? "other",
      documentOn: row?.documentOn ?? "",
      notes: row?.notes ?? "",
      expectedRevision: row?.revision ?? 0,
      requestKey: crypto.randomUUID(),
    };
  }

  watch(
    [attachmentOwner, draft],
    ([id, form], [previousId, previousForm]) => {
      if (id && form && previousId !== id && previousForm === form) form.attachmentId = "";
      void loadAttachments(id);
    },
    { flush: "sync" }
  );

  async function change(run: () => Promise<{ error: boolean }>, afterSave?: () => void) {
    if (!props.ownership.canWrite || pending.value) return;
    error.value = "";
    pending.value = true;
    try {
      const res = await run();
      if (!current) return;
      if (res.error) {
        error.value = t("garage.ownership.write_failed");
        return;
      }
      page?.abort();
      pendingPage = undefined;
      loading.value = false;
      afterSave?.();
      emit("changed");
    } catch {
      if (current) error.value = t("garage.ownership.write_failed");
    } finally {
      pending.value = false;
    }
  }

  function save() {
    if (!draft.value) return;
    const input = { ...draft.value };
    const editing = draft.value;
    const id = documentId.value;
    void change(
      () => api.garage.saveOwnership(props.tenant, props.itemId, "documents", id, input),
      () => {
        if (draft.value === editing) draft.value = undefined;
      }
    );
  }

  async function remove(row: GarageDocumentView) {
    const answer = await confirm.open({
      title: t("garage.ownership.remove_document"),
      message: t("garage.ownership.confirm_remove_document"),
      tone: "destructive",
    });
    if (answer.isCanceled || !current) return;
    void change(
      () =>
        api.garage.removeDocument(props.tenant, props.itemId, row.id, {
          expectedRevision: row.revision,
          requestKey: crypto.randomUUID(),
        }),
      () => {
        if (documentId.value === row.id) draft.value = undefined;
        if (linker.value === row.id) closeLinks();
      }
    );
  }

  function targetKey(kind: string, id: string) {
    return `${kind}:${id}`;
  }

  function closeLinks() {
    eventRequest?.abort();
    eventRequest = undefined;
    linker.value = undefined;
    linkedTitle.value = "";
    target.value = "";
    eventLoading.value = false;
    eventFailed.value = false;
  }

  async function openLinks(row: GarageDocumentView) {
    if (pending.value || draft.value) return;
    closeLinks();
    error.value = "";
    linker.value = row.id;
    linkedTitle.value = row.title;
    eventTargets.value = [];
    eventPage.value = undefined;
    void loadEventTargets();
    await nextTick();
    linkForm.value?.focus();
  }

  async function loadEventTargets() {
    const id = linker.value;
    const group = props.tenant;
    const item = props.itemId;
    const user = session.value;
    const prior = eventPage.value;
    if (
      !id ||
      !user ||
      group !== activeTenant.value ||
      readOnly.value ||
      !props.ownership.canWrite ||
      eventRequest ||
      (prior && !moreEvents.value)
    )
      return;

    const ctl = new AbortController();
    eventRequest = ctl;
    const stillEditing = () =>
      eventRequest === ctl &&
      !ctl.signal.aborted &&
      linker.value === id &&
      props.tenant === group &&
      activeTenant.value === group &&
      props.itemId === item &&
      session.value === user &&
      !readOnly.value &&
      props.ownership.canWrite;
    // Each click reads one page from each stream that still has rows.
    const params = prior
      ? {
          cursor: prior.nextVisit || FINISHED_SERVICE_HISTORY_CURSOR,
          historicalCursor: prior.nextHistorical || FINISHED_SERVICE_HISTORY_CURSOR,
        }
      : {};
    eventLoading.value = true;
    eventFailed.value = false;

    try {
      const result = await garageRequest(api.garage.serviceHistory(group, item, params, ctl.signal), ctl.signal);
      if (!result || !stillEditing()) return;
      if (result.error || result.data.groupId !== group || result.data.itemId !== item) {
        eventFailed.value = true;
        return;
      }
      const page = result.data;
      const visits = !prior || !!prior.nextVisit;
      const historical = !prior || !!prior.nextHistorical;
      const append = [
        ...(visits
          ? page.visits.map(row => ({
              label: row.title,
              target: { kind: "visit", id: row.id, expectedRevision: row.revision },
            }))
          : []),
        ...(historical
          ? page.historical.map(row => ({
              label: row.title,
              target: { kind: "historical_event", id: row.id, expectedRevision: row.revision },
            }))
          : []),
      ];
      const byKey = new Map(eventTargets.value.map(row => [targetKey(row.target.kind, row.target.id), row]));
      for (const row of append) {
        const key = targetKey(row.target.kind, row.target.id);
        if (!byKey.has(key)) byKey.set(key, row);
      }
      eventTargets.value = [...byKey.values()];
      eventPage.value = {
        nextVisit: visits && page.nextVisit !== prior?.nextVisit ? page.nextVisit : null,
        nextHistorical: historical && page.nextHistorical !== prior?.nextHistorical ? page.nextHistorical : null,
      };
    } catch {
      if (stillEditing()) eventFailed.value = true;
    } finally {
      if (eventRequest === ctl) {
        eventRequest = undefined;
        eventLoading.value = false;
      }
    }
  }

  function saveLink() {
    const id = linker.value;
    const choice = choices.value.find(row => targetKey(row.target.kind, row.target.id) === target.value);
    if (!choice || !id) return;
    void change(
      () =>
        api.garage.linkDocument(props.tenant, props.itemId, id, {
          target: choice.target,
          requestKey: crypto.randomUUID(),
        }),
      () => {
        if (linker.value === id) closeLinks();
      }
    );
  }

  function unlink(id: string, linkId: string) {
    void change(() =>
      api.garage.unlinkDocument(props.tenant, props.itemId, id, { linkId, requestKey: crypto.randomUUID() })
    );
  }

  watch(
    [activeTenant, session, readOnly, () => props.tenant, () => props.itemId, () => props.ownership.canWrite],
    () => {
      closeLinks();
      eventTargets.value = [];
      eventPage.value = undefined;
    },
    { flush: "sync" }
  );
  watch(
    filter,
    () => {
      page?.abort();
      cursor.value = undefined;
      rows.value = [];
      preview.value = undefined;
      listFailed.value = false;
      loading.value = false;
    },
    { flush: "sync" }
  );
  watch(category, () => load());
  watchDebounced(search, () => load(), { debounce: 250 });
  onMounted(() => load());
  onBeforeUnmount(() => {
    current = false;
    page?.abort();
    attachmentRequest?.abort();
    closeLinks();
  });
  defineExpose({ refresh: () => load() });
</script>

<template>
  <div class="space-y-3">
    <div class="flex flex-wrap items-end gap-2">
      <label class="grid gap-1 text-sm">
        {{ $t("garage.ownership.category") }}
        <select v-model="category" class="rounded-md border bg-background p-2">
          <option value="">{{ $t("garage.ownership.all_categories") }}</option>
          <option v-for="value in categories" :key="value" :value="value">
            {{ $t(`garage.ownership.categories.${value}`) }}
          </option>
        </select>
      </label>
      <label class="grid gap-1 text-sm">
        {{ $t("garage.ownership.search_document") }}
        <Input v-model="search" type="search" maxlength="255" />
      </label>
      <Button v-if="ownership.canWrite" type="button" @click="begin()">{{
        $t("garage.ownership.add_document")
      }}</Button>
    </div>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <p v-if="listFailed" role="alert" class="text-sm text-destructive">
      {{ $t("garage.ownership.load_failed") }}
      <Button type="button" variant="ghost" size="sm" @click="load()">{{ $t("components.overview.retry") }}</Button>
    </p>
    <p v-if="loading" role="status">{{ $t("global.loading") }}</p>
    <form v-if="draft" class="grid gap-3 rounded-md border p-3" @submit.prevent="save">
      <fieldset class="grid gap-3 md:grid-cols-2" :disabled="pending || !ownership.canWrite">
        <template v-if="!documentId">
          <p v-if="attachmentFailed" class="text-sm text-destructive md:col-span-2" role="alert">
            {{ $t("garage.ownership.load_failed") }}
            <Button type="button" variant="ghost" size="sm" @click="loadAttachments()">{{
              $t("components.overview.retry")
            }}</Button>
          </p>
          <ItemSelector
            v-model="originalItem"
            v-model:search="itemSearch.query.value"
            :label="$t('garage.ownership.attachment_owner')"
            :items="itemSearch.results.value"
            item-text="name"
            :is-loading="itemSearch.isLoading.value"
            :search-outcome="itemSearch.searchOutcome.value"
            :trigger-search="itemSearch.triggerSearch"
          />
          <label class="grid gap-1 text-sm">
            {{ $t("garage.ownership.attachment") }}
            <select
              v-model="draft.attachmentId"
              required
              class="min-w-0 rounded-md border bg-background p-2"
              @change="draft.title ||= attachments.find(row => row.id === draft?.attachmentId)?.title ?? ''"
            >
              <option value="" disabled>{{ $t("garage.ownership.attachment") }}</option>
              <option v-for="row in attachments" :key="row.id" :value="row.id">{{ row.title }}</option>
            </select>
          </label>
        </template>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.document_title") }}<Input v-model="draft.title" maxlength="255" required
        /></label>
        <label class="grid gap-1 text-sm">
          {{ $t("garage.ownership.category") }}
          <select v-model="draft.category" class="rounded-md border bg-background p-2">
            <option v-for="value in categories" :key="value" :value="value">
              {{ $t(`garage.ownership.categories.${value}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ $t("garage.ownership.document_date") }}<Input v-model="draft.documentOn" type="date"
        /></label>
        <label class="grid gap-1 text-sm md:col-span-2">
          {{ $t("garage.ownership.notes") }}
          <textarea v-model="draft.notes" maxlength="2500" class="rounded-md border bg-background p-2" />
        </label>
      </fieldset>
      <div class="flex gap-2">
        <Button type="submit" :disabled="pending || !ownership.canWrite">{{ $t("global.save") }}</Button>
        <Button
          type="button"
          variant="outline"
          :disabled="pending"
          @click="
            draft = undefined;
            error = '';
          "
          >{{ $t("global.cancel") }}</Button
        >
      </div>
    </form>
    <form
      v-if="linker"
      ref="linkForm"
      :aria-label="$t('garage.ownership.link_document')"
      tabindex="-1"
      class="grid gap-2 rounded-md border p-3"
      @submit.prevent="saveLink"
    >
      <p class="break-words text-sm font-medium">
        {{
          $t("garage.ownership.link_document_title", {
            title: rows.find(row => row.id === linker)?.title ?? linkedTitle,
          })
        }}
      </p>
      <p v-if="!choices.length && !eventLoading && !eventFailed" class="text-sm">
        {{ $t("garage.ownership.no_link_targets") }}
      </p>
      <label v-if="choices.length" class="grid gap-1 text-sm">
        {{ $t("garage.ownership.link_target") }}
        <select v-model="target" required class="rounded-md border bg-background p-2">
          <option value="" disabled>{{ $t("garage.ownership.link_target") }}</option>
          <option
            v-for="option in choices"
            :key="targetKey(option.target.kind, option.target.id)"
            :value="targetKey(option.target.kind, option.target.id)"
          >
            {{ option.label }}
          </option>
        </select>
      </label>
      <p v-if="eventLoading" role="status" class="text-sm">{{ $t("global.loading") }}</p>
      <p v-if="eventFailed" role="alert" class="text-sm text-destructive">
        {{ $t("garage.ownership.load_service_targets_failed") }}
      </p>
      <Button
        v-if="moreEvents || eventFailed"
        type="button"
        variant="outline"
        size="sm"
        class="justify-self-start"
        :disabled="eventLoading || pending"
        @click="loadEventTargets"
      >
        {{ $t(eventFailed ? "components.overview.retry" : "garage.ownership.load_older_service_targets") }}
      </Button>
      <div class="flex gap-2">
        <Button type="submit" :disabled="!target || pending">{{ $t("global.save") }}</Button>
        <Button type="button" variant="outline" @click="closeLinks">{{ $t("global.cancel") }}</Button>
      </div>
    </form>
    <p v-if="!rows.length && !loading && !listFailed" class="text-sm text-muted-foreground">
      {{ $t("garage.ownership.no_documents") }}
    </p>
    <article v-for="row in rows" :key="row.id" class="space-y-2 rounded-md border p-3">
      <h3 class="break-words font-medium">{{ row.title }}</h3>
      <p class="text-sm text-muted-foreground">
        {{ $t(`garage.ownership.categories.${row.category}`) }}
        <DateTime v-if="row.documentOn" :date="row.documentOn" format="human" datetime-type="date" />
      </p>
      <p v-if="row.notes" class="whitespace-pre-wrap break-words text-sm">{{ row.notes }}</p>
      <img
        v-if="preview === row.id && (row.thumbnailId || row.mimeType.startsWith('image/'))"
        :src="previewURL(row, true)"
        :alt="row.title"
        class="max-h-72 rounded-md object-contain"
      />
      <FileUses v-if="showUses" :owner="row.originalItemId" :file="row.attachmentId" />
      <ul v-if="row.links.length" class="space-y-1 text-sm">
        <li v-for="link in row.links" :key="link.id" class="flex flex-wrap items-center gap-2">
          {{ $t(`garage.ownership.link_kinds.${link.kind}`) }}
          {{
            link.label ||
            choices.find(option => option.target.id === link.targetId && option.target.kind === link.kind)?.label
          }}
          <Button
            v-if="
              ownership.canWrite && ['coverage', 'renewal', 'provenance', 'component_observation'].includes(link.kind)
            "
            type="button"
            variant="ghost"
            size="sm"
            :disabled="pending"
            @click="unlink(row.id, link.id)"
          >
            {{ $t("garage.ownership.unlink_document") }}
          </Button>
        </li>
      </ul>
      <div class="flex flex-wrap gap-2">
        <Button
          v-if="!row.external && (row.thumbnailId || row.mimeType.startsWith('image/'))"
          type="button"
          size="sm"
          variant="outline"
          @click="preview = preview === row.id ? undefined : row.id"
          >{{ $t("garage.ownership.preview") }}</Button
        >
        <Button as-child variant="outline" size="sm">
          <a :href="previewURL(row)" target="_blank" rel="noopener noreferrer">{{
            $t("garage.ownership.open_original")
          }}</a>
        </Button>
        <template v-if="ownership.canWrite">
          <Button type="button" variant="outline" size="sm" @click="begin(row)">{{ $t("global.edit") }}</Button>
          <Button type="button" variant="outline" size="sm" :disabled="pending || !!draft" @click="openLinks(row)">{{
            $t("garage.ownership.link_document")
          }}</Button>
          <Button type="button" variant="ghost" size="sm" :disabled="pending" @click="remove(row)">{{
            $t("garage.ownership.remove_document")
          }}</Button>
        </template>
      </div>
    </article>
    <Button v-if="cursor" type="button" variant="outline" :disabled="loading" @click="load(true)">{{
      $t("garage.ownership.more")
    }}</Button>
  </div>
</template>
