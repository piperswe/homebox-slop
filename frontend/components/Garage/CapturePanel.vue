<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { isExternalURLAttachment } from "~/lib/attachments/media";
  import { captureCandidate } from "~/lib/garage-capture";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import CaptureReview from "~/components/Garage/CaptureReview.vue";
  import type {
    CaptureConfirmation,
    CaptureDraftSummary,
    CaptureDraftView,
    CaptureOptions,
    CapturePreview,
    GarageDocumentView,
    ItemAttachment,
    ServiceAppointmentView,
    ServiceOperation,
    ServiceProvider,
  } from "~/lib/api/types/data-contracts";
  import { AttachmentTypes } from "~/lib/api/types/non-generated";

  const props = defineProps<{ itemId: string; currency: string }>();
  const emit = defineEmits<{ changed: [] }>();
  const { t } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi();
  const refreshCount = useRefreshInboxCount();
  const route = useRoute();
  const router = useRouter();
  const discardConfirm = useConfirm();

  const opened = ref(false);
  const busy = ref(false);
  const options = ref<CaptureOptions>();
  const attachments = ref<ItemAttachment[]>([]);
  const documents = ref<GarageDocumentView[]>([]);
  const documentCursor = ref<string>();
  const drafts = ref<CaptureDraftSummary[]>([]);
  const active = ref<CaptureDraftView>();
  const preview = ref<CapturePreview>();
  const providers = ref<ServiceProvider[]>([]);
  const appointments = ref<ServiceAppointmentView[]>([]);
  const operations = ref<ServiceOperation[]>([]);
  const exponent = ref(2);
  const task = ref<"invoice" | "odometer" | "csv">("invoice");
  const attachmentId = ref("");
  const model = ref("");
  const pageInput = ref("");
  const consent = ref(false);
  const file = ref<File>();
  const fileInput = ref<HTMLInputElement>();
  const pageCount = ref(0);
  const error = ref("");
  const feedback = ref("");
  const mapping = ref<Record<string, string>>({});
  let request: AbortController | undefined;

  const models = computed(() => (task.value === "csv" ? [] : (options.value?.[task.value] ?? [])));
  const usableDocuments = computed(() => documents.value.filter(doc => !doc.external && !isExternalURLAttachment(doc)));
  const documentByAttachment = computed(() => new Map(usableDocuments.value.map(doc => [doc.attachmentId, doc])));
  const source = computed(() => ({
    attachmentId: attachmentId.value,
    documentId: documentByAttachment.value.get(attachmentId.value)?.id,
  }));
  const candidates = computed(() =>
    [
      ...attachments.value.filter(
        attachment => attachment.type !== "thumbnail" && !isExternalURLAttachment(attachment)
      ),
      ...usableDocuments.value
        .filter(doc => doc.originalItemId !== props.itemId)
        .map(doc => ({ id: doc.attachmentId, title: doc.title, filename: doc.filename, mimeType: doc.mimeType })),
    ].filter(item => captureCandidate(item, task.value))
  );
  const mapFields = [
    "kind",
    "date",
    "order",
    "value",
    "unit",
    "title",
    "notes",
    "source_id",
    "disposition_type",
    "date_precision",
    "proceeds_minor",
  ];
  const original = computed(() => {
    if (!active.value || !tenant.value) return "";
    return api.garage.serviceEvidenceURL(
      tenant.value,
      active.value.originalItemId || props.itemId,
      active.value.attachmentId
    );
  });

  function clearFile() {
    file.value = undefined;
    if (fileInput.value) fileInput.value.value = "";
  }

  function reset() {
    request?.abort();
    opened.value = false;
    busy.value = false;
    options.value = undefined;
    drafts.value = [];
    attachments.value = [];
    documents.value = [];
    documentCursor.value = undefined;
    providers.value = [];
    appointments.value = [];
    operations.value = [];
    active.value = undefined;
    preview.value = undefined;
    attachmentId.value = "";
    model.value = "";
    pageInput.value = "";
    consent.value = false;
    clearFile();
    pageCount.value = 0;
    mapping.value = {};
    error.value = "";
    feedback.value = "";
  }
  watch([tenant, session, readOnly, () => props.itemId], reset, { flush: "sync" });
  onScopeDispose(reset);

  watch(
    [task, attachmentId, () => source.value.documentId],
    () => {
      mapping.value = {};
      pageCount.value = 0;
      pageInput.value = "";
      preview.value = undefined;
      consent.value = false;
    },
    { flush: "sync" }
  );

  watch(
    [model, pageInput],
    () => {
      preview.value = undefined;
      consent.value = false;
    },
    { flush: "sync" }
  );

  const fail = (body: unknown) => (body as { error?: string } | null)?.error ?? t("capture.error");

  async function perform(action: (groupId: string, signal: AbortSignal) => Promise<void>) {
    const groupId = tenant.value;
    if (!groupId || !session.value || readOnly.value || busy.value) return;
    const controller = new AbortController();
    request = controller;
    busy.value = true;
    error.value = "";
    feedback.value = "";
    try {
      await action(groupId, controller.signal);
    } catch (err) {
      if (!controller.signal.aborted) error.value = err instanceof Error ? err.message : t("capture.error");
    } finally {
      if (!controller.signal.aborted) busy.value = false;
    }
  }

  async function pendingAppointments(groupId: string, itemId: string, signal: AbortSignal) {
    const pending: ServiceAppointmentView[] = [];
    let cursor: string | undefined;
    do {
      const result = await api.garage.serviceAppointments(groupId, itemId, cursor, signal);
      signal.throwIfAborted();
      if (result.error) throw new Error(fail(result.data));
      pending.push(...result.data.items.filter(booking => booking.state === "pending"));
      cursor = result.data.nextCursor ?? undefined;
    } while (cursor);
    return pending;
  }

  async function toggle() {
    if (opened.value) {
      reset();
      return;
    }
    opened.value = true;
    await perform(async (gid, signal) => {
      const [available, existing, item, shops, ops, history, bookings] = await Promise.all([
        api.garage.captureOptions(gid, signal),
        api.garage.captureDrafts(gid, props.itemId, signal),
        api.items.garageInventory(props.itemId, gid, signal),
        api.garage.serviceProviders(gid, signal),
        api.garage.serviceOperations(gid, props.itemId, signal),
        api.garage.serviceHistory(gid, props.itemId, { limit: 1 }, signal),
        pendingAppointments(gid, props.itemId, signal),
        loadDocuments(gid, signal),
      ]);
      if (signal.aborted) return;
      for (const result of [available, existing, item, shops, ops, history]) {
        if (result.error) throw new Error(fail(result.data));
      }
      options.value = available.data;
      drafts.value = existing.data;
      attachments.value = item.data.attachments ?? [];
      providers.value = shops.data;
      operations.value = ops.data;
      exponent.value = history.data.currencyExponent;
      appointments.value = bookings;
      task.value = available.data.invoice.length ? "invoice" : available.data.odometer.length ? "odometer" : "csv";
    });
  }

  async function loadDocuments(gid: string, signal: AbortSignal, cursor?: string) {
    const result = await api.garage.documents(gid, props.itemId, cursor ? { cursor } : {}, signal);
    if (signal.aborted) return;
    if (result.error) throw new Error(fail(result.data));
    documents.value.push(...result.data.documents);
    documentCursor.value = result.data.nextCursor ?? undefined;
  }

  function chooseTask() {
    attachmentId.value = "";
    model.value = "";
    pageInput.value = "";
    clearFile();
    mapping.value = {};
  }

  const uploadWithChoice = useAttachmentUploadWithChoice();

  function upload() {
    const selected = file.value;
    if (!selected) return;
    void perform(async (gid, signal) => {
      const size = task.value === "csv" ? 256 * 1024 : 8 * 1024 * 1024;
      if (!selected.size || selected.size > size) throw new Error(t("capture.file_size"));
      const result = await uploadWithChoice(props.itemId, selected, AttachmentTypes.Attachment, {
        signal,
        tenant: gid,
      });
      if (signal.aborted) return;
      if (result.error) throw new Error(fail(result.data));
      attachments.value = result.data.attachments ?? [];
      attachmentId.value = candidates.value.find(item => item.id === result.data.attachmentId)?.id ?? "";
      clearFile();
      feedback.value = t(result.data.deduplicated ? "attachment_catalog.already_attached" : "capture.uploaded");
    });
  }

  function prepare() {
    void perform(async (gid, signal) => {
      const original = source.value;
      if (task.value === "csv") {
        const result = await api.garage.captureCSV(gid, props.itemId, { ...original, mapping: mapping.value }, signal);
        if (signal.aborted) return;
        if (result.error) throw new Error(fail(result.data));
        refreshCount();
        showDraft(result.data);
        return;
      }
      const pages = pageInput.value.trim() ? pageInput.value.split(",").map(part => Number(part.trim())) : [];
      if (
        pages.length > 6 ||
        new Set(pages).size !== pages.length ||
        pages.some(n => !Number.isInteger(n) || n < 1 || (pageCount.value > 0 && n > pageCount.value))
      ) {
        throw new Error(t("capture.invalid_pages"));
      }
      const result = await api.garage.capturePreview(
        gid,
        props.itemId,
        { ...original, task: task.value, model: model.value, pages },
        signal
      );
      if (signal.aborted) return;
      if (result.error) throw new Error(fail(result.data));
      preview.value = result.data;
      pageCount.value = result.data.pageCount;
    });
  }

  function run() {
    const ready = preview.value;
    if (!ready?.token || !consent.value) return;
    void perform(async (gid, signal) => {
      const result = await api.garage.capturePrepare(
        gid,
        props.itemId,
        {
          attachmentId: ready.attachmentId,
          documentId: ready.documentId ?? undefined,
          model: ready.model,
          pages: ready.pages,
          task: ready.task,
          provider: ready.provider,
          token: ready.token,
          consent: consent.value,
        },
        signal
      );
      if (signal.aborted) return;
      if (result.error) throw new Error(fail(result.data));
      consent.value = false;
      preview.value = undefined;
      refreshCount();
      showDraft(result.data);
    });
  }

  function showDraft(draft: CaptureDraftView) {
    active.value = draft;
    if (!drafts.value.some(existing => existing.id === draft.id)) drafts.value.unshift(draft);
  }

  function readDraft(id: string) {
    void perform(async (gid, signal) => {
      const result = await api.garage.captureDraft(gid, props.itemId, id, signal);
      if (signal.aborted) return;
      if (result.error) throw new Error(result.status === 404 ? t("capture.draft_missing") : fail(result.data));
      showDraft(result.data);
    });
  }

  // Consume the deep link before opening the review, so revisiting Imports
  // or changing collection cannot replay a previous selection.
  watch(
    [() => route.query.draft, tenant, session, readOnly, busy],
    async ([id, group, user, offline, pending]) => {
      if (typeof id !== "string" || !id || !group || !user || offline || pending || route.query.section !== "imports")
        return;
      const item = props.itemId;
      const { draft: _, ...query } = route.query;
      await router.replace({ query, hash: route.hash });
      if (group !== tenant.value || user !== session.value || item !== props.itemId) return;
      if (!opened.value) await toggle();
      if (group !== tenant.value || user !== session.value || item !== props.itemId || !opened.value || !options.value)
        return;
      if (!/^[0-9a-f-]{36}$/i.test(id)) {
        error.value = t("capture.draft_missing");
        return;
      }
      readDraft(id);
    },
    { immediate: true, flush: "post" }
  );

  function removeDraft(id: string) {
    refreshCount();
    drafts.value = drafts.value.filter(draft => draft.id !== id);
    active.value = undefined;
  }

  const matchRevision = ref(0);
  function confirm(input: CaptureConfirmation) {
    const id = active.value?.id;
    if (!id) return;
    void perform(async (gid, signal) => {
      const result = await api.garage.captureConfirm(gid, props.itemId, id, input, signal);
      if (signal.aborted) return;
      if (result.error && result.status === 409 && fail(result.data).includes("invoice matches changed")) {
        matchRevision.value++;
        throw new Error(t("capture.matches.changed"));
      }
      if (result.error) throw new Error(fail(result.data));
      removeDraft(id);
      const completed = input.decisions.find(decision => decision.appointment)?.appointment?.id;
      appointments.value = appointments.value.filter(appointment => appointment.id !== completed);
      feedback.value = input.reuse ? t("capture.matches.saved") : t("capture.saved", { count: result.data.count });
      emit("changed");
    });
  }

  function dismiss() {
    const id = active.value?.id;
    if (!id) return;
    void perform(async (gid, signal) => {
      if (
        (
          await discardConfirm.open({
            title: t("inbox.actions.discard"),
            message: t("inbox.discard_confirm"),
            tone: "destructive",
          })
        ).isCanceled ||
        signal.aborted ||
        active.value?.id !== id
      )
        return;
      const result = await api.garage.captureDismiss(gid, props.itemId, id, signal);
      if (signal.aborted) return;
      if (result.error) throw new Error(fail(result.data));
      removeDraft(id);
      feedback.value = t("capture.dismissed");
    });
  }

  function downloadTemplate() {
    const url = URL.createObjectURL(new Blob([options.value?.template ?? ""], { type: "text/csv" }));
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = "homebox-garage-history.csv";
    anchor.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  function selectColumn(field: string, value: string) {
    if (value) mapping.value[field] = value;
    else mapping.value = Object.fromEntries(Object.entries(mapping.value).filter(([key]) => key !== field));
  }
</script>

<template>
  <section v-if="!readOnly" class="space-y-3 rounded-lg border bg-card p-4 sm:p-5">
    <h2 class="text-lg font-semibold">
      <button type="button" class="underline" :aria-expanded="opened" @click="toggle">{{ t("capture.title") }}</button>
    </h2>
    <div v-if="opened" class="space-y-3">
      <p v-if="busy" role="status">{{ t("global.loading") }}</p>
      <p v-if="error" role="alert" class="break-words text-sm">{{ error }}</p>
      <p v-if="feedback" role="status">{{ feedback }}</p>
      <fieldset v-if="options" :disabled="busy" class="space-y-3">
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="grid gap-1"
            >{{ t("capture.task") }}
            <FormSelect
              v-model="task"
              :options="[
                { value: 'invoice', label: t('capture.invoice'), disabled: !options.invoice.length },
                { value: 'odometer', label: t('capture.odometer'), disabled: !options.odometer.length },
                { value: 'csv', label: t('capture.csv') },
              ]"
              @change="chooseTask()"
            />
          </label>
          <label class="grid gap-1"
            >{{ t("capture.attachment") }}
            <FormSelect
              v-model="attachmentId"
              :options="[
                { value: '', label: t('capture.choose_attachment') },
                ...candidates.map(item => ({ value: item.id, label: item.title })),
              ]"
            />
          </label>
          <label v-if="task !== 'csv'" class="grid gap-1"
            >{{ t("capture.model") }}
            <FormSelect
              v-model="model"
              :options="[
                { value: '', label: t('capture.default_model') },
                ...models.map(option => ({ value: option.model, label: option.model })),
              ]"
            />
          </label>
          <label v-if="task === 'invoice'" class="grid gap-1"
            >{{ t("capture.pages") }}
            <input v-model="pageInput" placeholder="1, 2" maxlength="24" class="form-field" />
          </label>
          <label class="grid min-w-0 gap-1"
            >{{ t("capture.add_original") }}
            <span v-if="task === 'invoice'" class="text-sm text-muted-foreground">{{
              t("capture.invoice_formats")
            }}</span>
            <input
              ref="fileInput"
              type="file"
              :accept="
                task === 'csv'
                  ? '.csv,text/csv,text/plain'
                  : task === 'odometer'
                    ? '.jpg,.jpeg,.png'
                    : '.pdf,.jpg,.jpeg,.png,.eml,message/rfc822'
              "
              @change="file = ($event.target as HTMLInputElement).files?.[0]"
            />
          </label>
        </div>
        <div class="flex flex-wrap gap-2">
          <Button
            v-if="documentCursor"
            type="button"
            variant="outline"
            @click="perform((gid, signal) => loadDocuments(gid, signal, documentCursor))"
            >{{ t("capture.more_documents") }}</Button
          >
          <Button type="button" variant="outline" :disabled="!file" @click="upload">{{ t("capture.upload") }}</Button>
          <Button
            type="button"
            :variant="preview?.token || active ? 'outline' : 'default'"
            :disabled="!attachmentId"
            @click="prepare"
            >{{ t(task === "csv" ? "capture.dry_run" : "capture.preview") }}</Button
          >
          <Button v-if="task === 'csv'" type="button" variant="outline" @click="downloadTemplate">{{
            t("capture.template")
          }}</Button>
        </div>
        <div
          v-if="
            task === 'csv' &&
            active?.attachmentId === attachmentId &&
            (active.documentId ?? undefined) === source.documentId &&
            active.headers?.length
          "
          class="space-y-2"
        >
          <h3 class="font-semibold">{{ t("capture.mapping") }}</h3>
          <div class="grid gap-2 sm:grid-cols-2">
            <label v-for="field in mapFields" :key="field" class="grid gap-1">
              {{ t(`capture.columns.${field}`) }}
              <FormSelect
                :model-value="mapping[field] ?? ''"
                :options="[
                  { value: '', label: t('capture.default_column') },
                  ...active.headers.map(header => ({ value: header, label: header })),
                ]"
                @update:model-value="selectColumn(field, $event)"
              />
            </label>
          </div>
        </div>
        <div v-if="preview?.token" class="space-y-2 rounded-lg border p-3">
          <p class="break-words">
            {{ t("capture.destination", { provider: preview.recipient || preview.provider, model: preview.model }) }}
          </p>
          <p class="break-words">
            {{ t("capture.selected", { title: preview.sourceTitle, pages: preview.pages.join(", ") }) }}
          </p>
          <p v-if="preview.textPages.length">{{ t("capture.text_pages", { pages: preview.textPages.join(", ") }) }}</p>
          <p v-if="preview.imagePages.length">
            {{ t("capture.image_pages", { pages: preview.imagePages.join(", ") }) }}
          </p>
          <label class="flex gap-2"><Checkbox v-model="consent" class="mt-1" />{{ t("capture.consent") }}</label>
          <Button type="button" :variant="active ? 'outline' : 'default'" :disabled="!consent" @click="run">{{
            t("capture.extract")
          }}</Button>
        </div>
        <p v-else-if="pageCount" role="status">
          {{ t("capture.choose_pages", { count: pageCount }) }}
        </p>
        <div v-if="drafts.length" class="flex flex-wrap gap-2">
          <Button
            v-for="draft in drafts"
            :key="draft.id"
            type="button"
            variant="outline"
            :disabled="active?.id === draft.id"
            @click="readDraft(draft.id)"
          >
            {{ t(`capture.${draft.task}`) }} · {{ fmtDate(draft.expiresAt) }}
          </Button>
        </div>
      </fieldset>
      <CaptureReview
        v-if="active"
        :key="active.id"
        :match-revision="matchRevision"
        :group-id="tenant ?? ''"
        :item-id="itemId"
        :draft="active"
        :original="original"
        :busy="busy"
        :currency="currency"
        :exponent="exponent"
        :providers="providers"
        :operations="operations"
        :appointments="appointments"
        @confirm="confirm"
        @dismiss="dismiss"
      />
    </div>
  </section>
</template>
