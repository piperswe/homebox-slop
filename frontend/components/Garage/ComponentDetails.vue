<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { inputUsageDecimal } from "~/lib/garage-usage";
  import { Button } from "~/components/ui/button";
  import ComponentCompatibility from "~/components/Garage/ComponentCompatibility.vue";
  import { baseRoute } from "~/lib/api/base";
  import {
    GarageComponentOrigin as Origin,
    GarageDimension as Dimension,
    type ComponentInput,
    type ComponentView,
    type ComponentWork,
    type EntitySummary,
    type MountedUsageView,
  } from "~/lib/api/types/data-contracts";

  const props = defineProps<{
    tenant: string;
    itemId: string;
    component?: ComponentView;
    canWrite: boolean;
    mountedHistory: boolean;
  }>();
  const emit = defineEmits<{ saved: [] }>();
  const { t, locale } = useI18n();
  const api = useUserApi();
  const { tenant: selectedTenant, session, readOnly } = useGarageContext();
  const owner = session.value;
  const current = computed(
    () => !!owner && owner === session.value && props.tenant === selectedTenant.value && !readOnly.value
  );
  const profile = ref<ComponentInput>();
  const candidates = ref<EntitySummary[]>([]);
  const query = ref("");
  const error = ref("");
  const busy = ref(false);
  const measure = ref("");
  const dimension = ref(Dimension.Distance);
  const usage = ref<MountedUsageView>();
  const work = ref<ComponentWork[]>([]);
  const nextWork = ref<string | null>();
  const units: Record<Dimension, string[]> = {
    distance: ["mi", "km"],
    duration: ["h", "min"],
    cycles: ["cycles"],
    volume: ["L", "gal_us"],
  };

  function edit() {
    const value = props.component;
    profile.value = {
      requestKey: crypto.randomUUID(),
      expectedRevision: value?.revision ?? 0,
      kind: value?.kind ?? "part",
      origin: value?.origin ?? Origin.OriginUnknown,
      source: value?.source ?? "",
      confidence: value?.confidence ?? "unknown",
      originalHostId: value?.originalHostId,
      designatedHostId: value?.designatedHostId,
      priorUsage: value?.priorUsage.map(row => ({ ...row })) ?? [],
    };
  }

  watch([query, () => !!profile.value], async ([name, editing], _, cleanup) => {
    if (!editing || !current.value) return;
    let active = true;
    cleanup(() => {
      active = false;
    });
    const result = await api.items.getAll({ q: name, pageSize: 30, isLocation: false, live: 1 }, props.tenant);
    if (active && current.value && !result.error)
      candidates.value = result.data.items.filter(row => row.id !== props.itemId && row.quantity === 1);
  });

  async function save() {
    if (!profile.value || busy.value || !current.value || !props.canWrite) return;
    busy.value = true;
    error.value = "";
    try {
      const originalHostId =
        profile.value.origin === Origin.OriginFactory ? profile.value.originalHostId || undefined : undefined;
      const result = await api.garage.saveComponent(props.tenant, props.itemId, {
        ...profile.value,
        priorUsage: profile.value.priorUsage.map(row => ({
          ...row,
          value: inputUsageDecimal(row.value, locale.value),
        })),
        originalHostId,
        designatedHostId: profile.value.designatedHostId || undefined,
      });
      if (!current.value) return;
      if (!result.error) {
        profile.value = undefined;
        emit("saved");
      } else error.value = t("garage_parts.save_error");
    } finally {
      busy.value = false;
    }
  }

  async function readUsage() {
    if (!current.value) return;
    const result = await api.garage.componentUsage(
      props.tenant,
      props.itemId,
      dimension.value,
      units[dimension.value][0]!,
      measure.value.trim()
    );
    if (!current.value) return;
    if (!result.error) usage.value = result.data;
    else error.value = t("garage_parts.load_error");
  }

  async function readWork(cursor?: string | null) {
    if (!current.value) return;
    const result = await api.garage.componentWork(props.tenant, props.itemId, cursor);
    if (!current.value) return;
    if (result.error) error.value = t("garage_parts.load_error");
    else {
      work.value = cursor ? [...work.value, ...result.data.work] : result.data.work;
      nextWork.value = result.data.nextCursor;
    }
  }
</script>

