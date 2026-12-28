<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import type {
    CableDetail,
    CablesCatalog,
    CableHistory,
    CableResult,
    CablesObservation,
    CableTestInput,
    EntityOut,
  } from "~/lib/api/types/data-contracts";
  import { Button, buttonVariants } from "~/components/ui/button";
  import { blankObservation, selectValue } from "~/lib/cable-tests";
  import { cableUUID } from "~/lib/cable-profile";
  import { AttachmentTypes } from "~/lib/api/types/non-generated";

  import LabelTemplatePrintButton from "~/components/LabelTemplate/PrintButton.vue";
  import CableComponentPicker from "./CableComponentPicker.vue";
  const props = defineProps<{
    item: EntityOut;
    detail: CableDetail;
    catalog: CablesCatalog;
    adaptive?: boolean;
    readonly?: boolean;
  }>();
  const emit = defineEmits<{ changed: [revision: number]; uploaded: []; observed: [revision: number] }>();

  const { t } = useI18n();
  const { observation } = useCableDisplay();
  const api = useUserApi();
  const attachments = ref(props.item.attachments ?? []);
  watch(
    () => props.item.attachments,
    value => {
      attachments.value = value ?? [];
    }
  );
  const uploadWithChoice = useAttachmentUploadWithChoice();
  async function upload(event: Event) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file || !draft.value || busy.value) return;
    input.value = "";
    busy.value = true;
    try {
      const result = await uploadWithChoice(
        props.item.id,
        file,
        file.type.startsWith("image/") ? AttachmentTypes.Photo : AttachmentTypes.Attachment
      );
      if (result.error) {
        notice.value = "Upload failed. Check the item before retrying.";
        return;
      }
      attachments.value = result.data.attachments;
      emit("uploaded");
      draft.value.attachmentId =
        attachments.value.find(attachment => attachment.id === result.data.attachmentId)?.id ?? null;
      notice.value = result.data.deduplicated
        ? t("attachment_catalog.already_attached")
        : draft.value.attachmentId
          ? "Attachment saved on item."
          : "Select the uploaded attachment.";
    } finally {
      busy.value = false;
    }
  }
  const history = ref<CableHistory>();
  const draft = ref<CableTestInput>();
  const preview = ref<CableHistory>();
  const busy = ref(false);
  const recordButton = ref<HTMLButtonElement>();
  const reviewTitle = ref<HTMLElement>();
  const editor = ref<HTMLFormElement>();
  const feedback = ref<HTMLElement>();
  watch(
    [draft, preview],
    () => {
      if (preview.value) reviewTitle.value?.focus();
      else if (draft.value) editor.value?.querySelector<HTMLElement>("select:enabled,input:enabled")?.focus();
      else recordButton.value?.focus();
    },
    { flush: "post" }
  );
  const notice = ref("");
  const profile = computed(() => props.detail.profile);
  const presets = computed(() => props.catalog.presets);
  const methods = computed(() => [
    ...new Set(Object.values(presets.value).flat().concat(Object.keys(props.catalog.methods))),
  ]);
  const sources = computed(() => presets.value[draft.value?.method ?? ""] ?? methods.value);
  const definition = (o: CablesObservation) => props.catalog.properties.find(p => p.key === o.property);
  const choices = (o: CablesObservation) =>
    props.catalog.properties.filter(
      p => !props.catalog.methods[o.source] || props.catalog.methods[o.source]?.includes(p.key)
    );
  const path = (o: CablesObservation) => profile.value.paths.find(p => p.id === o.pathId);
  const end = (id: string) => profile.value.endpoints.find(e => e.id === id)?.label;
  function scopeLabel(r: CableResult) {
    const branch = path(r);
    const configuration = profile.value.configurations.find(c => c.id === r.configurationId);
    const channel = branch?.channels.find(c => c.id === r.channelId);
    return [
      r.endpointId ? end(r.endpointId) : "",
      branch ? end(branch.from) + " → " + end(branch.to) : "",
      configuration?.label,
      channel?.signal,
      channel?.mapping,
    ]
      .filter(Boolean)
      .join(" · ");
  }
  const summary = computed(() => history.value?.results.filter(r => r.current) ?? []);
  const groups = ["claimed", "marker", "certified", "tested"];
  function group(r: CableResult) {
    if (r.source === "marker") return "marker";
    if (r.source === "certification") return "certified";
    return props.catalog.methods[r.source] ? "tested" : "claimed";
  }
  const historyFailed = ref(false);
  const loading = ref(false);
  let generation = 0;
  const reviewLatest = computed(() => !!draft.value && draft.value.expectedRevision !== history.value?.revision);
  async function load() {
    const request = ++generation;
    loading.value = true;
    const result = await api.items.cableHistory(props.item.id).catch(() => null);
    if (request !== generation) return;
    loading.value = false;
    if (!result || result.error || result.data.revision < props.detail.revision) {
      historyFailed.value = true;
      notice.value = t("cables.ui.load_history");
      return;
    }
    if (historyFailed.value) notice.value = "";
    historyFailed.value = false;
    history.value = result.data;
    if (result.data.revision > props.detail.revision) emit("observed", result.data.revision);
    if (reviewLatest.value) preview.value = undefined;
  }
  function acceptRevision() {
    if (!draft.value || !history.value || historyFailed.value || loading.value) return;
    draft.value.expectedRevision = history.value.revision;
    revise();
    notice.value = "";
  }
  watch(
    () => props.detail.revision,
    revision => {
      if (history.value?.revision !== revision) void load();
    },
    { immediate: true }
  );
  function start(r?: CableResult) {
    if (!history.value) return;
    notice.value = "";
    preview.value = undefined;
    const measurements = r
      ? history.value.results
          .filter(x => x.runId === r.runId)
          .map(x => ({
            ...blankObservation(x.source),
            replaces: x.id,
            property: x.property,
            unit: x.unit,
            status: x.status,
            outcome: x.outcome,
            notes: x.notes,
            numberValue: x.numberValue,
            boolValue: x.boolValue,
            keyValue: x.keyValue,
            members: [...x.members],
            mode: x.mode ? { ...x.mode } : null,
            range: x.range ? { ...x.range } : null,
            pathId: x.pathId,
            configurationId: x.configurationId,
            channelId: x.channelId,
            endpointId: x.endpointId,
          }))
      : [blankObservation("marker")];
    draft.value = {
      method: r?.method ?? "FNIRSI USB-CT1",
      tester: r?.tester ?? "",
      testerId: r?.testerId,
      conditions: r?.conditions ?? "",
      citation: r?.citation ?? "",
      rawText: r?.rawText ?? "",
      attachmentId: r?.attachmentId,
      correctsId: r?.runId,
      observedAt: r?.observedAt ?? new Date().toISOString(),
      expectedRevision: history.value!.revision,
      measurements,
      requestKey: cableUUID(),
      preview: true,
    };
  }
  function resetPath(o: CablesObservation) {
    o.configurationId = path(o)?.configurationId ?? null;
    o.endpointId = null;
    o.channelId = null;
  }
  async function submit() {
    const input = draft.value;
    if (!input || busy.value || loading.value || historyFailed.value || reviewLatest.value || props.readonly) return;
    const reviewing = !preview.value;
    busy.value = true;
    notice.value = "";
    try {
      const result = await api.items.recordCableTest(props.item.id, { ...input, preview: reviewing });
      if (result.error) {
        notice.value = "Unable to record this run. Check the values and connection, then retry.";
        if (result.status === 409) {
          preview.value = undefined;
          await load();
        }
        return;
      }
      if (reviewing) {
        preview.value = result.data;
        return;
      }
      history.value = result.data;
      emit("changed", result.data.revision);
      preview.value = undefined;
      draft.value = undefined;
      notice.value = "Cable test saved.";
    } catch {
      notice.value = "Could not confirm the result. Check your connection and retry the same submission.";
    } finally {
      busy.value = false;
      if (draft.value && notice.value) feedback.value?.focus();
    }
  }
  function revise() {
    preview.value = undefined;
    if (draft.value) draft.value.requestKey = cableUUID();
  }
