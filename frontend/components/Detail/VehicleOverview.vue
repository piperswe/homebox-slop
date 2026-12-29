<script setup lang="ts">
  import type { ItemDetailContext, VehicleIdentifiers } from "~/lib/api/types/data-contracts";
  import { GarageLifecycle } from "~/lib/api/types/data-contracts";
  import { Button } from "~/components/ui/button";
  import { useI18n } from "vue-i18n";
  import { usageDecimal } from "~/lib/garage-usage";
  import { vehicleKindName } from "~/lib/garage";

  const props = defineProps<{ context: ItemDetailContext; active: boolean }>();
  const { t, te, locale } = useI18n();
  const { readOnly } = useGarageContext();
  const detail = computed(() => props.context.garage);
  const kind = computed(() => vehicleKindName([], detail.value.kind, t, te));
  defineEmits<{ select: [tab: string] }>();
  const api = useUserApi();
  const identifiers = ref<VehicleIdentifiers>();
  const privateLoading = ref(false);
  const privateError = ref(false);
  const itemRoute = computed(() => "/item/" + detail.value.entityId);
  let request: AbortController | undefined;
  function clear() {
    request?.abort();
    identifiers.value = undefined;
    privateLoading.value = false;
    privateError.value = false;
  }
  watch([readOnly, () => props.active, () => detail.value], clear, { flush: "sync" });
  onScopeDispose(clear);
  async function reveal() {
    if (readOnly.value) return;
    clear();
    const current = new AbortController();
    request = current;
    privateLoading.value = true;
    const { groupId, entityId } = detail.value;
    const response = await api.garage.get(groupId, entityId, true, current.signal).catch(() => null);
    if (current.signal.aborted) return;
    privateLoading.value = false;
    if (
      !response ||
      response.error ||
      response.data.groupId !== groupId ||
      response.data.entityId !== entityId ||
      !response.data.profile?.identifiers
    ) {
      privateError.value = true;
      return;
    }
    identifiers.value = response.data.profile.identifiers;
  }
  const profileFields = ["market", "generation", "trim", "powertrain", "drivetrain", "paintCode"] as const;
  const capabilityFields = [
    "identifierFormat",
    "wheelLayout",
    "propulsion",
    "finalDrive",
    "suspension",
    "battery",
    "distanceUnit",
  ] as const;
