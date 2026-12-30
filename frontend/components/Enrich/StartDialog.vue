<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import FormSelect from "~/components/Form/Select.vue";
  import { Checkbox } from "~/components/ui/checkbox";
  import { Button } from "~/components/ui/button";
  import {
    Dialog,
    DialogContent,
    DialogHeader,
    DialogTitle,
    DialogDescription,
    DialogFooter,
  } from "~/components/ui/dialog";
  import { DialogID, useDialog } from "~/components/ui/dialog-provider/utils";
  import type { AiSettings, Estimate, StartInput } from "~/lib/api/types/data-contracts";
  import { isOwner, problem, read } from "./shared";
  const { t } = useI18n();
  const { activeDialog, registerOpenDialogCallback, closeDialog } = useDialog();
  const { tenant, session, readOnly } = useGarageContext();
  const auth = useAuthContext();
  const api = useUserApi(null);
  const revalue = ref(false);
  const selection = ref<Pick<StartInput, "itemIds" | "explicit">>();
  const dry = ref(false),
    silent = ref(false),
    force = ref(false),
    busy = ref(false);
  const stage = ref(""),
    profile = ref(""),
    error = ref("");
  const settings = shallowRef<AiSettings>();
  const estimate = shallowRef<Estimate>();
  const profiles = computed(() => {
    const ai = settings.value;
    if (!ai) return [];
    let a = ai.assignments["enrich." + stage.value];
    if (!a || a.mode === "default") a = ai.assignments.enrich;
    if (!a || a.mode !== "assigned") return [];
    const ids = [a.profile, ...(a.alternatives ?? [])];
    return ai.profiles.filter(p => ids.includes(p.id));
  });
  const stageOptions = computed(() => [
    { value: "", label: t("enrich.no_override") },
    ...(estimate.value?.stages ?? []).map(value => ({ value, label: t("enrich.stage." + value) })),
  ]);
  const profileOptions = computed(() => [
    { value: "", label: t("enrich.default") },
    ...profiles.value.map(p => ({ value: p.id, label: p.name })),
  ]);
  const input = computed<StartInput | undefined>(
    () =>
      selection.value && {
        ...selection.value,
        dryRun: dry.value,
        silent: silent.value,
        force: force.value,
        stages: [],
        profiles: dry.value && stage.value && profile.value ? { [stage.value]: profile.value } : {},
      }
  );
  let controller: AbortController | undefined;
  const unregister = registerOpenDialogCallback(DialogID.Enrich, async params => {
    dry.value = silent.value = force.value = busy.value = false;
    stage.value = profile.value = error.value = "";
    settings.value = undefined;
    revalue.value = !!params.revalue;
    selection.value = { itemIds: params.itemIds, explicit: params.explicit };
    const id = tenant.value;
    if (!id) return;
    controller = new AbortController();
    const { signal } = controller;
    if (revalue.value) return;
    if ((await isOwner(api, id, auth.user?.id)) && !signal.aborted) {
      const response = await api.ai
        .forGroup(id, signal)
        .state()
        .catch(() => null);
      if (!signal.aborted && response && !response.error) settings.value = response.data.state.active;
    }
  });
  onBeforeUnmount(() => {
    unregister();
    controller?.abort();
  });
  watch([tenant, session], () => closeDialog(DialogID.Enrich));
  watch(activeDialog, id => {
    if (id !== DialogID.Enrich) {
      selection.value = undefined;
      controller?.abort();
    }
  });
  watch(input, async (body, _, cleanup) => {
    estimate.value = undefined;
    error.value = "";
    if (!body || !tenant.value) return;
    const request = new AbortController();
    cleanup(() => request.abort());
    try {
      if (revalue.value) {
        const preview = read(await api.enrich.revaluePreview(tenant.value, request.signal));
        if (request.signal.aborted) return;
        if (!preview.count || preview.blocked) {
          error.value = "enrich.revalue_unavailable";
          return;
        }
        estimate.value = preview.estimate;
        return;
      }
      const data = read(await api.enrich.estimate(tenant.value, body, request.signal));
      if (!request.signal.aborted) estimate.value = data;
    } catch (e) {
      if (!request.signal.aborted) error.value = problem(e);
    }
  });
  async function start() {
    if (!input.value || !tenant.value || !estimate.value || estimate.value.blocked || busy.value) return;
    const current = controller;
    busy.value = true;
    try {
      const batch = revalue.value
        ? read(await api.enrich.revalue(tenant.value, { dryRun: dry.value, silent: silent.value }, current?.signal))
        : read(await api.enrich.start(tenant.value, input.value));
      if (current?.signal.aborted) return;
      closeDialog(DialogID.Enrich);
      await navigateTo("/enrichment/" + batch.ID);
    } catch (e) {
      if (!current?.signal.aborted) error.value = problem(e);
    } finally {
      if (current === controller) busy.value = false;
    }
  }
