<script setup lang="ts">
  import { withReason } from "~/lib/request-error";
  import { Checkbox } from "~/components/ui/checkbox";
  import { useI18n } from "vue-i18n";
  import AppPageHeader from "~/components/App/PageHeader.vue";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "@/components/ui/button";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import MdiLoading from "~icons/mdi/loading";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import type { CurrenciesCurrency, Group } from "~~/lib/api/types/data-contracts";
  import { collectionRequestError } from "~/composables/use-collection-members";
  import { loadCurrencyDecimals } from "~/composables/utils";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  usePageTitle(() => t("collection.manage_collection"));

  const api = useUserApi();
  const garageNavigation = useGarageNavigation();
  const cableNavigation = useCableNavigation();
  const prefs = useViewPreferences();
  const { selectedCollection, load: reloadCollections } = useCollections();

  const loading = ref(true);
  const saving = ref(false);
  const error = ref<string | null>(null);
  const fieldErrors = ref<string[]>([]);

  const group = ref<Group | null>(null);
  const currencies = ref<CurrenciesCurrency[]>([]);
  const name = ref("");
  const currencyCode = ref("USD");
  const currencyExample = ref("$1,000.00");
  const cablesEnabled = ref(false);
  const garageEnabled = ref(false);
  const garageTimeZone = ref("");
  let zoneBaseline = "";
  const garageRemindersPaused = ref(true);
  const contactMessage = ref("");
  const contactDetails = ref("");

  function draft() {
    return {
      name: name.value,
      currency: currencyCode.value,
      cables: cablesEnabled.value,
      garage: garageEnabled.value,
      zone: garageTimeZone.value,
      reminders: garageRemindersPaused.value,
      message: contactMessage.value,
      details: contactDetails.value,
    };
  }

  function hydrate(saved: Group, submitted = draft()) {
    group.value = saved;
    const enabled = saved.garage?.enabled ?? false;
    const zone = saved.garage?.timeZone ?? "";
    zoneBaseline = !enabled && zone === "UTC" ? "" : zone;
    if (name.value === submitted.name) name.value = saved.name;
    if (currencyCode.value === submitted.currency) currencyCode.value = saved.currency;
    if (cablesEnabled.value === submitted.cables) cablesEnabled.value = saved.cablesEnabled ?? false;
    if (garageEnabled.value === submitted.garage) garageEnabled.value = enabled;
    if (garageTimeZone.value === submitted.zone) garageTimeZone.value = zoneBaseline;
    if (garageRemindersPaused.value === submitted.reminders)
      garageRemindersPaused.value = saved.garage?.remindersPaused ?? true;
    if (contactMessage.value === submitted.message) contactMessage.value = saved.contactMessage;
    if (contactDetails.value === submitted.details) contactDetails.value = saved.contactDetails;
  }

  let collectionScope = new AbortController();
  onScopeDispose(() => collectionScope.abort());

  const loadSettings = async (collectionId: string, signal: AbortSignal) => {
    try {
      if (!currencies.value.length) {
        const respCurrencies = await api.group.currencies();
        if (signal.aborted) return;
        if (respCurrencies.error) {
          toast.error(t("profile.toast.failed_get_currencies"));
        } else if (respCurrencies.data) {
          currencies.value = respCurrencies.data;
        }
      }

      const res = await api.group.get(collectionId, false, signal);
      if (signal.aborted) return;
      if (res.error || !res.data) {
        const msg = collectionRequestError(res, t("errors.api_failure"));
        error.value = msg;
        toast.error(msg);
        return;
      }

      hydrate(res.data);
    } catch (e) {
      if (signal.aborted) return;
      const msg = (e as Error).message ?? String(e);
      error.value = msg;
      toast.error(msg);
    } finally {
      if (!signal.aborted) loading.value = false;
    }
  };

  watch(
    () => prefs.value.collectionId,
    collectionId => {
      collectionScope.abort();
      collectionScope = new AbortController();
      group.value = null;
      saving.value = false;
      error.value = null;
      fieldErrors.value = [];
      loading.value = !!collectionId;
      if (collectionId) void loadSettings(collectionId, collectionScope.signal);
    },
    { immediate: true, flush: "sync" }
  );

  watch(
    currencyCode,
    async (code, _, onCleanup) => {
      if (!code) return;
      let stale = false;
      onCleanup(() => (stale = true));
      let example = `${code} 1000`;
      try {
        await loadCurrencyDecimals();
        example = fmtMoney(1000, code);
      } catch {
        // Keep the example readable if currency formatting fails.
      } finally {
        if (!stale) currencyExample.value = example;
      }
    },
    { immediate: true }
  );

  // The page has no such place until its settings are there.
  const route = useRoute();
  watch(
    () => !loading.value && !!group.value && route.hash === "#garage-reminders",
    async ready => {
      if (!ready) return;
      await nextTick();
      const target = document.getElementById("garage-reminders");
      target?.scrollIntoView({ block: "center" });
      target?.focus({ preventScroll: true });
    },
    { immediate: true }
  );

  const save = async () => {
    const collectionId = group.value?.id;
    if (saving.value || !collectionId || prefs.value.collectionId !== collectionId) return;

    const { signal } = collectionScope;
    const submitted = draft();
    const zone = submitted.zone.trim();
    saving.value = true;
    error.value = null;
    fieldErrors.value = [];

    try {
      const res = await api.group.update(
        {
          name: submitted.name,
          currency: submitted.currency,
          cablesEnabled: submitted.cables,
          garage: {
            enabled: submitted.garage,
            timeZone: zone || (zoneBaseline ? "" : undefined),
            remindersPaused: submitted.reminders,
          },
          contactMessage: submitted.message,
          contactDetails: submitted.details,
        },
        collectionId,
        signal
      );

      if (signal.aborted) return;
      if (res.error || !res.data) {
        const body = res.data as { error?: unknown; fields?: unknown } | undefined;
        if (body?.fields && typeof body.fields === "object") {
          fieldErrors.value = Object.values(body.fields).filter(
            (reason): reason is string => typeof reason === "string" && !!reason.trim()
          );
        }
        const summary = withReason(t("profile.toast.failed_update_group"), body);
        error.value = summary;
        toast.error(fieldErrors.value[0] ?? summary);
        return;
      }

      hydrate(res.data, submitted);
      setCurrency(res.data.currency);
      garageNavigation.setEnabled(collectionId, res.data.garage.enabled);
      cableNavigation.setEnabled(collectionId, res.data.cablesEnabled);
      toast.success(t("profile.toast.group_updated"));

      await reloadCollections();
    } catch (e) {
      if (signal.aborted) return;
      const msg = (e as Error).message ?? String(e);
      error.value = msg;
      toast.error(msg);
    } finally {
      if (!signal.aborted) saving.value = false;
    }
  };
