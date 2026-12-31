<script setup lang="ts">
  import { darkThemes, themes, type ThemeOption } from "~~/lib/data/themes";
  import { useTheme } from "~/composables/use-theme";
  import { Button } from "@/components/ui/button";
  import { Switch } from "@/components/ui/switch";
  import { Label } from "@/components/ui/label";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

  const { theme: shownTheme, setTheme } = useTheme();
  const preferences = useViewPreferences();
  const followsSystem = computed(() => preferences.value.theme === "system");

  // Homebox is pinned to the top of the light section; everything else is alphabetical.
  const byLabel = (a: ThemeOption, b: ThemeOption) =>
    Number(b.value === "homebox") - Number(a.value === "homebox") || a.label.localeCompare(b.label);

  const lightOptions = themes.filter(t => !darkThemes.includes(t.value)).sort(byLabel);
  const darkOptions = themes.filter(t => darkThemes.includes(t.value)).sort(byLabel);

  // Every theme is a preview, and together they are longer than all the other settings.
  const open = ref(false);
  const grid = useId();
  const sections = computed(() => {
    if (open.value) {
      return [
        { title: "profile.theme_light", themes: lightOptions },
        { title: "profile.theme_dark", themes: darkOptions },
      ];
    }
    const chosen = themes.filter(theme => theme.value === preferences.value.theme);
    return chosen.length ? [{ title: "profile.theme_current", themes: chosen }] : [];
  });
</script>

<template>
  <div class="flex flex-col gap-6">
    <div class="flex flex-col gap-2">
      <Label class="flex cursor-pointer items-center gap-2">
        <!-- Turned off, it keeps the theme that is on screen. -->
        <Switch
          :model-value="followsSystem"
          data-testid="theme-system"
          @update:model-value="value => setTheme(value ? 'system' : shownTheme)"
        />
        {{ $t("profile.theme_system_sub") }}
      </Label>
      <div v-if="followsSystem" class="grid gap-3 sm:grid-cols-2">
        <div>
          <Label for="systemLightTheme">{{ $t("profile.theme_system_light") }}</Label>
          <Select v-model="preferences.systemLightTheme">
            <SelectTrigger id="systemLightTheme">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="option in lightOptions" :key="option.value" :value="option.value">
                {{ option.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div>
          <Label for="systemDarkTheme">{{ $t("profile.theme_system_dark") }}</Label>
          <Select v-model="preferences.systemDarkTheme">
            <SelectTrigger id="systemDarkTheme">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="option in darkOptions" :key="option.value" :value="option.value">
                {{ option.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>
    </div>

    <div :id="grid" class="flex flex-col gap-6">
      <section v-for="section in sections" :key="section.title" class="flex flex-col gap-2">
        <h3 class="text-sm font-semibold">{{ $t(section.title) }}</h3>
        <div class="homebox grid grid-cols-1 gap-4 font-sans sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
          <button
            v-for="theme in section.themes"
            :key="theme.value"
            type="button"
            :class="['theme-' + theme.value, { outline: preferences.theme === theme.value }]"
            class="overflow-hidden rounded-lg border outline-2 outline-offset-2"
            :data-theme="theme.value"
            :aria-pressed="preferences.theme === theme.value"
            @click="setTheme(theme.value)"
          >
            <div :data-theme="theme.value" class="w-full cursor-pointer bg-background-accent text-foreground">
              <div class="grid grid-cols-5 grid-rows-3">
                <div class="col-start-1 row-start-1 bg-background" />
                <div class="col-start-1 row-start-2 bg-sidebar" />
                <div class="col-start-1 row-start-3 bg-background-accent" />
                <div class="col-span-4 col-start-2 row-span-3 row-start-1 flex flex-col gap-1 bg-background p-2">
                  <div class="font-bold">{{ theme.label }}</div>
                  <div class="flex flex-wrap gap-1">
                    <div class="flex size-5 items-center justify-center rounded bg-primary lg:size-6">
                      <div class="text-sm font-bold text-primary-foreground">A</div>
                    </div>
                    <div class="flex size-5 items-center justify-center rounded bg-secondary lg:size-6">
                      <div class="text-sm font-bold text-secondary-foreground">A</div>
                    </div>
                    <div class="flex size-5 items-center justify-center rounded bg-accent lg:size-6">
                      <div class="text-sm font-bold text-accent-foreground">A</div>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </button>
        </div>
      </section>
    </div>
    <div>
      <Button variant="outline" size="sm" :aria-expanded="open" :aria-controls="grid" @click="open = !open">
        {{ open ? $t("global.show_less") : $t("profile.show_all_themes", { count: themes.length }) }}
      </Button>
    </div>
  </div>
</template>

<style scoped></style>
