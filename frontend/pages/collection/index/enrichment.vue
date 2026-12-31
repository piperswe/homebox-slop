<script setup lang="ts">
  import { DialogID, useDialog } from "~/components/ui/dialog-provider/utils";
  import { read } from "~/components/Enrich/shared";
  import type { RevaluePreview, SourcesSourceInfo } from "~/lib/api/types/data-contracts";
  import MoneyInput from "~/components/AI/MoneyInput.vue";
  import { fromMicros } from "~/lib/ai-settings";
  import { formatBytes } from "~/lib/format-bytes";
  import { formatLocale } from "~/lib/format-locale";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import FormSelect from "~/components/Form/Select.vue";
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Card } from "~/components/ui/card";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Switch } from "~/components/ui/switch";
  import EnrichLimitsCard from "~/components/Enrich/LimitsCard.vue";
  import { collectionMembersKey } from "~/composables/use-collection-members";
  import {
    settingsEditor,
    stages,
    search,
    reader,
    fileSources,
    listingSources,
    marketplaces,
    sourceStages,
    sizeCeilings,
  } from "~/lib/enrich-settings";

  definePageMeta({ middleware: ["auth"] });
  const { t, te, locale } = useI18n();
  const label = (key: string) => t("enrich_settings." + key);
  usePageTitle(() => label("title"));
  const { session, readOnly } = useGarageContext();
  const { selectedCollection } = useCollections();
  const tenant = computed(() => selectedCollection.value?.id);
  const auth = useAuthContext();
  const roster = inject(collectionMembersKey)!;
  const owner = computed(() => roster.members.value.some(m => m.id === auth.user?.id && m.role === "owner"));
  const api = useUserApi(null);
  const editor = shallowRef<ReturnType<typeof settingsEditor>>();
  const state = computed(() => editor.value?.state);
  const draft = computed(() => state.value?.draft);
  const spending = ref(false);
  const dirty = computed(() => editor.value?.dirty.value);
  const { openDialog } = useDialog();
  const stale = shallowRef<RevaluePreview>();
  const staleFailed = ref(false);
  watch([tenant, session, () => state.value?.baseline, dirty], async ([id], _, cleanup) => {
    stale.value = undefined;
    staleFailed.value = false;
    if (!id || !draft.value || dirty.value || !owner.value) return;
    const request = new AbortController();
    cleanup(() => request.abort());
    try {
      const result = read(await api.enrich.revaluePreview(id, request.signal));
      if (!request.signal.aborted) stale.value = result;
    } catch {
      if (!request.signal.aborted) staleFailed.value = true;
    }
  });
  function general() {
    if (!spending.value) return;
    spending.value = false;
    // The independent limits card may have saved a newer version.
    void editor.value?.load();
  }
  function leave() {
    editor.value = undefined;
    void navigateTo("/collection/tools", { replace: true });
  }
  watch(
    [tenant, session, owner, roster.loading],
    ([gid, user, allowed, loading], _, cleanup) => {
      editor.value = undefined;
      spending.value = false;
      if (!gid || !user || loading) return;
      if (!allowed) return leave();
      const controller = new AbortController();
      cleanup(() => controller.abort());
      editor.value = settingsEditor(api.enrich, gid, controller.signal, leave);
      void editor.value.load();
    },
    { immediate: true }
  );
  const groups = computed(() => {
    const catalog = state.value?.catalog ?? [];
    return [
      { id: "search", sources: catalog.filter(s => search.includes(s.name)) },
      { id: "reader", sources: catalog.filter(s => reader.includes(s.name)) },
      { id: "listings", sources: catalog.filter(s => listingSources.includes(s.name)) },
      { id: "files", sources: catalog.filter(s => fileSources.includes(s.name)) },
      {
        id: "lookups",
        sources: catalog.filter(
          s =>
            !search.includes(s.name) &&
            !reader.includes(s.name) &&
            !fileSources.includes(s.name) &&
            !listingSources.includes(s.name)
        ),
      },
    ];
  });
  function name(id: string) {
    return te("enrich_settings.names." + id) ? label("names." + id) : id;
  }
  function disclosure(src: SourcesSourceInfo) {
    return te("enrich_settings.disclosure." + src.name)
      ? label("disclosure." + src.name)
      : t("enrich_settings.sends", {
          name: src.name,
          data: src.receives.join(", "),
        });
  }
  const moneyErrors = ref(0);
  provide("ai-money-errors", moneyErrors);
  function price(id: string) {
    const raw = draft.value?.sources[id]?.options?.price_micros;
    return raw === undefined ? undefined : Number(raw);
  }
  function setPrice(id: string, value: number | undefined) {
    const options = editor.value!.source(id).options;
    if (value === undefined) delete options.price_micros;
    else options.price_micros = String(value);
  }
  function stage(id: string, on: boolean) {
    const disabled = new Set(draft.value!.disabledStages);
    if (on) disabled.delete(id);
    else disabled.add(id);
    draft.value!.disabledStages = [...disabled];
  }
  function issue(field: string) {
    return state.value?.reason && state.value.field === field ? label(state.value.reason) : "";
  }
  const root = ref<HTMLElement>();
  async function save() {
    await editor.value?.save();
    await nextTick();
    root.value?.querySelector<HTMLElement>('[role="alert"]')?.scrollIntoView({ block: "center" });
  }
  const confirm = useConfirm();
  async function clearCache() {
    const current = editor.value;
    const { isCanceled } = await confirm.open({
      title: label("clear_cache"),
      message: label("cache_confirm"),
      tone: "destructive",
    });
    if (!isCanceled && current === editor.value && owner.value && !readOnly.value) await current?.clearCache();
  }
  function lines(e: Event) {
    return (e.target as HTMLTextAreaElement).value.split("\n");
  }
  function stored(src: SourcesSourceInfo) {
    return src.credentials.every(key => draft.value?.secretsSet.includes(key));
  }
  function storeKey(id: string, e: Event) {
    const input = Array.from((e.target as HTMLFormElement).querySelectorAll("input"));
    void editor.value?.secret(id, input);
  }
  watch(
    draft,
    () => {
      if (state.value) state.value.saved = false;
    },
    { deep: true, flush: "sync" }
  );
