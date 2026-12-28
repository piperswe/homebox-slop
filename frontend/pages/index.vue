<script setup lang="ts">
  import { clearOIDCReturn, rememberOIDCReturn } from "~/lib/oidc-return";
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import MdiGithub from "~icons/mdi/github";
  import MdiDiscord from "~icons/mdi/discord";
  import MdiFolder from "~icons/mdi/folder";
  import MdiAccount from "~icons/mdi/account";
  import MdiAccountPlus from "~icons/mdi/account-plus";
  import MdiLogin from "~icons/mdi/login";
  import MdiArrowRight from "~icons/mdi/arrow-right";
  import MdiLock from "~icons/mdi/lock";
  import MdiMastodon from "~icons/mdi/mastodon";
  import MdiFingerprint from "~icons/mdi/fingerprint";
  import MdiLoading from "~icons/mdi/loading";
  import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
  import { Button } from "@/components/ui/button";
  import LanguageSelector from "~/components/App/LanguageSelector.vue";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import AppLogo from "~/components/App/Logo.vue";
  import FormTextField from "~/components/Form/TextField.vue";
  import FormPassword from "~/components/Form/Password.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import FoundItemCard from "~/components/App/FoundItemCard.vue";
  import OAuthConsentCard from "~/components/App/OAuthConsentCard.vue";
  import PasswordScore from "~/components/global/PasswordScore.vue";
  import { PASSWORD_MIN_LENGTH, PASSWORD_RULES } from "~/lib/passwords";
  import { contactTarget } from "~/lib/contact-target";
  import { endOfflineSession } from "~/composables/use-connectivity";
  import { PUBLIC_AUTH_STATUS_KEY } from "~/composables/use-auth-context";
  import { apiLog } from "~/lib/diagnostics/api-log";
  import type { OAuthRequestMeta } from "~/lib/api/public";
  import {
    getPasskeyCredential,
    isConditionalMediationAvailable,
    isPasskeyCancelled,
    isSafeOAuthRedirect,
    isWebAuthnSupported,
  } from "~/lib/webauthn";

  const { t, te } = useI18n();

  useHead({
    title: "HomeBox | " + t("index.title"),
  });

  definePageMeta({
    layout: "empty",
    middleware: [
      to => {
        const ctx = useAuthContext();
        // Keep users on / when handling an active MCP OAuth request or error.
        if (to.query.oauth_request || to.query.oauth_error) {
          return;
        }
        if (typeof to.query.oidc_error === "string") clearOIDCReturn(useAppBase());
        if (ctx.isAuthorized()) {
          if (to.query.token) {
            return `/home?token=${encodeURIComponent(to.query.token as string)}`;
          }
          return "/home";
        } else {
          console.log("Logged out, clearing collectionId preference");
          // The session cookie may simply have expired; drop what it cached.
          void endOfflineSession();
          const prefs = useViewPreferences();
          if (prefs.value.collectionId) {
            prefs.value.collectionId = null;
          }
        }
      },
    ],
  });

  const ctx = useAuthContext();
  const api = usePublicApi();
  const route = useRoute();
  const router = useRouter();

  // Explicit state machine for OAuth + login screen transitions.
  // Initialize synchronously from route.query so status resolving before
  // onMounted cannot fire OIDC auto-redirect on oauth_request/oauth_error/oidc_error.
  type PageMode = "loading" | "login" | "consent" | "switching" | "error";
  const initialOAuthHandle = typeof route.query.oauth_request === "string" ? route.query.oauth_request : "";
  const initialOAuthError = typeof route.query.oauth_error === "string" && route.query.oauth_error !== "";
  const initialOidcError = typeof route.query.oidc_error === "string" && route.query.oidc_error.startsWith("oidc_");
  const initialPageMode: PageMode = initialOAuthError ? "error" : initialOAuthHandle ? "loading" : "login";
  const pageMode = ref<PageMode>(initialPageMode);
  const oauthErrorMessage = ref("");
  const oauthMeta = ref<OAuthRequestMeta | null>(null);
  const oauthBusy = ref(false);
  const oauthGeneration = ref(0);
  let pageDisposed = false;

  // Persistent flag preventing OIDC auto-redirect after errors or deliberate
  // account switching even after mode returns to "login".
  const switchIntentKey = "homebox:oauth-switch-account";
  function hasSwitchIntent(handle: string) {
    try {
      return Boolean(handle && sessionStorage.getItem(switchIntentKey) === handle);
    } catch {
      return false;
    }
  }
  function rememberSwitchIntent(handle: string) {
    try {
      if (handle) sessionStorage.setItem(switchIntentKey, handle);
      else sessionStorage.removeItem(switchIntentKey);
    } catch {
      // The current page still suppresses automatic redirects if storage is blocked.
    }
  }
  const suppressOidcAutoRedirect = ref(initialOAuthError || initialOidcError || hasSwitchIntent(initialOAuthHandle));

  // Serializes all session-producing submissions (password, explicit passkey,
  // and Conditional UI finish) so competing Set-Cookie responses cannot race.
  const authCommitInFlight = ref(false);
  const passkeyLoading = ref(false);
  const webAuthnSupported = ref(false);
  const [registerForm, toggleLogin] = useToggle();

  const oauthHandle = computed(() => (typeof route.query.oauth_request === "string" ? route.query.oauth_request : ""));
  const hasOAuthContext = computed(() => Boolean(oauthHandle.value || route.query.oauth_error));

  const oidcError = ref<string | null>(initialOidcError ? (route.query.oidc_error as string) : null);
  const shownErrorMessage = ref(initialOAuthError || initialOidcError);

  const { data: status } = useAsyncData(PUBLIC_AUTH_STATUS_KEY, async () => {
    const { data, error } = await api.status();
    if (error) return null;

    if (data.demo) {
      username.value = "demo@example.com";
      password.value = "demodemo";
    }
    return data;
  });

  whenever(status, status => {
    if (status?.demo) {
      email.value = "demo@example.com";
      loginPassword.value = "demodemo";
    }
  });

  const redirectTo = useState<string | null>("authRedirect");

  const { data: contact, status: contactStatus } = useAsyncData(
    async () => {
      if (hasOAuthContext.value) return null;
      const { data, error } = await api.contact(contactTarget(redirectTo.value));
      return error ? null : data;
    },
    { watch: [hasOAuthContext, redirectTo] }
  );

  const hasContact = computed(
    () =>
      pageMode.value === "login" && !hasOAuthContext.value && Boolean(contact.value?.message || contact.value?.details)
  );

  const canUsePasskeys = computed(() =>
    Boolean(
      status.value?.passkeys?.enabled &&
      status.value?.passkeys?.initialized &&
      status.value?.oidc?.allowLocal !== false &&
      webAuthnSupported.value
    )
  );

  // ---------------------------------------------------------------------------
  // Conditional UI lifecycle (single AbortController + generation + retry cap)

  let conditionalAbort: AbortController | null = null;
  let conditionalGen = 0;
  let conditionalRetries = 0;
  let conditionalRetryTimer: ReturnType<typeof setTimeout> | undefined;
  const maxConditionalRetries = 2;

  function stopConditionalUI() {
    conditionalGen++;
    clearTimeout(conditionalRetryTimer);
    conditionalRetryTimer = undefined;
    if (conditionalAbort) {
      conditionalAbort.abort();
      conditionalAbort = null;
    }
  }

  function scheduleConditionalRetry(myGen: number) {
    if (myGen !== conditionalGen || conditionalRetries >= maxConditionalRetries) return;
    conditionalRetries++;
    conditionalRetryTimer = setTimeout(() => {
      if (myGen === conditionalGen && pageMode.value === "login" && !registerForm.value) {
        void startConditionalUI(false);
      }
    }, 1000 * conditionalRetries);
  }

  async function startConditionalUI(resetRetries = true) {
    stopConditionalUI();
    if (resetRetries) conditionalRetries = 0;
    if (registerForm.value || pageMode.value !== "login" || authCommitInFlight.value || !canUsePasskeys.value) {
      return;
    }

    const myGen = conditionalGen;
    const available = await isConditionalMediationAvailable();
    if (myGen !== conditionalGen || !available || authCommitInFlight.value || pageMode.value !== "login") {
      return;
    }

    const controller = new AbortController();
    conditionalAbort = controller;

    try {
      const beginRes = await api.passkeyLoginBegin(controller.signal);
      if (myGen !== conditionalGen || controller.signal.aborted) return;
      if (beginRes.error || !beginRes.data) {
        if (beginRes.networkError || beginRes.status >= 500) scheduleConditionalRetry(myGen);
        return;
      }

      const credential = await getPasskeyCredential(beginRes.data.options, {
        mediation: "conditional",
        signal: controller.signal,
      });
      if (myGen !== conditionalGen || controller.signal.aborted || authCommitInFlight.value) {
        return;
      }

      // Claim commit lock before sending finish so no competing login runs.
      authCommitInFlight.value = true;
      passkeyLoading.value = true;
      let finishRes: Awaited<ReturnType<typeof ctx.loginWithPasskey>>;
      try {
        finishRes = await ctx.loginWithPasskey(
          api,
          beginRes.data.challengeId,
          credential,
          remember.value,
          controller.signal
        );
      } finally {
        authCommitInFlight.value = false;
        passkeyLoading.value = false;
      }

      if (myGen !== conditionalGen || controller.signal.aborted) return;
      if (finishRes.error) {
        toast.error(t("index.toast.passkey_failed"), { classes: { title: "login-error" } });
        scheduleConditionalRetry(myGen);
        return;
      }

      conditionalRetries = 0;
      await handleLoginSuccess();
    } catch (err) {
      // Explicit abort / superseded generation: never restart.
      if (myGen !== conditionalGen || controller.signal.aborted) {
        return;
      }
      // User cancellation (AbortError) or un-aborted NotAllowedError (e.g. 5-min
      // challenge timeout): only restart with bounded retry when un-aborted
      // NotAllowedError fires while still on the login screen.
      const errName = err && typeof err === "object" ? (err as { name?: string }).name : undefined;
      if (errName === "AbortError") {
        return;
      }
      if (isPasskeyCancelled(err) && pageMode.value !== "login") {
        return;
      }
      scheduleConditionalRetry(myGen);
    } finally {
      if (conditionalAbort === controller) {
        conditionalAbort = null;
      }
    }
  }

  // ---------------------------------------------------------------------------
  // OAuth request loading & actions

  function mapOAuthError(code: string): string {
    const key = `index.oauth.toast.${code}`;
    return te(key) || te(key, "en") ? t(key) : t("index.oauth.invalid_body");
  }

  async function loadOAuthRequest(handle: string, preserveSuppression = false) {
    const myGen = ++oauthGeneration.value;
    if (!preserveSuppression) suppressOidcAutoRedirect.value = hasSwitchIntent(handle);
    oauthBusy.value = false;
    stopConditionalUI();
    pageMode.value = "loading";
    registerForm.value = false;
    oauthErrorMessage.value = "";

    const { data, error } = await api.oauthRequest(handle);
    if (!isCurrentOAuth(myGen, handle)) return;

    if (error || !data || (data.sessionEmail && !data.consentNonce)) {
      oauthMeta.value = null;
      oauthErrorMessage.value = t("index.oauth.invalid_body");
      suppressOidcAutoRedirect.value = true;
      pageMode.value = "error";
      stopConditionalUI();
      return;
    }

    oauthMeta.value = data;
    if (data.sessionEmail) {
      pageMode.value = "consent";
      stopConditionalUI();
    } else {
      pageMode.value = "login";
      void startConditionalUI();
    }
  }

  function isCurrentOAuth(generation: number, handle: string) {
    return generation === oauthGeneration.value && handle === oauthHandle.value;
  }

  async function handleOAuthApprove(selectedScopes?: string[]) {
    const handle = oauthHandle.value;
    const generation = oauthGeneration.value;
    if (!handle || oauthBusy.value) return;
    const nonce = oauthMeta.value?.consentNonce;
    if (!nonce) {
      toast.error(t("index.oauth.toast.consent_failed"));
      await loadOAuthRequest(handle, true);
      return;
    }
    oauthBusy.value = true;
    try {
      const { data, error, response, networkError } = await api.oauthConsent(handle, nonce, selectedScopes);
      if (!isCurrentOAuth(generation, handle)) return;
      if (error || !data?.redirectUrl) {
        if (response?.status === 409) {
          toast.error(t("index.oauth.toast.account_mismatch"));
        } else if (response?.status === 401) {
          toast.error(t("index.oauth.toast.session_expired"));
        } else {
          toast.error(t("index.oauth.toast.consent_failed"));
        }
        // A consumed/expired request cannot be approved again. Re-read the
        // current request after a definite HTTP rejection, but keep retryable
        // transport failures on the existing card.
        if (!networkError && response?.status >= 400) await loadOAuthRequest(handle, true);
        return;
      }
      if (!isSafeOAuthRedirect(data.redirectUrl)) {
        toast.error(t("index.oauth.toast.consent_failed"));
        return;
      }
      window.location.assign(data.redirectUrl);
    } finally {
      if (isCurrentOAuth(generation, handle)) oauthBusy.value = false;
    }
  }

  async function handleOAuthDeny() {
    const handle = oauthHandle.value;
    const generation = oauthGeneration.value;
    if (!handle || oauthBusy.value) return;
    oauthBusy.value = true;
    try {
      const { data, error, response, networkError } = await api.oauthDeny(handle);
      if (!isCurrentOAuth(generation, handle)) return;
      if (error || !data?.redirectUrl || !isSafeOAuthRedirect(data.redirectUrl)) {
        toast.error(t("index.oauth.toast.deny_failed"));
        if (!networkError && response?.status >= 400) await loadOAuthRequest(handle, true);
        return;
      }
      window.location.assign(data.redirectUrl);
    } finally {
      if (isCurrentOAuth(generation, handle)) oauthBusy.value = false;
    }
  }

  async function handleOAuthSwitchAccount() {
    const handle = oauthHandle.value;
    const generation = oauthGeneration.value;
    const session = ctx.sessionVersion;
    if (!handle || oauthBusy.value || authCommitInFlight.value) return;
    oauthBusy.value = true;
    const previousMode = pageMode.value;
    suppressOidcAutoRedirect.value = true;
    rememberSwitchIntent(handle);
    pageMode.value = "switching";
    stopConditionalUI();
    try {
      const { error, status } = await api.logout();
      if (error && status !== 401) {
        if (!isCurrentOAuth(generation, handle)) return;
        pageMode.value = previousMode;
        toast.error(t("index.oauth.toast.switch_failed"), { id: "oauth-switch" });
        return;
      }
      if (ctx.sessionVersion !== session) return;
      const cleared = ctx.invalidateSession();
      apiLog.clear();
      await cleared;
      // A successful logout changes global authentication, but its delayed
      // completion must not replace a newer account or an unmounted page.
      if (ctx.sessionVersion !== session + 1 || pageDisposed) return;
      const prefs = useViewPreferences();
      if (prefs.value.collectionId) prefs.value.collectionId = null;
      if (isCurrentOAuth(generation, handle)) {
        await loadOAuthRequest(handle, true);
      } else if (oauthHandle.value) {
        await loadOAuthRequest(oauthHandle.value);
      }
    } finally {
      if (isCurrentOAuth(generation, handle)) oauthBusy.value = false;
    }
  }

  async function backToHome() {
    oauthGeneration.value++;
    oauthBusy.value = false;
    oauthErrorMessage.value = "";
    oauthMeta.value = null;
    if (hasSwitchIntent(oauthHandle.value)) rememberSwitchIntent("");
    if (ctx.isAuthorized()) {
      await navigateTo("/home");
      return;
    }
    await router.replace({ query: {} });
    pageMode.value = "login";
    void startConditionalUI();
  }

  // Only auto-redirect to OIDC from a settled unauthenticated login state.
  watch([status, contactStatus, pageMode, suppressOidcAutoRedirect], ([st, cStatus, mode, suppressed]) => {
    const contactSettled = hasOAuthContext.value || cStatus === "success" || cStatus === "error";
    if (
      mode === "login" &&
      !suppressed &&
      !authCommitInFlight.value &&
      st?.oidc?.enabled &&
      st?.oidc?.initialized &&
      st?.oidc?.autoRedirect &&
      contactSettled &&
      !hasContact.value &&
      !oidcError.value &&
      !shownErrorMessage.value
    ) {
      loginWithOIDC();
    }
  });

  function showOAuthError(code: string) {
    oauthGeneration.value++;
    oauthBusy.value = false;
    oauthMeta.value = null;
    stopConditionalUI();
    suppressOidcAutoRedirect.value = true;
    shownErrorMessage.value = true;
    oauthErrorMessage.value = mapOAuthError(code);
    pageMode.value = "error";
  }

  watch(
    () => [route.query.oauth_request, route.query.oauth_error] as const,
    ([newHandle, error]) => {
      if (typeof error === "string" && error) {
        showOAuthError(error);
      } else if (typeof newHandle === "string" && newHandle) {
        void loadOAuthRequest(newHandle);
      } else {
        oauthGeneration.value++;
        oauthBusy.value = false;
        oauthMeta.value = null;
        pageMode.value = "login";
        void startConditionalUI();
      }
    }
  );

  watch([canUsePasskeys, registerForm], ([ok, isReg]) => {
    if (ok && !isReg && pageMode.value === "login") {
      void startConditionalUI();
    } else {
      stopConditionalUI();
    }
  });

  const isEvilAccentTheme = useIsThemeInList([
    "bumblebee",
    "corporate",
    "forest",
    "pastel",
    "wireframe",
    "black",
    "dracula",
    "autumn",
    "acid",
  ]);
  const isEvilForegroundTheme = useIsThemeInList(["homebox", "light", "aqua", "fantasy", "autumn", "night"]);
  const isLofiTheme = useIsThemeInList(["lofi"]);

  const username = ref("");
  const email = ref("");
  const password = ref("");
  const canRegister = ref(false);
  const remember = ref(false);

  const groupToken = computed<string>({
    get() {
      const params = route.query.token;
      return typeof params === "string" ? params : "";
    },
    set(v) {
      router.push({ query: { token: v } });
    },
  });

  const canRegisterAccount = computed(() =>
    Boolean(
      status.value && status.value.oidc?.allowLocal !== false && (status.value.allowRegistration || groupToken.value)
    )
  );
  watch([status, groupToken], ([st, token]) => {
    if (st && (st.oidc?.allowLocal === false || (!st.allowRegistration && !token))) registerForm.value = false;
  });

  async function registerUser() {
    if (!canRegisterAccount.value || !canRegister.value || loading.value) return;
    loading.value = true;

    const emailRegex = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
    if (!emailRegex.test(email.value)) {
      toast.error(t("index.toast.invalid_email"));
      loading.value = false;
      return;
    }

    const { error, networkError } = await api.register({
      name: username.value,
      email: email.value,
      password: password.value,
      token: groupToken.value,
    });

    if (error) {
      if (!networkError) {
        toast.error(t("index.toast.problem_registering"), { classes: { title: "login-error" } });
      }
      loading.value = false;
      return;
    }

    toast.success(t("index.toast.user_registered"));
    loading.value = false;
    registerForm.value = false;
  }

  onMounted(() => {
    webAuthnSupported.value = isWebAuthnSupported();

    if (groupToken.value !== "" && status.value?.oidc?.allowLocal !== false) {
      registerForm.value = true;
    }

    const oauthErrParam = route.query.oauth_error;
    if (typeof oauthErrParam === "string" && oauthErrParam !== "") {
      showOAuthError(oauthErrParam);
      // Keep the explicit OAuth error in the URL until the user dismisses it.
      // Removing it would re-run auth middleware and redirect a signed-in user.
      return;
    }

    if (oauthHandle.value) {
      void loadOAuthRequest(oauthHandle.value);
    }

    const oidcErrorParam = route.query.oidc_error;
    if (typeof oidcErrorParam === "string" && oidcErrorParam.startsWith("oidc_")) {
      oidcError.value = oidcErrorParam;
      shownErrorMessage.value = true;
      suppressOidcAutoRedirect.value = true;

      const translationKey = `index.toast.${oidcErrorParam}`;
      let errorMessage = t(translationKey);
      const details = route.query.details;
      if (typeof details === "string" && details.trim() !== "") {
        errorMessage += `: ${details}`;
      }
      toast.error(errorMessage);

      const newQuery = { ...route.query };
      delete newQuery.oidc_error;
      delete newQuery.details;
      router.replace({ query: newQuery });
      oidcError.value = null;
    }
  });

  onBeforeUnmount(() => {
    pageDisposed = true;
    oauthGeneration.value++;
    stopConditionalUI();
  });

  const loading = ref(false);
  const loginPassword = ref("");

  async function handleLoginSuccess() {
    toast.success(t("index.toast.login_success"));
    if (oauthHandle.value) {
      // Never auto-consent: refresh OAuth metadata to show harmonized consent card.
      await loadOAuthRequest(oauthHandle.value, true);
      return;
    }
    navigateTo(redirectTo.value || "/home");
    redirectTo.value = null;
  }

  async function login() {
    if (authCommitInFlight.value) return;
    stopConditionalUI();
    authCommitInFlight.value = true;
    loading.value = true;
    let succeeded = false;
    try {
      const { error, networkError } = await ctx.login(api, email.value, loginPassword.value, remember.value);
      if (error) {
        if (!networkError) {
          toast.error(t("index.toast.invalid_email_password"), { classes: { title: "login-error" } });
        }
        return;
      }
      succeeded = true;
      await handleLoginSuccess();
    } finally {
      loading.value = false;
      authCommitInFlight.value = false;
      if (!succeeded && pageMode.value === "login" && !registerForm.value) {
        void startConditionalUI();
      }
    }
  }

  async function loginWithPasskey() {
    if (authCommitInFlight.value || !canUsePasskeys.value) return;
    stopConditionalUI();
    authCommitInFlight.value = true;
    passkeyLoading.value = true;
    let succeeded = false;
    try {
      const beginRes = await api.passkeyLoginBegin();
      if (beginRes.error || !beginRes.data) {
        toast.error(t("index.toast.passkey_failed"), { classes: { title: "login-error" } });
        return;
      }
      const credential = await getPasskeyCredential(beginRes.data.options);
      const finishRes = await ctx.loginWithPasskey(api, beginRes.data.challengeId, credential, remember.value);
      if (finishRes.error) {
        toast.error(t("index.toast.passkey_failed"), { classes: { title: "login-error" } });
        return;
      }
      succeeded = true;
      await handleLoginSuccess();
    } catch (err) {
      if (!isPasskeyCancelled(err)) {
        toast.error(t("index.toast.passkey_failed"), { classes: { title: "login-error" } });
      }
    } finally {
      passkeyLoading.value = false;
      authCommitInFlight.value = false;
      if (!succeeded && pageMode.value === "login" && !registerForm.value) {
        void startConditionalUI();
      }
    }
  }

  function loginWithOIDC() {
    if (authCommitInFlight.value) return;
    stopConditionalUI();
    suppressOidcAutoRedirect.value = false;
    const base = useAppBase();
    if (oauthHandle.value) {
      if (hasSwitchIntent(oauthHandle.value)) rememberSwitchIntent("");
      window.location.href = `${base}mcp/oauth/oidc?request=${encodeURIComponent(oauthHandle.value)}`;
      return;
    }
    rememberOIDCReturn(router, base, redirectTo.value);
    window.location.href = base + "api/v1/users/login/oidc";
  }

  const hasAlternativeAuth = computed(
    () => canUsePasskeys.value || Boolean(status.value?.oidc?.enabled && status.value?.oidc?.initialized)
  );
