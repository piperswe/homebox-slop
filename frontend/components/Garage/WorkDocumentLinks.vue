<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import type { GarageDocumentView, WorkDocumentView } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    groupId: string;
    itemId: string;
    owner: "issues" | "restoration-projects";
    ownerId: string;
    canWrite: boolean;
    links: WorkDocumentView[];
  }>();
  const emit = defineEmits<{ changed: [] }>();
  const api = useUserApi();
  const { run, busy, error } = useGarageRecordScope(() => props.groupId);
  const { tenant, session, readOnly } = useGarageContext();
  const show = ref(false);
  const search = ref("");
  const submittedSearch = ref("");
  let searchRequest = 0;
  let generation = 0;
  const unlinkKeys = new Map<string, string>();
  const cursor = ref<string>();
  const selected = ref("");
  const linkKey = ref("");
  const docs = shallowRef<GarageDocumentView[]>([]);
  const options = computed(() => docs.value.filter(doc => !props.links.some(link => link.documentId === doc.id)));

  watch(options, next => {
    if (!next.some(doc => doc.id === selected.value)) {
      selected.value = "";
      linkKey.value = "";
    }
  });
  watch(
    () => props.links,
    links => {
      for (const id of unlinkKeys.keys()) if (!links.some(link => link.id === id)) unlinkKeys.delete(id);
    }
  );
  watch(
    [tenant, session, readOnly, () => props.groupId, () => props.itemId, () => props.owner, () => props.ownerId],
    () => {
      generation++;
      show.value = false;
      docs.value = [];
      cursor.value = undefined;
      selected.value = "";
      linkKey.value = "";
      unlinkKeys.clear();
    },
    { flush: "sync" }
  );
  onScopeDispose(() => generation++);

  async function load(after?: string) {
    const ticket = ++searchRequest;
    const scope = generation;
    if (!after) {
      submittedSearch.value = search.value.trim();
      cursor.value = undefined;
    }
    const title = submittedSearch.value;
    const query = { ...(after ? { cursor: after } : {}), ...(title ? { search: title } : {}) };
    const result = await run(signal => api.garage.documents(props.groupId, props.itemId, query, signal));
    if (!result || scope !== generation || ticket !== searchRequest || result.itemId !== props.itemId) return;
    docs.value = [...(after ? docs.value : []), ...result.documents];
    cursor.value = result.nextCursor ?? undefined;
  }

  async function open() {
    show.value = true;
    await load();
  }

  function chooseDocument() {
    linkKey.value = crypto.randomUUID();
  }

  async function link() {
    if (!props.canWrite || busy.value || !linkKey.value || !options.value.some(doc => doc.id === selected.value))
      return;
    const scope = generation;
    const body = { requestKey: linkKey.value, documentId: selected.value };
    const result = await run(signal =>
      api.garage.linkWorkDocument(props.groupId, props.itemId, props.owner, props.ownerId, body, signal)
    );
    if (!result || scope !== generation) return;
    selected.value = "";
    linkKey.value = "";
    show.value = false;
    emit("changed");
  }

  async function unlink(id: string) {
    if (!props.canWrite || busy.value || !props.links.some(link => link.id === id)) return;
    const scope = generation;
    const requestKey = unlinkKeys.get(id) ?? crypto.randomUUID();
    unlinkKeys.set(id, requestKey);
    const body = { requestKey };
    const result = await run(signal =>
      api.garage.unlinkWorkDocument(props.groupId, props.itemId, props.owner, props.ownerId, id, body, signal)
    );
    if (result && scope === generation) emit("changed");
  }
</script>

<template>
  <div class="space-y-2">
    <div class="flex flex-wrap items-center gap-2">
      <h4 class="mr-auto font-semibold">{{ $t("garage.issues.documents") }}</h4>
      <Button v-if="canWrite && !show" type="button" size="sm" variant="outline" :disabled="busy" @click="open">
        {{ $t("garage.issues.link_document") }}
      </Button>
    </div>
    <p v-if="error" role="alert" class="text-sm">{{ error }}</p>
    <ul v-if="links.length" class="space-y-1">
      <li v-for="file in links" :key="file.id" class="flex flex-wrap items-center gap-2 text-sm">
        <a
          :href="api.garage.serviceEvidenceURL(groupId, file.originalItemId, file.attachmentId)"
          target="_blank"
          rel="noopener noreferrer"
          class="break-words underline"
          >{{ file.title }}</a
        >
        <Button v-if="canWrite" type="button" size="sm" variant="outline" :disabled="busy" @click="unlink(file.id)">
          {{ $t("garage.issues.unlink_document") }}
        </Button>
      </li>
    </ul>
    <div v-if="canWrite && show" class="space-y-2 rounded-md border p-2">
      <div class="flex flex-wrap items-end gap-2">
        <label class="grid flex-1 gap-1 text-sm">
          {{ $t("garage.issues.document_search") }}
          <Input v-model="search" maxlength="255" @keydown.enter.prevent="load()" />
        </label>
        <Button type="button" variant="outline" size="sm" :disabled="busy" @click="load()">{{
          $t("global.search")
        }}</Button>
      </div>
      <p v-if="busy" role="status">{{ $t("global.loading") }}</p>
      <p v-else-if="!options.length" class="text-sm text-muted-foreground">{{ $t("garage.issues.no_documents") }}</p>
      <label v-else class="grid gap-1 text-sm">
        {{ $t("garage.issues.document_label") }}
        <FormSelect
          v-model="selected"
          :options="[
            { value: '', label: $t('global.select') },
            ...options.map(option => ({ value: option.id, label: option.title })),
          ]"
          @change="chooseDocument()"
        />
      </label>
      <div class="flex flex-wrap gap-2">
        <Button variant="outline" type="button" :disabled="busy || !selected" @click="link">{{
          $t("garage.issues.link_document")
        }}</Button>
        <Button v-if="cursor" type="button" variant="outline" :disabled="busy" @click="load(cursor)">{{
          $t("garage.load_more")
        }}</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="show = false">{{
          $t("global.cancel")
        }}</Button>
      </div>
    </div>
  </div>
</template>