</script>
<template>
  <section v-if="owner && editor && state" ref="root" class="grid min-w-0 grid-cols-1 gap-4">
    <AppPageHeader
      :level="2"
      :title="label('title')"
      :back="{ to: '/collection/tools', label: t('collection.tabs.tools') }"
      class="mb-0"
    >
      <template #description>{{ label("summary") }}</template>
    </AppPageHeader>
    <template v-if="draft">
      <div class="flex flex-wrap gap-2">
        <Button
          :variant="spending ? 'outline' : 'default'"
          :aria-pressed="!spending"
          :disabled="state.busy"
          @click="general"
          >{{ label("settings") }}</Button
        >
        <Button
          :variant="spending ? 'default' : 'outline'"
          :aria-pressed="spending"
          :disabled="dirty || moneyErrors > 0 || state.busy"
          @click="spending = true"
          >{{ t("enrichment.limits.title") }}</Button
        >
        <p v-if="dirty" class="self-center text-sm text-muted-foreground">
          {{ label("switch_help") }}
        </p>
      </div>
      <EnrichLimitsCard v-if="spending" />
      <fieldset v-else class="grid min-w-0 grid-cols-1 gap-4" :disabled="state.busy || readOnly">
        <Card class="grid gap-3 p-5">
          <h3>{{ label("stages") }}</h3>
          <p>{{ label("stage_help") }}</p>
          <div class="grid gap-x-8 sm:grid-cols-2">
            <div v-for="id in stages" :key="id" class="flex items-center justify-between gap-2 border-t py-3">
              <label class="flex items-center gap-2"
                ><Switch
                  :model-value="!draft.disabledStages.includes(id)"
                  :disabled="state.busy || readOnly"
                  @update:model-value="stage(id, $event)"
                />{{ label("stage." + id) }}</label
              >
              <NuxtLink
                :to="{ path: '/collection/ai', query: { stage: id } }"
                :aria-label="
                  t('enrich_settings.model_for', {
                    stage: label('stage.' + id),
                  })
                "
                class="text-sm underline"
                >{{ label("model") }}</NuxtLink
              >
            </div>
          </div>
          <p v-if="issue('stages')" role="alert">{{ issue("stages") }}</p>
        </Card>
        <Card class="grid gap-3 p-5">
          <h3>{{ label("limits") }}</h3>
          <div class="grid gap-4 md:grid-cols-3">
            <div v-for="field in ['parallelism', 'maxFileBytes', 'maxItemBytes'] as const" :key="field">
              <label
                >{{ label(field)
                }}<input
                  v-model.number="draft[field]"
                  type="number"
                  :min="1"
                  :max="field === 'parallelism' ? 8 : sizeCeilings[field]"
              /></label>
              <small v-if="field === 'parallelism'">{{ label("parallel_help") }}</small>
              <small v-else-if="Number.isSafeInteger(draft[field]) && draft[field] >= 0">{{
                formatBytes(draft[field], formatLocale(locale))
              }}</small>
              <p v-if="issue(field)" role="alert">{{ issue(field) }}</p>
            </div>
          </div>
        </Card>
        <Card v-for="group in groups" :key="group.id" class="grid grid-cols-1 gap-4 p-5">
          <h3>{{ label(group.id) }}</h3>
          <div v-if="group.id === 'search'">
            <label
              >{{ label("searchBackend")
              }}<FormSelect
                v-model="draft.searchBackend"
                class="max-w-xs"
                :options="search.map(value => ({ value, label: name(value) }))"
            /></label>
            <p>{{ label("search_help") }}</p>
            <p v-if="issue('searchBackend')" role="alert">
              {{ issue("searchBackend") }}
            </p>
          </div>
          <div
            v-for="src in group.sources"
            :key="src.name"
            :data-source="src.name"
            class="grid grid-cols-1 gap-2 border-t pt-4"
          >
            <label class="flex items-center gap-2 font-medium"
              ><Switch
                :model-value="!!draft.sources[src.name]?.enabled"
                :disabled="state.busy || readOnly || src.pricing === 'unavailable'"
                @update:model-value="editor.toggle(src.name, $event)"
              />{{ name(src.name) }}</label
            >
            <p class="text-sm text-muted-foreground">{{ disclosure(src) }}</p>
            <label v-if="src.name === 'ebay'"
              >{{ label("marketplace") }}
              <FormSelect
                class="max-w-xs"
                :model-value="draft.sources.ebay?.options?.marketplace ?? 'EBAY_US'"
                :options="marketplaces.map(value => ({ value, label: value }))"
                @update:model-value="editor.source(src.name).options.marketplace = String($event)"
              />
            </label>
            <fieldset
              v-if="draft.sources[src.name]?.enabled || group.id === 'listings'"
              :disabled="src.pricing === 'unavailable'"
              class="space-y-2"
            >
              <legend class="text-sm font-medium">{{ label("used_by") }}</legend>
              <div class="flex flex-wrap gap-x-5 gap-y-2">
                <label v-for="id in sourceStages(src.name)" :key="id" class="flex items-center gap-2">
                  <Checkbox
                    :model-value="!!draft.sources[src.name]?.stages?.includes(id)"
                    :disabled="state.busy || readOnly"
                    @update:model-value="editor.setStage(src.name, id, $event === true)"
                  />{{ label("stage." + id) }}
                </label>
              </div>
              <p
                v-if="
                  (group.id === 'search' || group.id === 'reader') &&
                  !draft.sources[src.name]!.stages.some(
                    id => id === 'documents' || id === 'drivers' || id === 'warranty'
                  )
                "
                class="text-sm text-muted-foreground"
              >
                {{
                  t("enrich_settings.unused_files", {
                    documents: label("stage.documents"),
                    drivers: label("stage.drivers"),
                    warranty: label("stage.warranty"),
                  })
                }}
              </p>
            </fieldset>
            <label v-if="src.pricing === 'per_call'" data-source-price class="max-w-xs">
              {{ label("price") }}
              <MoneyInput
                :model-value="price(src.name)"
                :placeholder="fromMicros(src.priceMicros)"
                @update:model-value="setPrice(src.name, $event)"
              />
            </label>
            <template v-if="src.name === 'browser_run'">
              <label
                >{{ label("account")
                }}<input
                  :value="draft.sources.browser_run?.options?.account_id"
                  @input="editor.source(src.name).options.account_id = ($event.target as HTMLInputElement).value"
              /></label>
              <p v-if="issue('account')" role="alert">{{ issue("account") }}</p>
            </template>
            <form
              v-if="src.needsSecret && (src.pricing !== 'unavailable' || src.name === 'ebay')"
              class="flex flex-wrap items-end gap-2"
              @submit.prevent="storeKey(src.name, $event)"
            >
              <div v-for="key in src.credentials" :key="key" class="min-w-0 flex-1 basis-60">
                <label :for="'secret-' + key">{{
                  src.credentials.length > 1
                    ? label(key)
                    : src.name === "browser_run"
                      ? label("token")
                      : src.name === "icecat"
                        ? label("icecat_user")
                        : t("enrich_settings.key", { name: name(src.name) })
                }}</label>
                <input
                  :id="'secret-' + key"
                  type="password"
                  autocomplete="new-password"
                  :required="src.credentials.length === 1"
                />
              </div>
              <span class="text-sm text-muted-foreground" role="status">{{
                label(stored(src) ? "stored" : "unset")
              }}</span>
              <Button type="submit" variant="outline">{{ label(stored(src) ? "replace" : "save_key") }}</Button>
              <Button v-if="stored(src)" type="button" variant="outline" @click="editor.secret(src.name)">{{
                label("remove")
              }}</Button>
            </form>
            <p v-if="issue(src.name)" role="alert">{{ issue(src.name) }}</p>
          </div>
          <template v-if="group.id === 'files'">
            <div v-for="field in ['trustedDomains', 'approvedArchives'] as const" :key="field">
              <label
                >{{ label(field) }}
                <textarea :value="draft[field].join('\n')" rows="3" @input="draft[field] = lines($event)" />
              </label>
              <p v-if="field === 'trustedDomains'" class="text-sm">{{ label("trusted_help") }}</p>
              <small>{{ label("archives_help") }}</small>
              <p v-if="issue(field)" role="alert">{{ issue(field) }}</p>
            </div>
          </template>
        </Card>
        <Card class="grid gap-3 p-5">
          <h3>
            <label for="conventions">{{ label("conventions") }}</label>
          </h3>
          <p>{{ label("conventions_help") }}</p>
          <textarea id="conventions" v-model="draft.conventions" rows="5" />
          <small>{{
            t("enrich_settings.count", {
              count: Array.from(draft.conventions).length,
            })
          }}</small>
          <p v-if="issue('conventions')" role="alert">
            {{ issue("conventions") }}
          </p>
          <label
            >{{ label("retiredFields")
            }}<textarea :value="draft.retiredFields.join('\n')" rows="3" @input="draft.retiredFields = lines($event)" />
          </label>
          <small>{{ label("retired_help") }}</small>
          <p v-if="issue('retiredFields')" role="alert">
            {{ issue("retiredFields") }}
          </p>
        </Card>
        <Card class="grid gap-3 p-5">
          <h3>{{ label("notifications") }}</h3>
          <div class="grid gap-4 sm:grid-cols-2">
            <div v-for="field in ['revaluationDays', 'warrantyLeadDays'] as const" :key="field">
              <label>{{ label(field) }}<input v-model.number="draft[field]" type="number" min="0" /></label>
              <p v-if="issue(field)" role="alert">{{ issue(field) }}</p>
            </div>
          </div>
          <div class="grid justify-items-start gap-2" data-testid="revalue">
            <Button
              variant="outline"
              :disabled="dirty || !stale?.count || !!stale.blocked || state.busy || readOnly"
              @click="openDialog(DialogID.Enrich, { params: { itemIds: [], explicit: false, revalue: true } })"
            >
              {{ t("enrich.revalue_count", stale?.count ?? 0) }}
            </Button>
            <p v-if="staleFailed" role="alert">{{ t("enrich.revalue_unavailable") }}</p>
            <p v-else-if="dirty">{{ t("enrich.revalue_save") }}</p>
            <p v-else-if="stale?.blocked">{{ t("enrich.revalue_unavailable") }}</p>
            <p v-else-if="stale?.capped">{{ t("enrich.revalue_cap") }}</p>
          </div>
          <p>
            {{ label("notify_help") }}
            <NuxtLink to="/collection/notifiers" class="underline">{{ label("notifiers") }}</NuxtLink>
          </p>
        </Card>
        <Card class="grid justify-items-start gap-3 p-5">
          <h3>{{ label("cache") }}</h3>
          <p>{{ label("cache_help") }}</p>
          <Button variant="outline" :disabled="state.busy || readOnly" @click="clearCache">{{
            label("clear_cache")
          }}</Button>
          <p v-if="state.removed !== undefined" role="status">
            {{ t("enrich_settings.cache_removed", { count: state.removed }) }}
          </p>
          <p v-if="issue('cache')" role="alert">{{ issue("cache") }}</p>
        </Card>
        <div
          class="sticky bottom-[var(--bottom-nav-height)] z-10 flex flex-wrap items-center gap-3 border-t bg-background py-3"
        >
          <Button :disabled="!dirty || moneyErrors > 0 || state.conflict || readOnly || state.busy" @click="save">{{
            label("save")
          }}</Button>
          <p v-if="state.saved" role="status">{{ label("saved") }}</p>
          <p v-if="readOnly" role="status">
            {{ t("enrichment.limits.offline") }}
          </p>
          <template v-if="state.conflict"
            ><p role="alert">{{ label("conflict") }}</p>
            <Button variant="outline" @click="editor.load()">{{ label("reload") }}</Button></template
          >
        </div>
      </fieldset>
    </template>
    <p v-if="issue('')" role="alert">{{ issue("") }}</p>
    <Button v-if="!draft && !state.busy" @click="editor.load()">{{ label("reload") }}</Button>
  </section>
</template>
<style scoped>
  h3 {
    @apply text-lg font-semibold;
  }
  [role="alert"] {
    @apply text-destructive;
  }
  [data-source-price] :deep(input),
  input,
  textarea {
    @apply mt-1 block w-full min-w-0 rounded-md border bg-background px-3 py-2;
  }
</style>