</script>

<template>
  <div class="space-y-4">
    <AppPageHeader :level="2" :title="$t('collection.tabs.settings')" class="mb-0" />
    <div v-if="loading" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
      {{ $t("global.loading") }}
    </div>

    <div v-else>
      <div v-if="!selectedCollection" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
        {{ $t("components.collection.selector.select_collection") }}
      </div>

      <div v-else-if="group" class="space-y-4 rounded-md border bg-card p-4">
        <FormTextField v-model="name" :label="$t('global.name')" />

        <div>
          <Label for="currency"> {{ $t("profile.currency_format") }} </Label>
          <Select :model-value="currencyCode" @update:model-value="val => (currencyCode = String(val || ''))">
            <SelectTrigger id="currency">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="c in currencies" :key="c.code" :value="c.code">
                {{ c.name }}
              </SelectItem>
            </SelectContent>
          </Select>
          <p class="m-2 text-sm">{{ $t("profile.example") }}: {{ currencyExample }}</p>
        </div>

        <fieldset class="space-y-2">
          <legend class="font-medium">{{ $t("cables.settings.title") }}</legend>
          <label class="flex items-center gap-2">
            <Checkbox v-model="cablesEnabled" aria-describedby="cable-visibility" />
            {{ $t("cables.settings.enable") }}
          </label>
          <p id="cable-visibility" class="text-sm text-muted-foreground">{{ $t("cables.settings.visibility") }}</p>
        </fieldset>

        <fieldset class="space-y-2">
          <legend class="font-medium">{{ $t("garage.settings.title") }}</legend>
          <label class="flex items-center gap-2">
            <Checkbox v-model="garageEnabled" />
            {{ $t("garage.settings.enable") }}
          </label>
          <p class="text-sm text-muted-foreground">{{ $t("garage.settings.visibility") }}</p>
          <FormTextField
            v-model="garageTimeZone"
            :label="$t('garage.settings.time_zone')"
            :placeholder="$t('garage.reminders.server_time_zone')"
          />
          <label class="flex items-center gap-2">
            <Checkbox
              id="garage-reminders"
              :model-value="!garageRemindersPaused"
              aria-describedby="garage-reminders-help"
              @update:model-value="garageRemindersPaused = $event !== true"
            />
            {{ $t("garage.settings.send_reminders") }}
          </label>
          <p id="garage-reminders-help" class="text-sm text-muted-foreground">
            {{ $t("garage.settings.send_reminders_help") }}
          </p>
        </fieldset>

        <div class="space-y-2">
          <h3 class="font-medium">{{ $t("collection.contact.title") }}</h3>
          <p class="text-sm text-muted-foreground">{{ $t("collection.contact.description") }}</p>
          <FormTextArea
            v-model="contactMessage"
            :label="$t('collection.contact.message')"
            :placeholder="$t('collection.contact.message_placeholder')"
            :max-length="1000"
          />
          <FormTextArea
            v-model="contactDetails"
            :label="$t('collection.contact.details')"
            :placeholder="$t('collection.contact.details_placeholder')"
            :max-length="500"
          />
        </div>

        <div v-if="error" role="alert" class="text-sm text-destructive">
          <ul v-if="fieldErrors.length" class="list-disc pl-5">
            <li v-for="(reason, index) in fieldErrors" :key="index">{{ reason }}</li>
          </ul>
          <p v-else>{{ error }}</p>
        </div>

        <div class="mt-4">
          <Button v-write-guard size="sm" :disabled="saving" @click="save">
            <MdiLoading v-if="saving" class="mr-2 inline-block animate-spin" />
            <span>{{ $t("global.save") }}</span>
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>