</script>
<template>
  <section v-if="detail.profile" class="mb-4 space-y-4 rounded-lg border bg-card p-4 sm:p-5">
    <h2 class="text-lg font-semibold">
      {{ [detail.modelYear, detail.manufacturer, detail.model, kind].filter(Boolean).join(" · ") }}
    </h2>
    <div class="grid gap-3 lg:grid-cols-3">
      <button
        type="button"
        class="flex min-w-0 flex-col gap-1 rounded-lg border p-3 text-left hover:bg-muted"
        @click="$emit('select', 'usage')"
      >
        <span class="text-sm text-muted-foreground">{{ t("garage.usage.latest") }}</span>
        <span v-if="context.readingUnavailable">{{ t("garage.load_error") }}</span>
        <template v-else-if="context.latest">
          <strong class="text-xl"
            >{{ usageDecimal(context.latest.rawValue, locale) }}
            {{ t("garage.usage.units." + context.latest.unit) }}</strong
          >
          <span class="text-sm"
            >{{ fmtDate(context.latest.at.date) }} ·
            {{ t("garage.usage.sources." + context.latest.source, context.latest.source) }}</span
          >
          <span v-if="context.readingStale" class="text-sm">{{ t("garage.usage.stale") }}</span>
        </template>
        <span v-else>{{ t("detail_tabs.no_reading") }}</span>
      </button>
      <button
        type="button"
        class="flex min-w-0 flex-col gap-1 rounded-lg border p-3 text-left hover:bg-muted"
        @click="$emit('select', 'service')"
      >
        <span class="text-sm text-muted-foreground">{{ t("detail_tabs.next_service") }}</span>
        <span v-if="context.workUnavailable">{{ t("garage.load_error") }}</span>
        <template v-else-if="detail.enabled && detail.lifecycle === GarageLifecycle.Active">
          <span v-for="(work, index) in context.nextWork" :key="work.ruleId + index" class="break-words">
            <strong>{{ work.name }}</strong> · {{ t("garage.schedules.state." + work.state) }}
            <span v-if="work.due"> · {{ fmtDate(work.due) }}</span>
            <span v-if="work.remaining">
              ·
              {{ t("detail_tabs.remaining", { amount: usageDecimal(work.remaining, locale), unit: work.unit }) }}</span
            >
          </span>
          <span v-if="context.workLimited">{{ t("detail_tabs.limited") }}</span>
          <span v-else-if="!context.nextWork.length && context.workDeferred">{{ t("detail_tabs.deferred") }}</span>
          <span v-else-if="!context.nextWork.length">{{ t("detail_tabs.no_schedule") }}</span>
        </template>
        <span v-if="detail.pendingMaintenance">{{
          t("ownership.pending_maintenance", { count: detail.pendingMaintenance })
        }}</span>
      </button>
      <button
        type="button"
        class="flex min-w-0 flex-col gap-1 rounded-lg border p-3 text-left hover:bg-muted"
        @click="$emit('select', 'issues')"
      >
        <span class="text-sm text-muted-foreground">{{ t("garage.tabs.issues") }}</span>
        <strong>{{ t("garage.issues.open_count", detail.openIssues) }}</strong>
      </button>
    </div>
    <dl class="grid grid-cols-2 gap-2 text-sm">
      <template v-for="field in profileFields" :key="field">
        <dt v-if="detail.profile[field]" class="font-medium">{{ $t(`garage.fields.${field}`) }}</dt>
        <dd v-if="detail.profile[field]" class="break-words">{{ detail.profile[field] }}</dd>
      </template>
    </dl>
    <details class="rounded-md border p-3">
      <summary class="cursor-pointer font-medium">{{ $t("garage.configuration") }}</summary>
      <dl class="mt-3 grid grid-cols-2 gap-2 text-sm">
        <template v-for="field in capabilityFields" :key="field">
          <dt>{{ $t(`garage.fields.${field}`) }}</dt>
          <dd>
            {{ $t(`garage.options.${detail.profile.capabilities[field]}`, detail.profile.capabilities[field]) }}
          </dd>
        </template>
        <dt>{{ $t("garage.fields.registration") }}</dt>
        <dd>{{ $t(detail.profile.capabilities.registration ? "global.yes" : "global.no") }}</dd>
        <dt>{{ $t("garage.fields.ridingHours") }}</dt>
        <dd>{{ $t(detail.profile.capabilities.ridingHours ? "global.yes" : "global.no") }}</dd>
      </dl>
    </details>
    <p v-if="!detail.profile.editable" class="text-sm text-muted-foreground">{{ $t("garage.future_kind") }}</p>
    <p v-if="detail.lifecycle !== GarageLifecycle.Active" class="text-sm text-muted-foreground">
      {{ $t("garage.retired_pending", { count: detail.pendingMaintenance }) }}
      <NuxtLink :to="`${itemRoute}/maintenance`" class="underline">{{ $t("garage.review_work") }}</NuxtLink>
    </p>
    <Button variant="outline" :disabled="privateLoading" @click="identifiers ? (identifiers = undefined) : reveal()">
      {{ $t(identifiers ? "garage.hide_identifiers" : "garage.show_identifiers") }}
    </Button>
    <dl v-if="identifiers" class="grid grid-cols-2 gap-2 text-sm">
      <dt>{{ $t("garage.fields.vin") }}</dt>
      <dd class="break-words">{{ identifiers.vin || $t("garage.missing") }}</dd>
      <dt>{{ $t("garage.fields.frameNumber") }}</dt>
      <dd class="break-words">{{ identifiers.frameNumber || $t("garage.missing") }}</dd>
      <dt>{{ $t("garage.item_serial") }}</dt>
      <dd class="break-words">{{ identifiers.itemSerial || $t("garage.missing") }}</dd>
    </dl>

    <button
      v-if="detail.activity.length || context.activityUnavailable"
      class="flex w-full flex-wrap justify-between gap-2 border-t pt-3 text-left text-sm hover:underline"
      @click="$emit('select', 'more')"
    >
      <span class="font-medium">{{ t("garage.activity") }}</span>
      <span v-if="context.activityUnavailable">{{ t("garage.load_error") }}</span>
      <span v-for="event in detail.activity.slice(0, 1)" :key="event.at.toString()">
        {{ event.name || t("garage.events." + event.kind) }} ·
        <template v-if="fmtKnownDate(event)">{{ fmtKnownDate(event) }}</template>
        <template v-else>
          <template v-if="isRecordedDate(event)">{{ t("detail_tabs.recorded") }}</template>
          {{ fmtActivityDate(event, detail.timeZone) }}
        </template>
      </span>
    </button>
    <p v-if="privateError" role="alert">{{ $t("garage.load_error") }}</p>
  </section>
</template>
