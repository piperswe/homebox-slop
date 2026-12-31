<script lang="ts" setup>
  import type { Component } from "vue";
  import AppLogo from "~/components/App/Logo.vue";
  import LanguageSelector from "~/components/App/LanguageSelector.vue";
  import OfflineBanner from "~/components/App/OfflineBanner.vue";
  import MdiBookOpenVariant from "~icons/mdi/book-open-variant";
  import MdiDiscord from "~icons/mdi/discord";
  import MdiGithub from "~icons/mdi/github";
  import MdiMastodon from "~icons/mdi/mastodon";

  /** The pages before signing in: the banner, the page's card, and the links that belong to none of them. */
  const links: { label: string; href: string; icon: Component }[] = [
    { label: "global.read_docs", href: "https://homebox.software/en/", icon: MdiBookOpenVariant },
    { label: "global.github", href: "https://github.com/sysadminsmedia/homebox", icon: MdiGithub },
    { label: "global.join_discord", href: "https://discord.gg/aY4DCkpNA9", icon: MdiDiscord },
    { label: "global.follow_dev", href: "https://noc.social/@sysadminszone", icon: MdiMastodon },
  ];
</script>

<template>
  <!-- Toasts come from the global <Toaster> in app.vue. -->
  <div class="relative flex min-h-dvh flex-col pb-[env(safe-area-inset-bottom,0px)] pt-[env(safe-area-inset-top,0px)]">
    <div class="pointer-events-none absolute inset-x-0 top-0 overflow-hidden fill-primary" aria-hidden="true">
      <div class="min-h-[20vh] bg-primary" />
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

    <header class="relative flex flex-wrap items-center gap-4 p-4 text-primary-foreground sm:p-6 lg:px-14 lg:py-10">
      <div>
        <p class="flex text-4xl font-bold tracking-tight sm:text-5xl lg:text-6xl">
          <span class="contents" aria-hidden="true">
            HomeB
            <AppLogo class="-mb-4 w-12" />
            x
          </span>
          <span class="sr-only">HomeBox</span>
        </p>
        <p class="ml-1 text-lg">{{ $t("index.tagline") }}</p>
      </div>
      <LanguageSelector class="ml-auto max-w-56 text-foreground" :expanded="false" />
    </header>

    <main class="relative grid grow content-center p-4 sm:justify-items-center sm:p-6">
      <slot />
    </main>

    <footer class="relative flex flex-wrap items-center justify-center gap-x-5 gap-y-2 px-4 py-6 text-sm">
      <!-- Shown without a server as well: that is when it is wanted. -->
      <NuxtLink to="/diagnostics" class="underline">{{ $t("diagnostics.title") }}</NuxtLink>
      <a
        v-for="link in links"
        :key="link.href"
        :href="link.href"
        target="_blank"
        rel="noopener noreferrer"
        class="inline-flex items-center gap-1.5 hover:underline"
      >
        <component :is="link.icon" class="size-5" aria-hidden="true" />
        {{ $t(link.label) }}
      </a>
    </footer>
  </div>
  <OfflineBanner />
</template>
