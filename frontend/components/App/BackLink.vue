<script setup lang="ts">
  import MdiArrowLeft from "~icons/mdi/arrow-left";
  import { samePath } from "~~/lib/navigation";

  const props = defineProps<{ to: string; label: string }>();

  const router = useRouter();

  /**
   * Goes back in history when that is where the link leads, so that the list's
   * filters and scroll position are still there. Otherwise it is an ordinary link.
   */
  function follow(event: MouseEvent, navigate: (event?: MouseEvent) => unknown) {
    const previous = window.history.state?.back;
    const plain = event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
    if (
      plain &&
      typeof previous === "string" &&
      samePath(router.resolve(previous).path, router.resolve(props.to).path)
    ) {
      event.preventDefault();
      router.back();
      return;
    }
    void navigate(event);
  }
</script>

<template>
  <NuxtLink v-slot="{ href, navigate }" :to="to" custom>
    <a
      :href="href ?? undefined"
      data-back-link
      class="inline-flex min-h-6 w-fit max-w-full items-center gap-1 rounded-sm text-sm text-muted-foreground hover:text-foreground hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      @click="follow($event, navigate)"
    >
      <MdiArrowLeft class="size-4 shrink-0" aria-hidden="true" />
      <span class="truncate">{{ $t("components.app.page_header.back_to", { page: label }) }}</span>
    </a>
  </NuxtLink>
</template>
