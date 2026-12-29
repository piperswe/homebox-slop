import { computed, ref, toValue, useId, watchPostEffect, type MaybeRefOrGetter } from "vue";
import { useI18n } from "vue-i18n";
import { utf8Length } from "@/lib/utils";

export function fieldLengthIssue(
  value: string,
  min: number,
  max: number,
  measure = utf8Length
): "min" | "max" | undefined {
  if (!value) return;
  const length = measure(value);
  if (max >= 0 && length > max) return "max";
  if (min >= 0 && length < min) return "min";
}

/** How much of the limit is used, from 90% of it on. Before that nobody needs to know. */
export function fieldLengthIndicator(value: string, max: number, measure = utf8Length): string {
  const length = measure(value);
  return max > 0 && length >= max * 0.9 ? `${length}/${max}` : "";
}

type FieldLength = {
  /** The text, or anything else for a field that holds no text. */
  text: MaybeRefOrGetter<unknown>;
  min: MaybeRefOrGetter<number>;
  max: MaybeRefOrGetter<number>;
  /** How the server counts: characters for a password, bytes for anything else. */
  measure?: MaybeRefOrGetter<((value: string) => number) | undefined>;
  element: MaybeRefOrGetter<HTMLInputElement | HTMLTextAreaElement | null | undefined>;
  /** The ID of other text that already describes the field. */
  describedBy?: MaybeRefOrGetter<string | undefined>;
};

/**
 * Checks how long a text field's value is. The browser gets the message at once and so keeps the form from
 * being sent. The page shows it once the user changed the field or tried to send the form.
 */
export function useFieldLength(field: FieldLength) {
  const { t } = useI18n();
  const id = useId();
  const touched = ref(false);

  const issueOf = (value: unknown) => {
    if (typeof value !== "string") return;
    // Only a field that must be filled in has a minimum.
    if (!value && toValue(field.min) > 0) return "min";
    return fieldLengthIssue(value, toValue(field.min), toValue(field.max), toValue(field.measure));
  };
  const messageOf = (value: unknown) => {
    const issue = issueOf(value);
    if (!issue) return "";
    if (issue === "min") return t("components.form.too_short", { min: toValue(field.min) });
    return t(toValue(field.measure) ? "components.form.too_long_characters" : "components.form.too_long_bytes", {
      max: toValue(field.max),
    });
  };
  // Whether an empty field may be sent is for `required` to say, and the browser has its own words for that.
  const check = (element: HTMLInputElement | HTMLTextAreaElement | null | undefined, value: unknown) =>
    element?.setCustomValidity(value ? messageOf(value) : "");

  watchPostEffect(() => check(toValue(field.element), toValue(field.text)));

  const message = computed(() => (touched.value ? messageOf(toValue(field.text)) : ""));
  const counter = computed(() => {
    const value = toValue(field.text);
    return typeof value === "string" ? fieldLengthIndicator(value, toValue(field.max), toValue(field.measure)) : "";
  });

  return {
    counter,
    message,
    counterId: `${id}-counter`,
    messageId: `${id}-message`,
    /** For the input or textarea itself. */
    control: computed(() => ({
      ...(message.value ? { "aria-invalid": true } : {}),
      ...(message.value || counter.value
        ? {
            "aria-describedby": [
              toValue(field.describedBy),
              message.value && `${id}-message`,
              counter.value && `${id}-counter`,
            ]
              .filter(Boolean)
              .join(" "),
          }
        : {}),
      onInput(event: Event) {
        touched.value = true;
        // At once, so that sending the form in the same moment is refused.
        const element = event.target;
        if (element instanceof HTMLInputElement || element instanceof HTMLTextAreaElement) {
          check(element, typeof toValue(field.text) === "number" ? null : element.value);
        }
      },
      onInvalid() {
        touched.value = true;
      },
    })),
  };
}
