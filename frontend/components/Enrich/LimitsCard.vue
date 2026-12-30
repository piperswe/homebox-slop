<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { Button } from "~/components/ui/button";
  import { Card } from "~/components/ui/card";
  import type { EnrichSettings } from "~/lib/api/types/data-contracts";

  // The four ceilings, smallest scope first. The server requires each one
  // that is set to be no higher than the next one that is set.
  const ceilings = [
    { key: "perItemMicros", label: "enrichment.limits.per_item" },
    { key: "perBatchMicros", label: "enrichment.limits.per_batch" },
    { key: "dailyMicros", label: "enrichment.limits.per_day" },
    { key: "monthlyMicros", label: "enrichment.limits.per_month" },
  ] as const;
  type CeilingKey = (typeof ceilings)[number]["key"];
  const MICROS = 1_000_000;

  const { t } = useI18n();
  const { tenant, session, readOnly } = useGarageContext();
  const api = useUserApi(null);
  const settings = ref<EnrichSettings>();
  const text = reactive<Record<CeilingKey, string>>({
    perItemMicros: "",
    perBatchMicros: "",
    dailyMicros: "",
    monthlyMicros: "",
  });
  const busy = ref(false);
  const error = ref("");
  const notice = ref("");
  // Someone who may not read the settings is shown nothing at all.
  const hidden = ref(false);
  let controller: AbortController | undefined;

  function shown(micros: number) {
    return String(micros / MICROS);
  }
  /** Whole micros for a typed amount, or undefined when it is not an amount. */
  function parsed(key: CeilingKey) {
    const raw = String(text[key] ?? "").trim();
    if (raw === "") return 0;
    const amount = Number(raw);
    if (!Number.isFinite(amount) || amount < 0) return undefined;
    const micros = Math.round(amount * MICROS);
    return Number.isSafeInteger(micros) ? micros : undefined;
  }
  function show(next: EnrichSettings) {
    settings.value = next;
    for (const c of ceilings) text[c.key] = shown(next[c.key]);
  }
  const dirty = computed(() => !!settings.value && ceilings.some(c => parsed(c.key) !== settings.value![c.key]));

  /** The first rule the typed amounts break, as a sentence, or "". */
  function problem() {
    let lower: (typeof ceilings)[number] | undefined;
    for (const c of ceilings) {
      const micros = parsed(c.key);
      if (micros === undefined) return t("enrichment.limits.invalid_amount", { field: t(c.label) });
      if (micros === 0) continue;
      if (lower && parsed(lower.key)! > micros)
        return t("enrichment.limits.invalid_order", { lower: t(lower.label), upper: t(c.label) });
      lower = c;
    }
    return "";
  }

  async function load(gid: string, signal: AbortSignal) {
    const res = await api.enrich.settings(gid, signal);
    if (signal.aborted) return;
    if (res.status === 403) {
      hidden.value = true;
      return;
    }
    if (res.error || res.fromCache) throw new Error(t("enrichment.limits.failed"));
    show(res.data);
  }
  async function run(fn: (gid: string, signal: AbortSignal) => Promise<void>) {
    const gid = tenant.value;
    const signal = controller?.signal;
    if (!gid || !signal || busy.value) return;
    busy.value = true;
    error.value = "";
    notice.value = "";
    try {
      await fn(gid, signal);
    } catch (e) {
      if (!signal.aborted) error.value = e instanceof Error ? e.message : t("enrichment.limits.failed");
    } finally {
      if (!signal.aborted) busy.value = false;
    }
  }
  function save() {
    return run(async (gid, signal) => {
      const current = settings.value;
      if (!current) return;
      const invalid = problem();
      if (invalid) throw new Error(invalid);
      // Everything the card does not edit goes back exactly as it was read.
      const body: EnrichSettings = { ...current };
      for (const c of ceilings) body[c.key] = parsed(c.key)!;
      const res = await api.enrich.saveSettings(gid, body, signal);
      if (signal.aborted) return;
      if (res.status === 409) {
        await load(gid, signal);
        throw new Error(t("enrichment.limits.conflict"));
      }
      if (res.status === 422) throw new Error(t("enrichment.limits.rejected"));
      if (res.error) throw new Error(t("enrichment.limits.failed"));
      show(res.data);
      notice.value = t("enrichment.limits.saved");
    });
  }

  watch(
    [tenant, session],
    ([gid, user]) => {
      controller?.abort();
      controller = undefined;
      busy.value = false;
      hidden.value = false;
      settings.value = undefined;
      error.value = "";
      notice.value = "";
      if (!gid || !user) return;
      controller = new AbortController();
      void run(load);
    },
    { immediate: true }
  );
  onBeforeUnmount(() => controller?.abort());
</script>

<template>
  <Card v-if="tenant && !hidden" data-enrich-limits class="grid gap-4 p-4 md:p-6">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="max-w-2xl">
        <h3 class="text-lg font-semibold">{{ t("enrichment.limits.title") }}</h3>
        <p>{{ t("enrichment.limits.summary") }}</p>
      </div>
      <Button v-if="!settings" variant="outline" size="sm" :disabled="busy" @click="run(load)">{{
        t("enrichment.limits.reload")
      }}</Button>
    </div>
    <form v-if="settings" class="grid gap-4" novalidate @submit.prevent="save">
      <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <label v-for="c in ceilings" :key="c.key">
          {{ t(c.label) }}
          <input
            v-model="text[c.key]"
            type="number"
            inputmode="decimal"
            min="0"
            step="0.01"
            :disabled="busy || readOnly"
            :data-enrich-limit="c.key"
          />
        </label>
      </div>
      <p class="text-sm text-muted-foreground">{{ t("enrichment.limits.order") }}</p>
      <div>
        <Button type="submit" variant="outline" :disabled="busy || readOnly || !dirty">{{
          t("enrichment.limits.save")
        }}</Button>
      </div>
    </form>
    <p v-if="error" class="text-destructive" role="alert">{{ error }}</p>
    <p v-else-if="busy || notice || readOnly" role="status">
      {{ busy ? t("enrichment.limits.working") : notice || t("enrichment.limits.offline") }}
    </p>
  </Card>
</template>