</script>
<template>
  <Dialog :dialog-id="DialogID.Enrich">
    <DialogContent class="max-h-[92dvh] overflow-y-auto">
      <DialogHeader
        ><DialogTitle>{{ t(revalue ? "enrich.revalue_title" : "enrich.action") }}</DialogTitle>
        <DialogDescription>{{
          t(revalue ? "enrich.revalue_help" : selection?.explicit ? "enrich.picked" : "enrich.matching")
        }}</DialogDescription></DialogHeader
      >
      <div v-if="estimate" class="space-y-2 rounded-lg bg-muted p-4 text-sm" aria-live="polite">
        <p class="font-medium">{{ t("enrich.summary", { items: estimate.items, skipped: estimate.skipped }) }}</p>
        <p v-if="estimate.stages.length">
          {{ t("enrich.stages") }} · {{ estimate.stages.map(s => t("enrich.stage." + s)).join(", ") }}
        </p>
        <p v-if="estimate.unpriced.length">
          {{ t("enrich.unpriced") }} {{ estimate.unpriced.map(s => t("enrich.stage." + s)).join(", ") }}
        </p>
        <p v-if="estimate.unlimited">{{ t("enrich.unlimited") }}</p>
        <p v-else-if="estimate.ceilingMicros > 0">
          {{ t("enrich.limit", { amount: fmtMoney(estimate.ceilingMicros / 1000000, "USD") }) }}
        </p>
        <p v-if="estimate.blocked" role="alert">{{ t(problem(estimate.blocked)) }}</p>
        <NuxtLink
          v-if="settings && estimate.blocked"
          class="underline"
          to="/collection/ai"
          @click="closeDialog(DialogID.Enrich)"
          >{{ t("enrich.ai_settings") }}</NuxtLink
        >
      </div>
      <p v-else-if="!error" role="status">{{ t("global.loading") }}</p>
      <fieldset :disabled="busy" class="grid gap-2">
        <label class="flex min-h-9 items-center gap-2"
          ><input v-model="dry" type="radio" name="mode" :value="false" />{{ t("enrich.safe") }}</label
        >
        <label class="flex min-h-9 items-center gap-2"
          ><input v-model="dry" type="radio" name="mode" :value="true" />{{ t("enrich.dry") }}</label
        >
        <template v-if="dry && settings">
          <label class="grid gap-1"
            >{{ t("enrich.compare") }}
            <FormSelect
              v-model="stage"
              :aria-label="t('enrich.compare')"
              :options="stageOptions"
              @change="profile = ''"
            />
          </label>
          <label v-if="stage" class="grid gap-1"
            >{{ t("enrich.profile") }}
            <FormSelect v-model="profile" :aria-label="t('enrich.profile')" :options="profileOptions" />
          </label>
        </template>
        <label class="flex min-h-9 items-center gap-2 border-t pt-2"
          ><Checkbox v-model="silent" :aria-label="t('enrich.silent')" />{{ t("enrich.silent") }}</label
        >
        <label v-if="!revalue" class="flex min-h-9 items-center gap-2"
          ><Checkbox v-model="force" :aria-label="t('enrich.force')" />{{ t("enrich.force") }}</label
        >
      </fieldset>
      <p v-if="error" role="alert">{{ t(error) }}</p>
      <DialogFooter class="max-sm:gap-2"
        ><Button variant="outline" @click="closeDialog(DialogID.Enrich)">{{ t("global.cancel") }}</Button
        ><Button :disabled="busy || readOnly || !estimate || !!estimate.blocked" @click="start">{{
          t("enrich.start")
        }}</Button></DialogFooter
      >
    </DialogContent></Dialog
  >
</template>