<template>
  <div class="space-y-3 border-t pt-3">
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <div v-if="component" class="flex flex-wrap items-center gap-2 text-sm">
      <span>{{ t(`garage_parts.kind_${component.kind}`) }}</span>
      <span>{{ t(`garage_parts.origin_${component.origin}`) }}</span>
      <span v-if="component.source"
        >{{ component.source }} · {{ t(`garage_parts.confidence_${component.confidence}`) }}</span
      >
      <NuxtLink v-if="component.location" :to="baseRoute(`/location/${component.location.id}`)" class="underline">{{
        component.location.name
      }}</NuxtLink>
      <NuxtLink :to="baseRoute(`/item/${itemId}/edit`)" class="underline">{{
        t("garage_parts.move_storage")
      }}</NuxtLink>
    </div>
    <Button v-if="canWrite && !profile" type="button" size="sm" variant="outline" @click="edit">{{
      t(component ? "garage_parts.edit_profile" : "garage_parts.register_component")
    }}</Button>
    <form v-if="profile" class="grid gap-2 rounded border p-3" @submit.prevent="save">
      <fieldset :disabled="busy" class="grid gap-2 sm:grid-cols-2">
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.component_kind") }}
          <select v-model="profile.kind" class="rounded-md border bg-background p-2">
            <option v-for="kind in ['part', 'accessory', 'key']" :key="kind" :value="kind">
              {{ t(`garage_parts.kind_${kind}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.origin") }}
          <select v-model="profile.origin" class="rounded-md border bg-background p-2">
            <option v-for="origin in Object.values(Origin)" :key="origin" :value="origin">
              {{ t(`garage_parts.origin_${origin}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.confidence") }}
          <select v-model="profile.confidence" class="rounded-md border bg-background p-2">
            <option v-for="value in ['unknown', 'reported', 'confirmed']" :key="value" :value="value">
              {{ t(`garage_parts.confidence_${value}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.source")
          }}<input
            v-model="profile.source"
            :required="profile.confidence !== 'unknown'"
            class="rounded-md border bg-background p-2"
            maxlength="1000"
        /></label>
        <label class="grid gap-1 text-sm sm:col-span-2"
          >{{ t("garage_parts.find_inventory") }}<input v-model="query" class="rounded-md border bg-background p-2"
        /></label>
        <label v-if="profile.origin === Origin.OriginFactory" class="grid gap-1 text-sm"
          >{{ t("garage_parts.original_host") }}
          <select v-model="profile.originalHostId" class="rounded-md border bg-background p-2">
            <option :value="undefined">{{ t("service_log.choose") }}</option>
            <option
              v-if="profile.originalHostId && !candidates.some(item => item.id === profile?.originalHostId)"
              :value="profile.originalHostId"
            >
              {{ profile.originalHostId }}
            </option>
            <option v-for="item in candidates" :key="item.id" :value="item.id">{{ item.name }}</option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.designated_host") }}
          <select v-model="profile.designatedHostId" class="rounded-md border bg-background p-2">
            <option :value="undefined">{{ t("service_log.choose") }}</option>
            <option
              v-if="profile.designatedHostId && !candidates.some(item => item.id === profile?.designatedHostId)"
              :value="profile.designatedHostId"
            >
              {{ profile.designatedHostId }}
            </option>
            <option v-for="item in candidates" :key="item.id" :value="item.id">{{ item.name }}</option>
          </select>
        </label>
        <div
          v-for="(prior, index) in profile.priorUsage"
          :key="index"
          class="grid gap-2 rounded border p-2 sm:col-span-2 sm:grid-cols-2"
        >
          <label class="grid gap-1 text-sm"
            >{{ t("garage_parts.measure")
            }}<input v-model="prior.measure" class="rounded-md border bg-background p-2" required maxlength="80"
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ t("garage_parts.dimension") }}
            <select
              v-model="prior.dimension"
              class="rounded-md border bg-background p-2"
              @change="prior.unit = units[prior.dimension][0]!"
            >
              <option v-for="value in Object.values(Dimension)" :key="value" :value="value">
                {{ t(`garage_parts.dimension_${value}`) }}
              </option>
            </select>
          </label>
          <label class="grid gap-1 text-sm"
            >{{ t("garage_parts.prior_usage")
            }}<input v-model="prior.value" class="rounded-md border bg-background p-2" inputmode="decimal" required
          /></label>
          <label class="grid gap-1 text-sm"
            >{{ t("garage_parts.unit") }}
            <select v-model="prior.unit" class="rounded-md border bg-background p-2">
              <option v-for="value in units[prior.dimension]" :key="value" :value="value">{{ value }}</option>
            </select>
          </label>
          <label class="flex items-center gap-2 text-sm"
            ><input v-model="prior.complete" type="checkbox" />{{ t("garage_parts.complete_prior_usage") }}</label
          >
          <Button type="button" size="sm" variant="ghost" @click="profile.priorUsage.splice(index, 1)">{{
            t("garage_parts.clear_action")
          }}</Button>
        </div>
      </fieldset>
      <div class="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          :disabled="busy"
          @click="
            profile.priorUsage.push({
              complete: false,
              dimension: Dimension.Distance,
              measure: '',
              value: '',
              unit: 'mi',
            })
          "
          >{{ t("garage_parts.add_prior_usage") }}</Button
        >
        <Button type="submit" :disabled="busy">{{ t("global.save") }}</Button>
        <Button type="button" variant="ghost" :disabled="busy" @click="profile = undefined">{{
          t("global.cancel")
        }}</Button>
      </div>
    </form>
    <form v-if="mountedHistory" class="grid gap-2 rounded border p-3" @submit.prevent="readUsage">
      <div class="flex flex-wrap items-end gap-2">
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.dimension") }}
          <select v-model="dimension" class="rounded-md border bg-background p-2">
            <option v-for="value in Object.values(Dimension)" :key="value" :value="value">
              {{ t(`garage_parts.dimension_${value}`) }}
            </option>
          </select>
        </label>
        <label class="grid gap-1 text-sm"
          >{{ t("garage_parts.measure")
          }}<input v-model="measure" class="rounded-md border bg-background p-2" maxlength="80"
        /></label>
        <Button type="submit" size="sm" variant="outline">{{ t("garage_parts.mounted_usage") }}</Button>
      </div>
      <div v-if="usage" aria-live="polite" class="space-y-1 text-sm">
        <p>
          {{ t("garage_parts.mounted_usage") }} ·
          {{ usage.known != null ? `${usage.known} ${usage.unit}` : t("garage_parts.origin_unknown") }}
          <span class="text-muted-foreground">{{ t("garage_parts.usage_through", { date: usage.through.date }) }}</span>
        </p>
        <p>
          {{ t("garage_parts.prior_usage") }} ·
          {{ usage.prior ? `${usage.prior.value} ${usage.prior.unit}` : t("garage_parts.origin_unknown") }}
        </p>
        <ul v-if="usage.storedPeriods?.length" class="list-inside list-disc text-muted-foreground">
          <li v-for="(period, index) in usage.storedPeriods" :key="index">
            {{ t("garage_parts.usage_stored", { start: period.start.date, end: period.end.date }) }}
          </li>
        </ul>
        <ul v-if="usage.gapPeriods?.length" class="list-inside list-disc text-muted-foreground">
          <li v-for="(period, index) in usage.gapPeriods" :key="index">
            {{ t(`garage_parts.${period.reason}`) }}
            <span v-if="period.start && period.start.date !== period.end.date"
              >{{ period.start.date }} – {{ period.end.date }}</span
            >
            <span v-else-if="period.start">{{ period.end.date }}</span>
            <span v-else>{{ t("garage_parts.usage_through", { date: period.end.date }) }}</span>
          </li>
        </ul>
        <ul v-else-if="usage.gaps.length" class="list-inside list-disc text-muted-foreground">
          <li v-for="gap in usage.gaps" :key="gap">{{ t(`garage_parts.${gap}`) }}</li>
        </ul>
      </div>
    </form>
    <ComponentCompatibility v-if="component" :tenant="tenant" :part="itemId" :can-write="canWrite" />
    <details
      v-if="mountedHistory || component"
      class="space-y-2 rounded border p-3"
      @toggle="($event.target as HTMLDetailsElement).open && readWork()"
    >
      <summary class="cursor-pointer text-sm font-medium">{{ t("garage_parts.component_service") }}</summary>
      <ul class="divide-y text-sm">
        <li v-for="row in work" :key="row.id" class="flex flex-wrap justify-between gap-1 py-2">
          <NuxtLink :to="baseRoute(`/item/${row.hostId}/maintenance`)" class="underline">{{ row.title }}</NuxtLink>
          <span>{{ row.dateFrom }}{{ row.dateTo !== row.dateFrom ? ` – ${row.dateTo}` : "" }}</span>
        </li>
      </ul>
      <Button v-if="nextWork" type="button" size="sm" variant="outline" @click="readWork(nextWork)">{{
        t("garage_parts.later")
      }}</Button>
    </details>
  </div>
</template>
