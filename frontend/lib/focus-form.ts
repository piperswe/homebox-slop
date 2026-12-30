/** Brings a form that was just opened into view, with the focus in its first field. */
export function focusForm(form?: Element | null) {
  form?.scrollIntoView({ block: "nearest" });
  form
    ?.querySelector<HTMLElement>("input:not([type='hidden'], [aria-hidden='true']), textarea, [role='combobox']")
    ?.focus({ preventScroll: true });
}
