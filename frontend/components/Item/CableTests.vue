<script setup lang="ts">
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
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
  import { blankObservation, knownKeys, selectValue } from "~/lib/cable-tests";
  import { cableUUID } from "~/lib/cable-profile";
  import { AttachmentTypes } from "~/lib/api/types/non-generated";

  import LabelTemplatePrintButton from "~/components/LabelTemplate/PrintButton.vue";
  import CableComponentPicker from "./CableComponentPicker.vue";
  import CableKeyChoice from "./CableKeyChoice.vue";
  const props = defineProps<{
    item: EntityOut;
    detail: CableDetail;
    catalog: CablesCatalog;
    readonly?: boolean;
  }>();
  const emit = defineEmits<{ changed: [revision: number]; uploaded: []; observed: [revision: number] }>();

  const grid = "grid min-w-0 gap-x-4 gap-y-3 sm:grid-cols-2 lg:grid-cols-3";
  const { t } = useI18n();
  const { observation, optionLabel, propertyLabel } = useCableDisplay();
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
      else if (draft.value) editor.value?.querySelector<HTMLElement>("[role=combobox]:enabled, input:enabled")?.focus();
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
      notice.value = "Could not confirm the result. Check your connection and try again without changing anything.";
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
    <Button v-if="historyFailed" variant="outline" type="button" :disabled="loading" @click="load">{{
      $t("global.retry")
    }}</Button>
    <Button v-else-if="reviewLatest" variant="outline" type="button" :disabled="loading" @click="acceptRevision">{{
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

        <LabelTemplatePrintButton :id="item.id" type="item" :name="item.name" />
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
              {{ fmtDate(r.observedAt, "human", "datetime") }} · {{ r.operator }} · {{ r.method }} · {{ r.tester }} ·
              {{ r.conditions }}
            </p>
            <p>
              {{ r.citation }} {{ r.notes }} {{ r.rawText }}
              <NuxtLink v-if="r.attachmentId" class="underline" :to="'/item/' + item.id + '?tab=files'">{{
                attachments?.find(a => a.id === r.attachmentId)?.title || $t("items.attachments")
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
      <form v-else ref="editor" @submit.prevent="submit">
        <fieldset
          :disabled="busy || loading || historyFailed || reviewLatest || readonly"
          class="mt-3 min-w-0 space-y-4"
        >
          <template v-if="preview"
            ><div class="space-y-2">
              <h4 ref="reviewTitle" tabindex="-1" class="scroll-mt-24 font-semibold">Preview before saving</h4>
              <p>{{ draft.method }} · {{ draft.tester }} · {{ draft.conditions }}</p>
              <p v-if="draft.correctsId">This correction preserves the earlier run in history.</p>
              <p v-for="r in preview.results.filter(r => r.current)" :key="r.id">
                {{ observation(r, catalog.properties) }}<span v-if="scopeLabel(r)"> · {{ scopeLabel(r) }}</span>
              </p>
            </div></template
          >
          <template v-else>
            <div :class="grid">
              <label class="cable-label"
                >Test preset<FormSelect
                  v-model="draft.method"
                  class="border-foreground/70"
                  :disabled="!!draft.correctsId"
                  :options="[
                    ...Object.keys(presets).map(name => ({ value: name, label: name })),
                    { value: 'Custom', label: optionLabel('custom') },
                  ]"
                  @change="draft.measurements = [blankObservation(sources[0]!)]"
              /></label>
              <label class="cable-label"
                >Observed time with time zone<input v-model="draft.observedAt" class="cable-field" required
              /></label>
              <label class="cable-label"
                >Tester model and firmware<input v-model="draft.tester" class="cable-field"
              /></label>
              <CableComponentPicker
                v-model="draft.testerId"
                :item-id="item.id"
                label="Tester item"
                snapshot=""
                :required="false"
              />
              <label class="cable-label"
                >Setup, target and orientation<input
                  v-model="draft.conditions"
                  class="cable-field"
                  :required="draft.method !== 'Documented claim'"
              /></label>
              <label class="cable-label">Citation<input v-model="draft.citation" class="cable-field" /></label>
              <label class="cable-label"
                >Evidence attachment<FormSelect
                  v-model="draft.attachmentId"
                  class="border-foreground/70"
                  :options="[
                    { value: null, label: 'None' },
                    ...attachments.map(a => ({ value: a.id, label: a.title || a.path })),
                  ]"
              /></label>
              <label class="cable-label"
                >Upload evidence to item<input
                  class="cable-field py-1.5"
                  type="file"
                  accept="image/*,application/pdf"
                  @change="upload"
              /></label>
            </div>
            <p class="text-sm text-muted-foreground">Uploads remain on the item if you cancel this test.</p>
            <label class="cable-label">Raw readout<textarea v-model="draft.rawText" class="cable-field" /></label>
            <fieldset v-for="(o, i) in draft.measurements" :key="i" class="min-w-0 space-y-3 rounded-md border p-3">
              <legend class="px-1 font-semibold">Measurement {{ i + 1 }}</legend>
              <p v-if="o.source === 'marker'" class="text-sm text-muted-foreground">
                Marker declarations do not verify throughput or performance under load.
              </p>
              <div :class="grid">
                <label class="cable-label"
                  >Evidence source<FormSelect
                    v-model="o.source"
                    class="border-foreground/70"
                    :disabled="!!draft.correctsId"
                    :options="sources.map(source => ({ value: source, label: optionLabel(source) }))"
                    @change="draft.measurements[i] = blankObservation(o.source)"
                /></label>
                <label class="cable-label"
                  >Property<FormSelect
                    v-model="o.property"
                    class="border-foreground/70"
                    required
                    :disabled="!!draft.correctsId"
                    :options="[
                      { value: '', label: 'Choose a property' },
                      ...choices(o).map(p => ({ value: p.key, label: propertyLabel(p.key, catalog.properties) })),
                    ]"
                    @change="selectValue(o, definition(o))"
                /></label>
              </div>
              <fieldset :disabled="!!draft.correctsId" :class="grid">
                <label class="cable-label"
                  >Tested path<FormSelect
                    v-model="o.pathId"
                    class="border-foreground/70"
                    :options="[
                      { value: null, label: 'Whole item or endpoint' },
                      ...profile.paths.map(p => ({ value: p.id, label: `${end(p.from)} → ${end(p.to)} ${p.mapping}` })),
                    ]"
                    @change="resetPath(o)"
                /></label>
                <label v-if="!o.pathId" class="cable-label"
                  >Tested endpoint<FormSelect
                    v-model="o.endpointId"
                    class="border-foreground/70"
                    :options="[
                      { value: null, label: 'Whole item' },
                      ...profile.endpoints.map(e => ({ value: e.id, label: e.label })),
                    ]"
                /></label>
                <label v-if="profile.configurations.length" class="cable-label"
                  >Installed configuration<FormSelect
                    v-model="o.configurationId"
                    class="border-foreground/70"
                    :disabled="!!path(o)?.configurationId"
                    :options="[
                      { value: null, label: 'None' },
                      ...profile.configurations.map(c => ({ value: c.id, label: c.label })),
                    ]"
                /></label>
                <label v-if="path(o)?.channels.length" class="cable-label"
                  >Channel<FormSelect
                    v-model="o.channelId"
                    class="border-foreground/70"
                    :options="[
                      { value: null, label: 'Entire path' },
                      ...(path(o)?.channels ?? []).map(ch => ({ value: ch.id, label: `${ch.signal} ${ch.mapping}` })),
                    ]"
                /></label>
              </fieldset>
              <div :class="grid">
                <label class="cable-label"
                  >Support<FormSelect
                    v-model="o.status"
                    class="border-foreground/70"
                    :options="
                      ['unknown', 'supported', 'explicitly_unsupported', 'not_applicable'].map(v => ({
                        value: v,
                        label: optionLabel(v),
                      }))
                    "
                    @change="selectValue(o, definition(o))"
                /></label>
                <template v-if="['supported', 'explicitly_unsupported'].includes(o.status)">
                  <label v-if="definition(o)?.kind === 'number'" class="cable-label"
                    >Value ({{ o.unit }})<input
                      class="cable-field"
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
                  <label v-else-if="definition(o)?.kind === 'boolean'" class="cable-label"
                    >Value<FormSelect
                      v-model="o.boolValue"
                      class="border-foreground/70"
                      required
                      :options="[
                        { value: true, label: 'Yes' },
                        { value: false, label: 'No' },
                      ]"
                  /></label>
                  <label v-else-if="o.property === 'marker.state'" class="cable-label"
                    >Read result<FormSelect
                      v-model="o.keyValue"
                      class="border-foreground/70"
                      required
                      :options="
                        (knownKeys['marker.state'] ?? []).map(v => ({
                          value: v,
                          label: optionLabel(v),
                        }))
                      "
                  /></label>
                  <CableKeyChoice
                    v-else-if="knownKeys[o.property]"
                    :key="o.property"
                    v-model="o.keyValue"
                    :label="$t('cables.ui.value')"
                    :known="knownKeys[o.property]!"
                  />
                  <label v-else-if="definition(o)?.kind === 'key'" class="cable-label"
                    >Value<input v-model="o.keyValue" class="cable-field" required
                  /></label>
                  <label v-else-if="definition(o)?.kind === 'set'" class="cable-label"
                    >Values, comma separated<input
                      class="cable-field"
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
                    <label class="cable-label"
                      >Width (px)<input
                        v-model.number="o.mode.width"
                        class="cable-field"
                        type="number"
                        min="1"
                        required
                    /></label>
                    <label class="cable-label"
                      >Height (px)<input
                        v-model.number="o.mode.height"
                        class="cable-field"
                        type="number"
                        min="1"
                        required
                    /></label>
                    <label class="cable-label"
                      >Refresh (mHz)<input
                        v-model.number="o.mode.refreshMhz"
                        class="cable-field"
                        type="number"
                        min="1"
                        required
                    /></label>
                    <label class="cable-label"
                      >Depth (bits)<input
                        class="cable-field"
                        type="number"
                        min="1"
                        :value="o.mode.depthBits"
                        @input="o.mode.depthBits = Number(($event.target as HTMLInputElement).value) || null"
                    /></label>
                    <label class="cable-label">HDR<input v-model="o.mode.hdr" class="cable-field" /></label>
                    <label class="cable-label">Chroma<input v-model="o.mode.chroma" class="cable-field" /></label>
                  </template>
                  <template v-if="o.range">
                    <label class="cable-label"
                      >Minimum ({{ o.unit }})<input
                        v-model.number="o.range.lower"
                        class="cable-field"
                        type="number"
                        required
                    /></label>
                    <label class="cable-label"><Checkbox v-model="o.range.lowerInclusive" /> Include minimum</label>
                    <label class="cable-label"
                      >Maximum ({{ o.unit }})<input
                        v-model.number="o.range.upper"
                        class="cable-field"
                        type="number"
                        required
                    /></label>
                    <label class="cable-label"><Checkbox v-model="o.range.upperInclusive" /> Include maximum</label>
                  </template>
                </template>
                <label class="cable-label"
                  >Outcome<FormSelect
                    v-model="o.outcome"
                    class="border-foreground/70"
                    :options="
                      ['not_attempted', 'inconclusive', 'error', 'pass', 'fail'].map(v => ({
                        value: v,
                        label: optionLabel(v),
                      }))
                    "
                /></label>
                <label class="cable-label">Limitations and notes<input v-model="o.notes" class="cable-field" /></label>
              </div>
              <Button
                v-if="!draft.correctsId && draft.measurements.length > 1"
                variant="outline"
                class="border-foreground/70"
                type="button"
                @click="draft.measurements.splice(i, 1)"
              >
                Remove measurement
              </Button>
            </fieldset>
            <Button
              v-if="!draft.correctsId"
              type="button"
              variant="outline"
              class="border-foreground/70"
              @click="draft.measurements.push(blankObservation(sources[0]!))"
              >Add measurement</Button
            >
          </template>
          <div class="flex flex-wrap gap-2 border-t pt-3">
            <Button v-if="preview" type="button" variant="outline" class="border-foreground/70" @click="revise"
              >Revise</Button
            >
            <Button type="submit">{{ preview ? "Confirm test" : "Preview test" }}</Button>
            <Button
              type="button"
              variant="outline"
              class="border-foreground/70"
              @click="
                draft = undefined;
                preview = undefined;
              "
              >Cancel test</Button
            >
          </div>
        </fieldset>
      </form>
    </template>
  </section>
</template>
