/** What a form field can store: every type a native <option> could bind, "none" values included. */
export type FormSelectValue = string | number | boolean | null | undefined;

export interface FormSelectOption<T = FormSelectValue> {
  value: T;
  label: string;
  disabled?: boolean;
  /** Consecutive options with the same group are listed under this heading. */
  group?: string;
}

/** What an option for a field of type T can hold: also the text of a string enum, or "" for none. */
export type FormSelectChoice<T> = T | (T extends string ? `${T}` | "" : never);

/**
 * The string that stands for a value inside the shared Select. That component
 * refuses "" as an item value and cannot tell null from undefined, so the type
 * is part of the key and the original value is looked up again on selection.
 */
export function optionKey(value: FormSelectValue) {
  return `${value === null ? "null" : typeof value}:${value ?? ""}`;
}

/** The option for a value. An absent field counts as an explicit "none" and the other way round. */
export function optionIndex(options: readonly FormSelectOption[], value: FormSelectValue) {
  const exact = options.findIndex(option => optionKey(option.value) === optionKey(value));
  return exact < 0 && value == null ? options.findIndex(option => option.value == null) : exact;
}

/** A required field rejects these, as a native select rejects its empty option. */
export function isBlank(value: FormSelectValue) {
  return value === "" || value === null || value === undefined;
}

/** The option that typing on a closed select moves to, as in a native select. */
export function typeaheadOption<T>(options: readonly FormSelectOption<T>[], current: number, search: string) {
  const text = search.toLocaleLowerCase();
  const repeated = [...text].every(char => char === text[0]);
  const query = repeated ? text.slice(0, 1) : text;
  if (!query) return;
  // One letter always moves on, more letters keep the current option while it matches.
  const start = current + (query.length === 1 ? 1 : 0);
  const ordered = options.map((_, i) => options[(Math.max(start, 0) + i) % options.length]!);
  return ordered.find(option => !option.disabled && option.label.trim().toLocaleLowerCase().startsWith(query));
}

/** The next value of a list bound to a group of checkboxes. */
export function toggled<T>(list: readonly T[], value: T, checked: boolean) {
  const rest = list.filter(entry => entry !== value);
  return checked ? [...rest, value] : rest;
}

/**
 * Whether a control may not change its form right now. Lists are rendered
 * outside the form, so they do not inherit its disabled or inert state.
 */
export function controlBlocked(element: Element | null | undefined) {
  return !!element && (element.matches(":disabled") || !!element.closest("[inert]"));
}
