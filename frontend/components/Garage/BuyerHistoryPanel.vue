<script setup lang="ts">
  import { withReason } from "~/lib/request-error";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import type { GarageBuyerHistory, GarageBuyerHistorySelection } from "~/lib/api/types/data-contracts";
  import { isExternalURLAttachment } from "~/lib/attachments/media";
  import { downloadBlob } from "~/lib/share";

  const props = defineProps<{ itemId: string; groupId: string }>();
  const { t } = useI18n();
  const api = useUserApi();
  const { tenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const groupId = props.groupId;
  const itemId = props.itemId;
  const scopeMatches = () => owner === session.value && groupId === tenant.value && !readOnly.value;
  const fields = [
    "identity",
    "identifiers",
    "reading",
    "build",
    "provenance",
    "retainedParts",
    "provider",
    "titles",
    "privateNotes",
  ] as const;
  const form = reactive<GarageBuyerHistorySelection>({
    from: "",
    to: "",
    identity: false,
    identifiers: false,
    reading: false,
    build: false,
    provenance: false,
    retainedParts: false,
    provider: false,
    titles: false,
    privateNotes: false,
    attachmentIds: [],
  });
  const preview = ref<GarageBuyerHistory>();
  const files = ref<{ id: string; title: string; itemId: string }[]>([]);
  const showFiles = ref(false);
  const busy = ref(false);
  const error = ref(false);
  const refusal = shallowRef<unknown>();
  let request: AbortController | undefined;
  const filesRequest = new AbortController();

  watch(
    form,
    () => {
      request?.abort();
      preview.value = undefined;
      busy.value = false;
      error.value = false;
      refusal.value = undefined;
    },
    { flush: "sync" }
  );
  onBeforeUnmount(() => {
    request?.abort();
    filesRequest.abort();
  });

  async function loadFiles() {
    showFiles.value = true;
    const result = await api.items.garageInventory(itemId, groupId);
    if (!scopeMatches() || filesRequest.signal.aborted) return;
    error.value = result.error;
    const available = new Map<string, (typeof files.value)[number]>();
    if (!result.error) {
      for (const file of result.data.attachments ?? []) {
        if (file.type !== "thumbnail" && !isExternalURLAttachment(file)) {
          available.set(file.id, { id: file.id, title: file.title, itemId });
        }
      }
    }
    let cursor: string | null | undefined;
    do {
      const response = await api.garage.documents(groupId, itemId, cursor ? { cursor } : {}, filesRequest.signal);
      if (!scopeMatches() || filesRequest.signal.aborted) return;
      if (response.error) {
        error.value = true;
        break;
      }
      for (const doc of response.data.documents) {
        if (!doc.external && !isExternalURLAttachment(doc) && !available.has(doc.attachmentId)) {
          available.set(doc.attachmentId, { id: doc.attachmentId, title: doc.title, itemId: doc.originalItemId });
        }
      }
      cursor = response.data.nextCursor;
    } while (cursor);
    files.value = [...available.values()];
  }

  function selectFile(id: string, checked: boolean) {
    const selected = form.attachmentIds ?? [];
    form.attachmentIds = checked ? [...selected, id] : selected.filter(value => value !== id);
  }

  function snapshot(): GarageBuyerHistorySelection {
    return { ...form, attachmentIds: [...(form.attachmentIds ?? [])] };
  }

  async function review() {
    if (busy.value || !scopeMatches()) return;
    request?.abort();
    const current = new AbortController();
    request = current;
    busy.value = true;
    error.value = false;
    refusal.value = undefined;
    try {
      const result = await api.garage.buyerPreview(groupId, itemId, snapshot(), current.signal);
      if (!scopeMatches() || current.signal.aborted) return;
      error.value = result.error;
      if (result.error) refusal.value = result.data;
      preview.value = result.error ? undefined : result.data;
    } catch {
      if (!current.signal.aborted) error.value = true;
    } finally {
      if (!current.signal.aborted) busy.value = false;
    }
  }

  async function download() {
    if (!preview.value || busy.value || !scopeMatches()) return;
    request?.abort();
    const current = new AbortController();
    request = current;
    busy.value = true;
    error.value = false;
    refusal.value = undefined;
    try {
      const body = { ...snapshot(), previewToken: preview.value.previewToken };
      const file = await api.garage.buyerDownload(groupId, itemId, body, current.signal);
      if (!scopeMatches() || current.signal.aborted) return;
      if (file) downloadBlob(file, body.attachmentIds?.length ? "service-history.zip" : "service-history.html");
      else {
        error.value = true;
        preview.value = undefined;
      }
    } catch {
      if (!current.signal.aborted) error.value = true;
    } finally {
      if (!current.signal.aborted) busy.value = false;
    }
  }
</script>

<template>
  <section class="space-y-4 rounded-lg border bg-card p-4 sm:p-5">
    <h2 class="text-lg font-semibold">{{ t("ownership.buyer.title") }}</h2>
    <form class="space-y-3" @submit.prevent="review">
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="grid gap-1 text-sm">{{ t("ownership.from") }}<Input v-model="form.from" type="date" /></label>
        <label class="grid gap-1 text-sm">{{ t("ownership.to") }}<Input v-model="form.to" type="date" /></label>
      </div>
      <fieldset class="grid gap-2 rounded border p-3 sm:grid-cols-2">
        <legend class="px-1 text-sm font-medium">
          {{ t("ownership.buyer.fields") }}
        </legend>
        <label v-for="field in fields" :key="field" class="flex items-center gap-2 text-sm">
          <Checkbox v-model="form[field]" />
          {{ t(`ownership.buyer.${field}`) }}
        </label>
      </fieldset>
      <Button v-if="!showFiles" type="button" variant="outline" @click="loadFiles">{{
        t("ownership.buyer.choose_attachments")
      }}</Button>
      <fieldset v-else class="space-y-2 rounded border p-3">
        <legend class="px-1 text-sm font-medium">
          {{ t("ownership.buyer.attachments") }}
        </legend>
        <p class="text-sm text-muted-foreground">
          {{ t("ownership.buyer.attachment_notice") }}
        </p>
        <p v-if="files.length === 0" class="text-sm">
          {{ t("ownership.none") }}
        </p>
        <div v-for="file in files" :key="file.id" class="flex items-baseline gap-3">
          <label class="flex min-w-0 items-start gap-2 break-words text-sm">
            <Checkbox
              class="mt-0.5"
              :model-value="!!form.attachmentIds?.includes(file.id)"
              :disabled="(form.attachmentIds?.length ?? 0) >= 25 && !form.attachmentIds?.includes(file.id)"
              @update:model-value="selectFile(file.id, $event === true)"
            />
            {{ file.title }}
          </label>
          <a
            :href="api.garage.serviceEvidenceURL(groupId, file.itemId, file.id)"
            target="_blank"
            rel="noopener noreferrer"
            class="shrink-0 text-sm underline"
          >
            {{ t("ownership.buyer.open_attachment") }}
          </a>
        </div>
      </fieldset>
      <Button variant="outline" type="submit" :disabled="busy">{{ t("ownership.buyer.preview") }}</Button>
    </form>
    <p v-if="error" role="alert" class="text-sm text-destructive">
      {{ withReason(t("ownership.buyer.error"), refusal) }}
    </p>
    <article v-if="preview" class="space-y-3 rounded-lg border p-4" aria-live="polite">
      <h3 class="font-semibold">{{ t("ownership.buyer.preview_title") }}</h3>
      <p class="text-sm text-muted-foreground">
        {{ t("ownership.buyer.redacted") }}
        {{ preview.redacted.map(key => t(`ownership.buyer.redactions.${key}`)).join(", ") }}
      </p>
      <p v-if="preview.vehicle.make || preview.vehicle.model || preview.vehicle.modelYear">
        {{ [preview.vehicle.modelYear, preview.vehicle.make, preview.vehicle.model].filter(Boolean).join(" ") }}
      </p>
      <dl
        v-if="preview.vehicle.vin || preview.vehicle.frame || preview.vehicle.serial"
        class="grid gap-1 text-sm sm:grid-cols-2"
      >
        <template v-if="preview.vehicle.vin"
          ><dt>{{ t("garage.fields.vin") }}</dt>
          <dd class="break-all">{{ preview.vehicle.vin }}</dd></template
        >
        <template v-if="preview.vehicle.frame"
          ><dt>{{ t("garage.fields.frameNumber") }}</dt>
          <dd class="break-all">{{ preview.vehicle.frame }}</dd></template
        >
        <template v-if="preview.vehicle.serial"
          ><dt>{{ t("garage.item_serial") }}</dt>
          <dd class="break-all">{{ preview.vehicle.serial }}</dd></template
        >
      </dl>
      <p v-if="!preview.entries.length" class="text-sm">
        {{ t("ownership.buyer.empty") }}
      </p>
      <div v-for="(entry, index) in preview.entries" :key="index" class="space-y-1 border-t pt-3 text-sm">
        <p class="font-medium">
          {{ entry.date ? fmtDate(entry.date) : t("ownership.unknown_date") }}
          <template v-if="entry.dateTo && entry.dateTo !== entry.date"> – {{ fmtDate(entry.dateTo) }}</template>
          · {{ t(`ownership.buyer.kinds.${entry.kind}`) }}
          <template v-if="entry.title"> · {{ entry.title }}</template>
        </p>
        <ul v-if="entry.operations?.length" class="list-disc ps-5">
          <li v-for="(operation, row) in entry.operations" :key="row">
            {{ operation }}
          </li>
        </ul>
        <p v-if="entry.reading">{{ entry.reading }}</p>
        <p v-if="entry.provider">{{ entry.provider }}</p>
        <p v-if="entry.provenance">{{ entry.provenance }}</p>
        <p v-if="entry.notes" class="whitespace-pre-wrap break-words">
          {{ entry.notes }}
        </p>
      </div>
      <ul v-if="preview.files.length" class="list-disc ps-5 text-sm">
        <li v-for="file in preview.files" :key="file.printPath">
          {{ file.name }}
        </li>
      </ul>
      <Button variant="outline" type="button" :disabled="busy" @click="download">{{
        t("ownership.buyer.download")
      }}</Button>
    </article>
  </section>
</template>
