<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Button } from "@/components/ui/button";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import MdiLoading from "~icons/mdi/loading";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormTextArea from "~/components/Form/TextArea.vue";
  import type { CurrenciesCurrency, Group } from "~~/lib/api/types/data-contracts";
  import { fmtCurrencyAsync } from "~/composables/utils";

  definePageMeta({
    middleware: ["auth"],
  });

  const { t } = useI18n();

  useHead({ title: `HomeBox | ${t("collection.tabs.settings")}` });

  const api = useUserApi();
  const garageNavigation = useGarageNavigation();
  const { selectedCollection, load: reloadCollections } = useCollections();

  const loading = ref(true);
  const saving = ref(false);
  const error = ref<string | null>(null);

  const group = ref<Group | null>(null);
  const currencies = ref<CurrenciesCurrency[]>([]);
  const name = ref("");
  const currencyCode = ref("USD");
  const currencyExample = ref("$1,000.00");
  const garageEnabled = ref(false);
  const garageTimeZone = ref("UTC");
  const garageRemindersPaused = ref(true);
  const contactMessage = ref("");
  const contactDetails = ref("");

  const loadSettings = async () => {
    const collectionId = selectedCollection.value?.id;
    if (!collectionId) {
      loading.value = false;
      return;
    }

    loading.value = true;
    error.value = null;

    try {
      if (!currencies.value.length) {
        const respCurrencies = await api.group.currencies();
        if (respCurrencies.error) {
          toast.error(t("profile.toast.failed_get_currencies"));
        } else if (respCurrencies.data) {
          currencies.value = respCurrencies.data;
        }
      }

      const res = await api.group.get(collectionId);
      if (selectedCollection.value?.id !== collectionId) return;
      if (res.error || !res.data) {
        const msg = t("errors.api_failure") + String(res.error ?? "");
        error.value = msg;
        toast.error(msg);
        return;
      }

      group.value = res.data;
      name.value = res.data.name;
      currencyCode.value = res.data.currency;
      garageEnabled.value = res.data.garage?.enabled ?? false;
      garageTimeZone.value = res.data.garage?.timeZone ?? "UTC";
      garageRemindersPaused.value = res.data.garage?.remindersPaused ?? true;
      contactMessage.value = res.data.contactMessage;
      contactDetails.value = res.data.contactDetails;
    } catch (e) {
      const msg = (e as Error).message ?? String(e);
      error.value = msg;
      toast.error(msg);
    } finally {
      if (selectedCollection.value?.id === collectionId) loading.value = false;
    }
  };

  watch(
    () => selectedCollection.value?.id,
    () => {
      void loadSettings();
    },
    { immediate: true }
  );

  watch(
    currencyCode,
    async () => {
      if (!currencyCode.value) return;
      try {
        currencyExample.value = await fmtCurrencyAsync(1000, currencyCode.value, getLocaleCode());
      } catch {
        currencyExample.value = `${currencyCode.value} 1000`;
      }
    },
    { immediate: true }
  );

  const save = async () => {
    const collectionId = group.value?.id;
    if (!collectionId || selectedCollection.value?.id !== collectionId) return;

    saving.value = true;
    error.value = null;

    try {
      const res = await api.group.update(
        {
          name: name.value,
          currency: currencyCode.value,
          garage: {
            enabled: garageEnabled.value,
            timeZone: garageTimeZone.value.trim(),
            remindersPaused: garageRemindersPaused.value,
          },
          contactMessage: contactMessage.value,
          contactDetails: contactDetails.value,
        },
        collectionId
      );

      if (res.error || !res.data) {
        const body = res.data;
        const serverError = body && typeof body === "object" && "error" in body ? body.error : undefined;
        const msg =
          typeof serverError === "string" && serverError ? serverError : t("profile.toast.failed_update_group");
        error.value = msg;
        toast.error(msg);
        return;
      }

      if (selectedCollection.value?.id !== collectionId) return;
      group.value = res.data;
      setCurrency(res.data.currency);
      garageNavigation.setEnabled(collectionId, res.data.garage.enabled);
      toast.success(t("profile.toast.group_updated"));

      await reloadCollections();
    } catch (e) {
      const msg = (e as Error).message ?? String(e);
      error.value = msg;
      toast.error(msg);
    } finally {
      saving.value = false;
    }
  };
</script>

<template>
  <div class="space-y-4">
    <div v-if="loading" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
      {{ $t("global.loading") }}
    </div>

    <div v-else>
      <div v-if="!selectedCollection" class="rounded-md border bg-card p-4 text-sm text-muted-foreground">
        {{ $t("components.collection.selector.select_collection") }}
      </div>

      <div v-else class="space-y-4 rounded-md border bg-card p-4">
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
          <legend class="font-medium">{{ $t("garage.settings.title") }}</legend>
          <label class="flex items-center gap-2">
            <input v-model="garageEnabled" type="checkbox" />
            {{ $t("garage.settings.enable") }}
          </label>
          <p class="text-sm text-muted-foreground">{{ $t("garage.settings.visibility") }}</p>
          <FormTextField
            v-model="garageTimeZone"
            :label="$t('garage.settings.time_zone')"
            placeholder="America/Chicago"
          />
          <label class="flex items-center gap-2">
            <input v-model="garageRemindersPaused" type="checkbox" />
            {{ $t("garage.settings.pause_reminders") }}
          </label>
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

        <div class="mt-4">
          <Button v-write-guard variant="secondary" size="sm" :disabled="saving" @click="save">
            <MdiLoading v-if="saving" class="mr-2 inline-block animate-spin" />
            <span>{{ $t("profile.update_group") }}</span>
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>
