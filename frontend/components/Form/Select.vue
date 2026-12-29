<script setup lang="ts" generic="T extends FormSelectValue">
  import type { HTMLAttributes } from "vue";
  import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger } from "~/components/ui/select";
  import { cn } from "~/lib/utils";
  import {
    controlBlocked,
    isBlank,
    optionIndex,
    optionKey,
    typeaheadOption,
    type FormSelectChoice,
    type FormSelectOption,
    type FormSelectValue,
  } from "~/lib/form-select";

  defineOptions({ inheritAttrs: false });
  const props = defineProps<{
    modelValue: T;
    options: readonly FormSelectOption<FormSelectChoice<NoInfer<T>>>[];
    required?: boolean;
    disabled?: boolean;
    class?: HTMLAttributes["class"];
  }>();
  const emit = defineEmits<{
    "update:modelValue": [value: T];
    change: [value: T];
  }>();

  const open = ref(false);
  /** Typed on the closed control, to pick an option by its label. */
  const typed = refAutoReset("", 1000);
  // A collection can offer thousands of items, so an unopened list costs nothing.
  const mounted = ref(false);
  const trigger = useTemplateRef<{ $el: HTMLButtonElement }>("trigger");
  const messageId = useId();
  const message = ref("");

  const index = computed(() => optionIndex(props.options, props.modelValue));
  // Of the option shown, which for an absent value can be an explicit null.
  const key = computed(() => optionKey(index.value < 0 ? props.modelValue : props.options[index.value]!.value));
  const missing = computed(() => index.value < 0 || isBlank(props.modelValue));
  const groups = computed(() => {
    const result: { label?: string; options: (typeof props.options)[number][] }[] = [];
    for (const option of props.options) {
      const last = result.at(-1);
      if (last && last.label === option.group) last.options.push(option);
      else result.push({ label: option.group, options: [option] });
    }
    return result;
  });

  // Reka sets aria-required from its own `required`, which would make its hidden
  // select take part in validation as well, and lets nothing passed in win.
  watch(
    [trigger, () => props.required],
    () => trigger.value?.$el.setAttribute("aria-required", String(!!props.required)),
    { flush: "post", immediate: true }
  );

  const blocked = () => props.disabled || controlBlocked(trigger.value?.$el);

  function setOpen(value: boolean) {
    if (value && blocked()) return;
    if (value) mounted.value = true;
    typed.value = "";
    open.value = value;
  }

  function choose(next: string) {
    if (next === key.value || blocked()) return;
    const option = props.options.find(option => optionKey(option.value) === next);
    if (!option || option.disabled) return;
    const value = option.value as T;
    emit("update:modelValue", value);
    emit("change", value);
  }

  function typeahead(event: KeyboardEvent) {
    if (open.value || event.ctrlKey || event.altKey || event.metaKey || event.key.length !== 1) return;
    if (event.key === " " && !typed.value) return;
    typed.value += event.key;
    const option = typeaheadOption(props.options, index.value, typed.value);
    if (option) choose(optionKey(option.value));
  }

  function explain(event: Event) {
    // The browser would point its bubble at a control nobody can see.
    event.preventDefault();
    const proxy = event.target as HTMLSelectElement;
    message.value = proxy.validationMessage;
    const first = proxy.form?.querySelector("input:invalid, select:invalid, textarea:invalid");
    if (first !== proxy) return;
    // Nobody sees the message in a closed section, and nothing in it can take the focus.
    for (let node = proxy.parentElement; node; node = node.parentElement)
      if (node instanceof HTMLDetailsElement) node.open = true;
    // After the browser has focused the first control it reports itself.
    setTimeout(() => trigger.value?.$el.focus());
  }
  watch(missing, value => {
    if (!value) message.value = "";
  });
</script>

<template>
  <span class="relative block min-w-0">
    <Select
      :model-value="key"
      :open="open"
      :disabled="disabled"
      @update:open="setOpen"
      @update:model-value="choose(String($event))"
    >
      <SelectTrigger
        ref="trigger"
        v-bind="$attrs"
        :class="cn('gap-2', props.class)"
        :data-value="String(options[index]?.value ?? '')"
        :aria-invalid="!!message || undefined"
        :aria-describedby="message ? messageId : ($attrs['aria-describedby'] as string | undefined)"
        @keydown="typeahead"
      >
        <span class="pointer-events-none">{{ options[index]?.label }}</span>
      </SelectTrigger>
      <SelectContent v-if="mounted">
        <SelectGroup v-for="(group, i) in groups" :key="i">
          <SelectLabel v-if="group.label">{{ group.label }}</SelectLabel>
          <SelectItem
            v-for="option in group.options"
            :key="optionKey(option.value)"
            :value="optionKey(option.value)"
            :disabled="option.disabled"
            :data-value="String(option.value ?? '')"
            >{{ option.label }}</SelectItem
          >
        </SelectGroup>
      </SelectContent>
    </Select>
    <!-- Takes part in form validation for the button above. -->
    <select
      v-if="required"
      required
      :disabled="disabled"
      tabindex="-1"
      aria-hidden="true"
      class="pointer-events-none absolute inset-0 -z-10 opacity-0"
      @invalid="explain"
      @focus="trigger?.$el.focus()"
    >
      <!-- Replaced, because Firefox keeps `:invalid` on a select when only the value of its option changes. -->
      <option :key="String(missing)" :value="missing ? '' : 'chosen'"></option>
    </select>
    <span v-if="message" :id="messageId" aria-hidden="true" class="mt-1 block text-sm font-normal text-destructive">{{
      message
    }}</span>
  </span>
</template>