</script>
<template>
  <section :aria-label="$t('cables.ui.cable_evidence')" class="mt-4 border-t pt-3">
    <h3 class="font-semibold">{{ $t("cables.ui.capabilities_evidence") }}</h3>
    <p ref="feedback" role="status" tabindex="-1" class="scroll-mt-24">
      {{ busy ? $t("cables.ui.processing_evidence") : notice }}
    </p>
    <Button v-if="historyFailed" type="button" :disabled="loading" @click="load">{{ $t("global.retry") }}</Button>
    <Button v-else-if="reviewLatest" type="button" :disabled="loading" @click="acceptRevision">{{
      $t("detail_tabs.review_test", { revision: history?.revision })
    }}</Button>
    <template v-if="history">
      <div class="grid gap-2 md:grid-cols-2">
        <div v-for="g in groups" :key="g" class="rounded border p-2">
          <strong>{{ $t("cables.values." + g) }}</strong>
          <p v-if="!summary.some(r => group(r) === g)">{{ $t("cables.values.unknown") }}</p>
          <p v-for="r in summary.filter(r => group(r) === g)" :key="r.id">
            {{ observation(r, catalog.properties) }}<span v-if="scopeLabel(r)"> · {{ scopeLabel(r) }}</span>
          </p>
        </div>
      </div>
      <div v-if="!draft" class="mt-3 space-y-3">
        <button
          v-if="!readonly"
          ref="recordButton"
          :class="buttonVariants({ variant: 'outline' })"
          class="min-h-11 border-foreground/70"
          type="button"
          @click="start()"
        >
          {{ $t("cables.ui.record_test") }}
        </button>

        <LabelTemplatePrintButton :id="item.id" type="item" :name="item.name" variant="outline" />
        <details>
          <summary class="cable-disclosure">
            {{
              $t("cables.ui.history", { observations: $t("cables.ui.observations", { count: history.results.length }) })
            }}
          </summary>
          <article v-for="r in history.results" :key="r.id" class="border-b py-2">
            <p>
              {{ observation(r, catalog.properties) }}<span v-if="scopeLabel(r)"> · {{ scopeLabel(r) }}</span>
            </p>
            <p v-if="r.supersedesId">{{ $t("cables.ui.correction") }}</p>
            <p>
              {{ fmtDate(r.observedAt, "short", "datetime") }} · {{ r.operator }} · {{ r.method }} · {{ r.tester }} ·
              {{ r.conditions }}
            </p>
            <p>
              {{ r.citation }} {{ r.notes }} {{ r.rawText }}
              <NuxtLink v-if="adaptive && r.attachmentId" class="underline" :to="'/item/' + item.id + '?tab=files'">{{
                attachments?.find(a => a.id === r.attachmentId)?.title || $t("detail_tabs.files")
              }}</NuxtLink>
              <span v-else>{{ attachments?.find(a => a.id === r.attachmentId)?.title }}</span>
            </p>
            <Button
              v-if="!readonly && r.runId && !r.corrected"
              type="button"
              variant="outline"
              class="border-foreground/70"
              @click="start(r)"
              >{{ $t("cables.ui.correct_run") }}</Button
            >
          </article>
        </details>
      </div>
      <form v-else ref="editor" data-cable-editor @submit.prevent="submit">
        <fieldset :disabled="busy || loading || historyFailed || reviewLatest || readonly">
          <template v-if="preview">
            <h4 ref="reviewTitle" tabindex="-1" class="scroll-mt-24">Preview after submission</h4>
            <p>{{ draft.method }} · {{ draft.tester }} · {{ draft.conditions }}</p>
            <p v-if="draft.correctsId">This correction preserves the earlier run in history.</p>
            <p v-for="r in preview.results.filter(r => r.current)" :key="r.id">
              {{ observation(r, catalog.properties) }}<span v-if="scopeLabel(r)"> · {{ scopeLabel(r) }}</span>
            </p>
            <button type="button" @click="revise">Revise</button>
            <button type="submit">Confirm test</button>
          </template>
          <template v-else>
            <label
              >Test preset<select
                v-model="draft.method"
                :disabled="!!draft.correctsId"
                @change="draft.measurements = [blankObservation(sources[0]!)]"
              >
                <option v-for="(_, name) in presets" :key="name">{{ name }}</option>
                <option>Custom</option>
              </select></label
            >
            <label>Observed time with timezone<input v-model="draft.observedAt" required /></label>
            <label>Tester model and firmware<input v-model="draft.tester" /></label>
            <CableComponentPicker
              v-model="draft.testerId"
              :item-id="item.id"
              label="Tester item"
              :snapshot="draft.tester"
              :required="false"
            />
            <label
              >Setup, target and orientation<input
                v-model="draft.conditions"
                :required="draft.method !== 'Documented claim'"
            /></label>
            <label>Citation<input v-model="draft.citation" /></label>
            <label
              >Evidence attachment<select v-model="draft.attachmentId">
                <option :value="null">None</option>
                <option v-for="a in attachments" :key="a.id" :value="a.id">{{ a.title || a.path }}</option>
              </select></label
            >
            <label
              >Upload evidence to item<input type="file" accept="image/*,application/pdf" @change="upload"
            /></label>
            <p>Uploads remain on the item if you cancel this test.</p>
            <label>Raw readout<textarea v-model="draft.rawText" /></label>
            <fieldset v-for="(o, i) in draft.measurements" :key="i" class="rounded border p-3">
              <legend>Measurement {{ i + 1 }}</legend>
              <label
                >Evidence source<select
                  v-model="o.source"
                  :disabled="!!draft.correctsId"
                  @change="draft.measurements[i] = blankObservation(o.source)"
                >
                  <option v-for="source in sources" :key="source">{{ source }}</option>
                </select></label
              >
              <p v-if="o.source === 'marker'">
                Marker declarations do not verify throughput or performance under load.
              </p>
              <label
                >Property<select
                  v-model="o.property"
                  required
                  :disabled="!!draft.correctsId"
                  @change="selectValue(o, definition(o))"
                >
                  <option value="">Choose a property</option>
                  <option v-for="p in choices(o)" :key="p.key" :value="p.key">{{ p.label }}</option>
                </select></label
              >
              <fieldset :disabled="!!draft.correctsId">
                <label
                  >Tested path<select v-model="o.pathId" @change="resetPath(o)">
                    <option :value="null">Whole item or endpoint</option>
                    <option v-for="p in profile.paths" :key="p.id" :value="p.id">
                      {{ end(p.from) }} → {{ end(p.to) }} {{ p.mapping }}
                    </option>
                  </select></label
                >
                <label v-if="!o.pathId"
                  >Tested endpoint<select v-model="o.endpointId">
                    <option :value="null">Whole item</option>
                    <option v-for="e in profile.endpoints" :key="e.id" :value="e.id">{{ e.label }}</option>
                  </select></label
                >
                <label v-if="profile.configurations.length"
                  >Installed configuration<select v-model="o.configurationId" :disabled="!!path(o)?.configurationId">
                    <option :value="null">None</option>
                    <option v-for="c in profile.configurations" :key="c.id" :value="c.id">{{ c.label }}</option>
                  </select></label
                >
                <label v-if="path(o)?.channels.length"
                  >Channel<select v-model="o.channelId">
                    <option :value="null">Entire path</option>
                    <option v-for="ch in path(o)?.channels" :key="ch.id ?? ch.signal" :value="ch.id">
                      {{ ch.signal }} {{ ch.mapping }}
                    </option>
                  </select></label
                >
              </fieldset>
              <label
                >Support<select v-model="o.status" @change="selectValue(o, definition(o))">
                  <option v-for="v in ['unknown', 'supported', 'explicitly_unsupported', 'not_applicable']" :key="v">
                    {{ v }}
                  </option>
                </select></label
              >
              <template v-if="['supported', 'explicitly_unsupported'].includes(o.status)">
                <label v-if="definition(o)?.kind === 'number'"
                  >Value ({{ o.unit }})<input
                    type="number"
                    :required="o.status === 'supported'"
                    :value="o.numberValue"
                    @input="
                      o.numberValue =
                        ($event.target as HTMLInputElement).value === ''
                          ? null
                          : Number(($event.target as HTMLInputElement).value)
                    "
                /></label>
                <label v-else-if="definition(o)?.kind === 'boolean'"
                  >Value<select v-model="o.boolValue" required>
                    <option :value="true">Yes</option>
                    <option :value="false">No</option>
                  </select></label
                >
                <label v-else-if="o.property === 'marker.state'"
                  >Read result<select v-model="o.keyValue" required>
                    <option v-for="v in ['present', 'absent', 'unreadable', 'not_applicable', 'not_tested']" :key="v">
                      {{ v }}
                    </option>
                  </select></label
                >
                <label v-else-if="definition(o)?.kind === 'key'">Value<input v-model="o.keyValue" required /></label>
                <label v-else-if="definition(o)?.kind === 'set'"
                  >Values, comma separated<input
                    required
                    :value="o.members.join(', ')"
                    @change="
                      o.members = ($event.target as HTMLInputElement).value
                        .split(',')
                        .map(s => s.trim())
                        .filter(Boolean)
                    "
                /></label>
                <template v-if="o.mode">
                  <label>Width (px)<input v-model.number="o.mode.width" type="number" min="1" required /></label>
                  <label>Height (px)<input v-model.number="o.mode.height" type="number" min="1" required /></label>
                  <label
                    >Refresh (mHz)<input v-model.number="o.mode.refreshMhz" type="number" min="1" required
                  /></label>
                  <label
                    >Depth (bits)<input
                      type="number"
                      min="1"
                      :value="o.mode.depthBits"
                      @input="o.mode.depthBits = Number(($event.target as HTMLInputElement).value) || null"
                  /></label>
                  <label>HDR<input v-model="o.mode.hdr" /></label>
                  <label>Chroma<input v-model="o.mode.chroma" /></label>
                </template>
                <template v-if="o.range">
                  <label>Minimum ({{ o.unit }})<input v-model.number="o.range.lower" type="number" required /></label>
                  <label><input v-model="o.range.lowerInclusive" type="checkbox" /> Include minimum</label>
                  <label>Maximum ({{ o.unit }})<input v-model.number="o.range.upper" type="number" required /></label>
                  <label><input v-model="o.range.upperInclusive" type="checkbox" /> Include maximum</label>
                </template>
              </template>
              <label
                >Outcome<select v-model="o.outcome">
                  <option v-for="v in ['not_attempted', 'inconclusive', 'error', 'pass', 'fail']" :key="v">
                    {{ v }}
                  </option>
                </select></label
              >
              <label>Limitations and notes<input v-model="o.notes" /></label>
              <button
                v-if="!draft.correctsId && draft.measurements.length > 1"
                type="button"
                @click="draft.measurements.splice(i, 1)"
              >
                Remove measurement
              </button>
            </fieldset>
            <button
              v-if="!draft.correctsId"
              type="button"
              @click="draft.measurements.push(blankObservation(sources[0]!))"
            >
              Add measurement
            </button>
            <button type="submit">Preview test</button>
          </template>
          <button
            type="button"
            @click="
              draft = undefined;
              preview = undefined;
            "
          >
            Cancel test
          </button>
        </fieldset>
      </form>
    </template>
  </section>
</template>
<style scoped>
  [data-cable-editor] label {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
    margin: 0.65rem 0;
  }
  [data-cable-editor] :is(button, input:not([type="checkbox"]), textarea, select) {
    min-height: 44px;
    max-width: 100%;
    border: 1px solid hsl(var(--foreground) / 0.7);
    background: hsl(var(--background));
    border-radius: 0.375rem;
    padding: 0.5rem;
  }
  [data-cable-editor] :is(button, input, textarea, select):focus-visible {
    outline: 2px solid hsl(var(--ring));
    outline-offset: 2px;
  }
  [data-cable-editor] button {
    margin: 0.5rem 0.5rem 0.5rem 0;
  }
  [data-cable-editor] button[type="submit"] {
    background: hsl(var(--primary));
    color: hsl(var(--primary-foreground));
  }
</style>
