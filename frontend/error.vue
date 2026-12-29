<script setup lang="ts">
  import type { NuxtError } from "#app";
  import ErrorReport from "~/components/App/ErrorReport.vue";
  import { describeCrash } from "~~/lib/diagnostics/errors";

  const props = defineProps({
    error: {
      type: Object as () => NuxtError,
      required: true,
    },
  });

  console.log(props.error);

  const route = useRoute();
  const base = useAppBase();
  const details = computed(() => describeCrash(props.error, { route: route.fullPath }));
  const missing = computed(() => props.error.statusCode === 404);
  const heading = computed(() => (props.error.statusCode == null ? undefined : String(props.error.statusCode)));

  // A full reload: whatever failed during startup only runs again that way.
  const retry = () => window.location.reload();
  // A plain link would change the URL and leave this error page showing.
  async function goHome() {
    try {
      await clearError({ redirect: "/" });
    } catch {
      window.location.assign(base);
    }
  }
</script>

<template>
  <main
    class="grid min-h-screen w-full place-items-center pb-[env(safe-area-inset-bottom,0px)] pt-[env(safe-area-inset-top,0px)]"
  >
    <ErrorReport :details="details" :heading="heading" :retryable="!missing" @retry="retry" @home="goHome" />
  </main>
</template>