</script>

<template>
  <div class="relative flex min-h-[var(--safe-screen-height)] flex-col">
    <div class="pointer-events-none absolute top-0 z-0 min-w-full fill-primary">
      <div class="flex min-h-[20vh] flex-col bg-primary" />
      <svg
        class="fill-primary drop-shadow-xl"
        xmlns="http://www.w3.org/2000/svg"
        viewBox="0 0 1440 320"
        preserveAspectRatio="none"
      >
        <path
          fill-opacity="1"
          d="M0,32L80,69.3C160,107,320,181,480,181.3C640,181,800,107,960,117.3C1120,128,1280,224,1360,272L1440,320L1440,0L1360,0C1280,0,1120,0,960,0C800,0,640,0,480,0C320,0,160,0,80,0L0,0Z"
        />
      </svg>
    </div>
    <div class="relative z-10">
      <header
        class="mx-auto p-4 sm:flex sm:items-end sm:p-6 lg:p-14"
        :class="{
          'text-accent': !isEvilAccentTheme,
          'text-white': isLofiTheme,
        }"
      >
        <div class="z-10">
          <h1 class="mt-1 flex text-4xl font-bold tracking-tight sm:text-5xl lg:text-6xl">
            <span class="contents" aria-hidden="true">
              HomeB
              <AppLogo class="-mb-4 w-12" />
              x
            </span>
            <span class="sr-only">HomeBox</span>
          </h1>
          <p
            class="ml-1 text-lg"
            :class="{
              'text-foreground': !isEvilForegroundTheme,
              'text-white': isLofiTheme,
            }"
          >
            {{ $t("index.tagline") }}
          </p>
        </div>
        <TooltipProvider :delay-duration="0">
          <div class="z-10 ml-auto mt-6 flex items-center gap-4 sm:mt-0">
            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  href="https://github.com/sysadminsmedia/homebox"
                  target="_blank"
                  rel="noopener noreferrer"
                  :aria-label="$t('global.github')"
                >
                  <MdiGithub class="size-8" aria-hidden="true" />
                </a>
              </TooltipTrigger>
              <TooltipContent>{{ $t("global.github") }}</TooltipContent>
            </Tooltip>

            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  href="https://noc.social/@sysadminszone"
                  target="_blank"
                  rel="noopener noreferrer"
                  :aria-label="$t('global.follow_dev')"
                >
                  <MdiMastodon class="size-8" aria-hidden="true" />
                </a>
              </TooltipTrigger>
              <TooltipContent>{{ $t("global.follow_dev") }}</TooltipContent>
            </Tooltip>

            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  href="https://discord.gg/aY4DCkpNA9"
                  target="_blank"
                  rel="noopener noreferrer"
                  :aria-label="$t('global.join_discord')"
                >
                  <MdiDiscord class="size-8" aria-hidden="true" />
                </a>
              </TooltipTrigger>
              <TooltipContent>{{ $t("global.join_discord") }}</TooltipContent>
            </Tooltip>

            <Tooltip>
              <TooltipTrigger as-child>
                <a
                  href="https://homebox.software/en/"
                  target="_blank"
                  rel="noopener noreferrer"
                  :aria-label="$t('global.read_docs')"
                >
                  <MdiFolder class="size-8" aria-hidden="true" />
                </a>
              </TooltipTrigger>
              <TooltipContent>{{ $t("global.read_docs") }}</TooltipContent>
            </Tooltip>

            <LanguageSelector class="z-10 text-primary" :expanded="false" />
          </div>
        </TooltipProvider>
      </header>
      <div class="grid min-h-[50vh] p-6 sm:place-items-center">
        <div>
          <FoundItemCard v-if="contact && hasContact" :contact="contact" />

          <OAuthConsentCard v-if="pageMode === 'error'" :error-message="oauthErrorMessage" @back-home="backToHome" />

          <OAuthConsentCard
            v-else-if="pageMode === 'consent' && oauthMeta"
            :client-name="oauthMeta.clientName"
            :redirect-host="oauthMeta.redirectHost"
            :scopes="oauthMeta.scopes"
            :available-scopes="oauthMeta.availableScopes"
            :session-email="oauthMeta.sessionEmail"
            :busy="oauthBusy"
            @approve="handleOAuthApprove"
            @deny="handleOAuthDeny"
            @switch-account="handleOAuthSwitchAccount"
          />

          <Card v-else-if="pageMode === 'loading' || pageMode === 'switching'" class="md:w-[500px]">
            <CardContent class="flex items-center justify-center gap-2 py-12 text-sm text-muted-foreground">
              <MdiLoading class="size-5 animate-spin" />
              <span>{{ $t("global.loading") }}</span>
            </CardContent>
          </Card>

          <Transition v-else name="slide-fade">
            <form v-if="registerForm" id="register-form" name="register" method="post" @submit.prevent="registerUser">
              <Card class="md:w-[500px]">
                <CardHeader>
                  <CardTitle as="h2" class="flex items-center gap-2">
                    <MdiAccount class="mr-1 size-7" />
                    {{ $t("index.register") }}
                  </CardTitle>
                </CardHeader>
                <CardContent class="flex flex-col gap-2">
                  <FormTextField
                    id="register-email"
                    v-model="email"
                    :label="$t('index.set_email')"
                    type="email"
                    name="email"
                    autocomplete="username"
                    :required="true"
                    data-testid="email-input"
                  />
                  <FormTextField
                    id="register-name"
                    v-model="username"
                    :label="$t('index.set_name')"
                    name="name"
                    autocomplete="name"
                    :required="true"
                    data-testid="name-input"
                  />
                  <div v-if="!(groupToken == '')" class="pb-1 pt-4 text-center">
                    <p>{{ $t("index.joining_group") }}</p>
                    <button type="button" class="text-xs underline" @click="groupToken = ''">
                      {{ $t("index.dont_join_group") }}
                    </button>
                  </div>
                  <FormPassword
                    id="register-password"
                    v-model="password"
                    :label="$t('index.set_password')"
                    name="new-password"
                    autocomplete="new-password"
                    :min-length="PASSWORD_MIN_LENGTH"
                    :passwordrules="PASSWORD_RULES"
                    :required="true"
                    data-testid="password-input"
                  />
                  <PasswordScore v-model:valid="canRegister" :password="password" />
                </CardContent>
                <CardFooter>
                  <Button
                    data-testid="confirm-register-button"
                    class="w-full"
                    type="submit"
                    :class="loading ? 'loading' : ''"
                    :disabled="loading || !canRegister || !canRegisterAccount"
                  >
                    {{ $t("index.register") }}
                  </Button>
                </CardFooter>
              </Card>
            </form>
            <form v-else id="login-form" name="login" method="post" @submit.prevent="login">
              <Card class="md:w-[500px]">
                <CardHeader>
                  <CardTitle as="h2" class="flex items-center gap-2">
                    <MdiAccount class="mr-1 size-7" />
                    {{ $t("index.login") }}
                  </CardTitle>
                </CardHeader>
                <CardContent class="flex flex-col gap-2">
                  <div
                    v-if="oauthMeta"
                    class="mb-2 rounded-md border bg-muted/40 p-3 text-xs text-muted-foreground"
                    data-testid="oauth-login-banner"
                  >
                    <p>
                      <bdi dir="auto" class="break-words font-semibold text-foreground">
                        {{ oauthMeta.clientName || $t("index.oauth.unnamed_client") }}
                      </bdi>
                      {{ " " }}
                      {{ $t("index.oauth.request_summary") }}
                    </p>
                    <p class="mt-1">
                      {{ $t("index.oauth.redirect_notice") }}
                      <bdi dir="ltr" class="break-all font-mono font-semibold text-foreground">
                        {{ oauthMeta.redirectHost }}
                      </bdi>
                    </p>
                  </div>

                  <template v-if="status?.oidc?.allowLocal !== false">
                    <template v-if="status && status.demo">
                      <p class="text-center text-xs italic">
                        {{ $t("global.demo_instance") }}
                      </p>
                      <p class="text-center text-xs">
                        <b>{{ $t("global.email") }}</b> demo@example.com
                      </p>
                      <p class="text-center text-xs">
                        <b>{{ $t("global.password") }}</b> demodemo
                      </p>
                    </template>
                    <FormTextField
                      id="login-username"
                      v-model="email"
                      :label="$t('global.email')"
                      name="username"
                      autocomplete="username webauthn"
                      :required="true"
                    />
                    <FormPassword
                      id="login-password"
                      v-model="loginPassword"
                      :label="$t('global.password')"
                      name="password"
                      autocomplete="current-password"
                      :required="true"
                    />
                    <div class="flex items-center justify-between">
                      <div class="max-w-[140px]">
                        <FormCheckbox v-model="remember" :label="$t('index.remember_me')" />
                      </div>
                      <NuxtLink to="/forgot-password" class="text-sm hover:underline">
                        {{ $t("index.forgot_password") }}
                      </NuxtLink>
                    </div>
                  </template>
                </CardContent>
                <CardFooter class="flex flex-col gap-2">
                  <Button
                    v-if="status?.oidc?.allowLocal !== false"
                    class="w-full"
                    type="submit"
                    :class="loading ? 'loading' : ''"
                    :disabled="loading || authCommitInFlight"
                  >
                    {{ $t("index.login") }}
                  </Button>

                  <div
                    v-if="hasAlternativeAuth && status?.oidc?.allowLocal !== false"
                    class="flex w-full items-center gap-2"
                  >
                    <hr class="flex-1" />
                    <span class="text-xs text-muted-foreground">{{ $t("index.or") }}</span>
                    <hr class="flex-1" />
                  </div>

                  <Button
                    v-if="canUsePasskeys"
                    type="button"
                    variant="outline"
                    class="w-full"
                    :disabled="passkeyLoading || authCommitInFlight"
                    data-testid="passkey-login-button"
                    @click="loginWithPasskey"
                  >
                    <MdiLoading v-if="passkeyLoading" class="mr-2 size-4 animate-spin" />
                    <MdiFingerprint v-else class="mr-2 size-4" aria-hidden="true" />
                    {{ $t("index.login_with_passkey") }}
                  </Button>

                  <Button
                    v-if="status?.oidc?.enabled && status?.oidc?.initialized"
                    type="button"
                    variant="outline"
                    class="w-full"
                    :disabled="authCommitInFlight"
                    @click="loginWithOIDC"
                  >
                    {{ status.oidc.buttonText || "Sign in with OIDC" }}
                  </Button>

                  <p
                    v-if="status?.oidc?.enabled && !status?.oidc?.initialized && status?.oidc?.allowLocal === false"
                    class="text-center text-sm text-destructive"
                  >
                    {{ $t("index.oidc_unavailable") }}
                  </p>
                </CardFooter>
              </Card>
            </form>
          </Transition>
          <div v-if="pageMode === 'login'" class="mt-6 text-center">
            <Button
              v-if="registerForm || (canRegisterAccount && !oauthMeta)"
              class="group"
              variant="link"
              data-testid="register-button"
              @click="() => toggleLogin()"
            >
              <div class="relative mx-2">
                <div
                  class="absolute inset-0 flex items-center justify-center transition-transform duration-300 group-hover:rotate-[360deg]"
                >
                  <MdiAccountPlus v-if="!registerForm" class="size-5 group-hover:hidden" />
                  <MdiLogin v-else class="size-5 group-hover:hidden" />
                  <MdiArrowRight class="hidden size-5 group-hover:block" />
                </div>
              </div>
              {{ registerForm ? $t("index.login") : $t("index.register") }}
            </Button>
            <p v-else-if="!oauthMeta" class="inline-flex items-center gap-2 text-sm italic">
              <MdiLock class="inline-block size-4" />
              {{ $t("index.disabled_registration") }}
            </p>
          </div>
        </div>
      </div>
    </div>
    <footer class="bottom-0 mt-auto w-full pb-4 text-center">
      <p v-if="status" class="text-center text-sm">
        {{ $t("global.build", { build: status.build.commit }) }}
      </p>
      <!-- Outside the status check: an unreachable server is when this is wanted. -->
      <NuxtLink to="/diagnostics" class="text-sm underline">{{ $t("diagnostics.title") }}</NuxtLink>
    </footer>
  </div>
</template>

<style lang="css" scoped>
  .slide-fade-enter-active {
    transition: all 0.2s ease-out;
  }

  .slide-fade-enter-from,
  .slide-fade-leave-to {
    position: absolute;
    transform: translateX(20px);
    opacity: 0;
  }

  progress[value]::-webkit-progress-value {
    transition: width 0.5s;
  }
</style>
