<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiEmailOutline from "~icons/mdi/email-outline";
  import MdiArrowLeft from "~icons/mdi/arrow-left";
  import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import FormTextField from "~/components/Form/TextField.vue";

  const { t } = useI18n();

  usePageTitle(() => t("index.forgot_password_title"));

  definePageMeta({
    layout: "signed-out",
  });

  const api = usePublicApi();

  const email = ref("");
  const loading = ref(false);
  const submitted = ref(false);

  async function submit() {
    loading.value = true;
    const { error, networkError } = await api.forgotPassword(email.value.trim());
    loading.value = false;

    if (error) {
      // Server deliberately collapses configuration state and missing-account
      // cases into the same 204 — see HandleForgotPassword. So real errors
      // here are limited to rate limiting (429), demo mode (403), or network
      // failures, none of which we want to detail to an unauthenticated user.
      if (!networkError) toast.error(t("index.toast.forgot_password_failed"));
      return;
    }

    submitted.value = true;
  }
</script>

<template>
  <Card class="sm:w-[500px]">
    <CardHeader>
      <CardTitle as="h1" class="flex items-center gap-2">
        <MdiEmailOutline class="size-6" />
        {{ $t("index.forgot_password_title") }}
      </CardTitle>
    </CardHeader>

    <CardContent>
      <template v-if="submitted">
        <p class="text-sm">{{ $t("index.forgot_password_check_email") }}</p>
      </template>
      <template v-else>
        <p class="mb-4 text-sm text-muted-foreground">{{ $t("index.forgot_password_subtitle") }}</p>
        <form id="forgot-password-form" @submit.prevent="submit">
          <FormTextField
            id="forgot-email"
            v-model="email"
            :label="$t('global.email')"
            type="email"
            name="email"
            autocomplete="username"
            :required="true"
          />
        </form>
      </template>
    </CardContent>

    <CardFooter class="flex flex-col gap-2">
      <Button v-if="!submitted" form="forgot-password-form" type="submit" class="w-full" :disabled="loading || !email">
        {{ $t("index.forgot_password_send") }}
      </Button>
      <NuxtLink to="/" class="text-sm text-muted-foreground hover:underline">
        <span class="inline-flex items-center gap-1">
          <MdiArrowLeft class="size-4" aria-hidden="true" />
          {{ $t("index.back_to_login") }}
        </span>
      </NuxtLink>
    </CardFooter>
  </Card>
</template>
