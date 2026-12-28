<template>
  <BaseModal :dialog-id="DialogID.CreateGroupInvite" :title="$t('collection.create_invite')" :hide-footer="true">
    <form class="flex min-w-0 flex-col gap-4" @submit.prevent="create">
      <FormTextField
        v-model="form.uses"
        :label="$t('collection.uses')"
        type="number"
        :min="1"
        :max="100"
        :step="1"
        :required="true"
      />

      <div class="flex w-full flex-col gap-1.5">
        <Label class="cursor-pointer">{{ $t("collection.expires_at") }}</Label>
        <VueDatePicker
          :key="dateOrderKey"
          v-model="form.expiresAt"
          :enable-time-picker="true"
          clearable
          :dark="isDark"
          :format="formatDateTime"
        />
      </div>

      <div class="mt-4 flex flex-row-reverse">
        <ButtonGroup>
          <Button :disabled="loading" type="submit">
            {{ $t("global.create") }}
          </Button>
        </ButtonGroup>
      </div>
    </form>
  </BaseModal>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import VueDatePicker from "@vuepic/vue-datepicker";
  import "@vuepic/vue-datepicker/dist/main.css";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { useDialog } from "~/components/ui/dialog-provider";
  import BaseModal from "@/components/App/CreateModal.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import { Button, ButtonGroup } from "~/components/ui/button";
  import { Label } from "~/components/ui/label";
  import { toast } from "@/components/ui/sonner";
  import { useUserApi } from "~/composables/use-api";
  import { darkThemes } from "~/lib/data/themes";
  import { formatLocale } from "~/lib/format-locale";

  const { t, locale } = useI18n();
  const { activeDialog, closeDialog } = useDialog();
  const api = useUserApi();

  const loading = ref(false);
  let dialogGeneration = 0;
  const form = reactive<{ uses: number; expiresAt: Date | null }>({
    uses: 1,
    expiresAt: defaultExpiry(),
  });

  const isDark = useIsThemeInList(darkThemes);

  const preferences = useViewPreferences();
  // The picker keeps the text it rendered, and loses the date behind it when only the
  // formatter changes, so a change of date order remounts it.
  const dateOrderKey = computed(() => {
    const pickerLocale = formatLocale(preferences.value.overrideFormatLocale || locale.value);
    return `${preferences.value.dateFormat} ${pickerLocale}`;
  });
  const formatDateTime = (date: Date | string | number) => fmtDate(date, "human", "datetime");

  function defaultExpiry(): Date {
    return new Date(Date.now() + 7 * 24 * 60 * 60 * 1000);
  }

  watch(
    () => activeDialog.value,
    active => {
      dialogGeneration++;
      if (active && active === DialogID.CreateGroupInvite) {
        form.uses = 1;
        form.expiresAt = defaultExpiry();
      }
    },
    { flush: "sync" }
  );
  onBeforeUnmount(() => dialogGeneration++);

  async function create() {
    if (loading.value) {
      return;
    }

    const parsedUses = Number(form.uses ?? 0);
    if (!Number.isInteger(parsedUses) || parsedUses < 1 || parsedUses > 100) {
      toast.error(t("components.collection.invite_create_modal.toast.invalid_uses"));
      return;
    }
    const uses = parsedUses;

    if (!form.expiresAt) {
      toast.error(t("components.collection.invite_create_modal.toast.invalid_expiry_missing"));
      return;
    }

    const now = new Date();
    const exp = new Date(form.expiresAt);
    if (!validDate(exp) || exp.getTime() <= now.getTime()) {
      toast.error(t("components.collection.invite_create_modal.toast.invalid_expiry_past"));
      return;
    }

    const expiresAtToSend: Date = exp;

    loading.value = true;
    const generation = dialogGeneration;

    try {
      const res = await api.group.createInvitation({
        expiresAt: expiresAtToSend,
        uses,
      });

      if (generation !== dialogGeneration || res.refused) return;
      if (res.error) {
        const body = res.data;
        const serverError = body && typeof body === "object" && "error" in body ? body.error : undefined;
        toast.error(
          typeof serverError === "string" && serverError
            ? serverError
            : `${t("errors.api_failure").trimEnd()} ${res.status}`
        );
        return;
      }

      const data = res.data ?? undefined;
      closeDialog(DialogID.CreateGroupInvite, data);
    } catch (e) {
      if (generation === dialogGeneration) toast.error((e as Error).message ?? String(e));
    } finally {
      loading.value = false;
    }
  }
</script>
