<template>
  <AlertDialog v-model:open="open">
    <AlertDialogContent>
      <AlertDialogHeader>
        <AlertDialogTitle>🎉 {{ $t("components.app.outdated.new_version_available") }} 🎉</AlertDialogTitle>
        <AlertDialogDescription>
          <p>{{ $t("components.app.outdated.current_version") }}: {{ current }}</p>
          <p>{{ $t("components.app.outdated.latest_version") }}: {{ latest }}</p>
          <p>
            <a
              href="https://github.com/sysadminsmedia/homebox/releases"
              target="_blank"
              rel="noopener"
              class="underline hover:text-primary"
            >
              {{ $t("components.app.outdated.new_version_available_link") }}
            </a>
          </p>
        </AlertDialogDescription>
      </AlertDialogHeader>
      <AlertDialogFooter>
        <AlertDialogAction @click="hide">{{ $t("components.app.outdated.dismiss") }}</AlertDialogAction>
      </AlertDialogFooter>
    </AlertDialogContent>
  </AlertDialog>
</template>

<script setup lang="ts">
  import { lt, valid } from "semver";
  import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
  } from "@/components/ui/alert-dialog";
  import { useDialog } from "@/components/ui/dialog-provider";

  const props = defineProps<{
    status: {
      build: {
        version: string;
      };
      latest: {
        version: string;
      };
    };
  }>();

  const latest = computed(() => props.status.latest.version);
  const current = computed(() => props.status.build.version);

  const ready = ref(false);
  const dismissed = ref<string | null>(null);
  const open = ref(false);
  onMounted(() => {
    try {
      dismissed.value = localStorage.getItem("latestVersion");
    } catch {
      // Storage can be disabled. Dismissal still works for this version in memory.
    }
    ready.value = true;
  });

  watch(
    [ready, current, latest, dismissed],
    ([mounted, build, available, hidden]) => {
      const currentVersion = valid(build);
      const latestVersion = valid(available);
      open.value = Boolean(
        mounted &&
        !import.meta.dev &&
        currentVersion &&
        latestVersion &&
        latestVersion !== valid(hidden ?? "") &&
        lt(currentVersion, latestVersion)
      );
    },
    { immediate: true }
  );

  const hide = () => {
    dismissed.value = latest.value;
    open.value = false;
    try {
      localStorage.setItem("latestVersion", latest.value);
    } catch {
      // The reactive dismissal still takes effect.
    }
  };

  const { addAlert, removeAlert } = useDialog();
  const alertId = "new-version-modal";
  let registered = false;

  function releaseAlert() {
    if (!registered) return;
    removeAlert(alertId);
    registered = false;
  }

  watch(
    open,
    visible => {
      if (visible && !registered) {
        addAlert(alertId);
        registered = true;
      }
      if (!visible) releaseAlert();
    },
    { flush: "sync" }
  );
  onBeforeUnmount(releaseAlert);
</script>
