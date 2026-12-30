<template>
  <form class="flex flex-col gap-4 rounded-lg border bg-card p-4 shadow-sm" novalidate @submit.prevent="start">
    <fieldset :disabled="locked" class="flex min-w-0 flex-col gap-4">
      <div class="flex flex-col gap-1">
        <Label for="quick-add-name" class="px-1">{{ $t("pages.quick_add.base_name") }}</Label>
        <Input
          id="quick-add-name"
          :model-value="config.baseName"
          :placeholder="$t('pages.quick_add.base_name_placeholder')"
          autocomplete="off"
          v-bind="described('name')"
          @blur="changed.name = true"
          @update:model-value="
            value => {
              changed.name = true;
              quickAdd.configure({ baseName: String(value) });
            }
          "
        />
        <FieldMessage id="quick-add-name-message" :message="message('name')" />
      </div>

      <div class="flex flex-col gap-1">
        <Label for="quick-add-number" class="px-1">{{ $t("pages.quick_add.start_number") }}</Label>
        <Input
          id="quick-add-number"
          v-model="number"
          type="number"
          inputmode="numeric"
          min="0"
          step="1"
          v-bind="described('number')"
          @blur="changed.number = true"
          @update:model-value="
            value => {
              changed.number = true;
              setNumber(value);
            }
          "
        />
        <FieldMessage id="quick-add-number-message" :message="message('number')" />
      </div>

      <LocationSelector
        ref="locationField"
        v-model="location"
        :error="message('location') || undefined"
        @update:model-value="changed.location = true"
        @close="changed.location = true"
        @focusout="leaveLocation"
      />

      <TagSelector
        :model-value="config.tagIds"
        :tags="tagStore.tags"
        @update:model-value="(value: string[]) => quickAdd.configure({ tagIds: value })"
      />

      <FormCheckbox
        :model-value="config.followUpTag"
        :label="$t('pages.quick_add.follow_up_tag', { tag: FOLLOW_UP_TAG })"
        @update:model-value="(value: boolean) => quickAdd.configure({ followUpTag: value })"
      />
    </fieldset>

    <p v-if="!problems.name && !problems.number" class="text-sm">
      {{ $t("pages.quick_add.next_item", { name: nextName }) }}
    </p>

    <Button type="submit" size="lg" :disabled="locked">
      {{ $t("pages.quick_add.start") }}
    </Button>
  </form>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import FieldMessage from "~/components/Form/FieldMessage.vue";
  import FormCheckbox from "~/components/Form/Checkbox.vue";
  import LocationSelector from "~/components/Location/Selector.vue";
  import TagSelector from "~/components/Tag/Selector.vue";
  import { Button } from "~/components/ui/button";
  import { Input } from "~/components/ui/input";
  import { Label } from "~/components/ui/label";
  import type { QuickAdd } from "~/composables/use-quick-add";
  import { useQuickAddFields } from "~/composables/use-quick-add-fields";
  import { FOLLOW_UP_TAG } from "~/lib/quick-add/session";
  import { useTagStore } from "~/stores/tags";

  const props = defineProps<{ quickAdd: QuickAdd }>();
  const { config, problems, nextName, locked } = props.quickAdd;
  const { t } = useI18n();

  const tagStore = useTagStore();

  const { location, number, setNumber } = useQuickAddFields(props.quickAdd);

  type Field = "name" | "number" | "location";
  const locationField = useTemplateRef("locationField");
  // A field says what is wrong once the user changed or left it, or tried to start.
  const changed = reactive<Record<Field, boolean>>({ name: false, number: false, location: false });
  const message = (field: Field) => {
    const problem = changed[field] && problems.value[field];
    return problem ? t(`pages.quick_add.problem.${problem}`) : "";
  };
  const described = (field: Field) =>
    message(field) ? { "aria-invalid": true, "aria-describedby": `quick-add-${field}-message` } : {};

  /** Opening the list moves the focus there; that is not leaving the field. */
  function leaveLocation(event: FocusEvent) {
    if ((event.target as Element).getAttribute("aria-expanded") !== "true") changed.location = true;
  }

  async function start() {
    if (locked.value) return;
    const first = (["name", "number", "location"] as const).find(field => problems.value[field]);
    if (!first) {
      props.quickAdd.setActive(true);
      return;
    }
    changed.name = changed.number = changed.location = true;
    await nextTick();
    if (first === "location") locationField.value?.focus();
    else document.getElementById(`quick-add-${first}`)?.focus();
  }
</script>
