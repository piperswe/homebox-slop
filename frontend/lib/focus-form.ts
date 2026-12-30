/** Brings a form that was just opened into view, with the focus in its first field. */
export function focusForm(form?: Element | null) {
  form?.scrollIntoView({ block: "nearest" });
  form
    ?.querySelector<HTMLElement>("input:not([type='hidden'], [aria-hidden='true']), textarea, [role='combobox']")
    ?.focus({ preventScroll: true });
}

/**
 * Whether the focus is on nothing that a person chose. A removed element leaves it on
 * the body, and a click on a button in Safari on the element around it that takes focus.
 */
export function focusLost(inside?: Element | null) {
  const active = document.activeElement;
  return !active || active === document.body || (!!inside && active.contains(inside));
}
