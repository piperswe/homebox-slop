import type { LocationQuery, LocationQueryRaw } from "vue-router";

/** One setting of a page that its address keeps. */
export type QueryField<T extends string | number> = {
  initial: T;
  /** The value that a text from an address stands for; undefined when it stands for none. */
  read: (text: string) => T | undefined;
  /** Typed letter by letter, so it is written after a pause. */
  typed?: boolean;
  /** An ID that means nothing in another collection. */
  scoped?: boolean;
};
export type QueryFields = Record<string, QueryField<string> | QueryField<number>>;
export type QueryValues<F extends QueryFields> = {
  [K in keyof F]: F[K] extends QueryField<infer T> ? T : never;
};

/** One of a few values, the first of them unless an address says otherwise. */
export function oneOf<const T extends string | number>(values: readonly [T, ...T[]]): QueryField<T> {
  return { initial: values[0], read: text => values.find(value => String(value) === text) };
}

export const searchText: QueryField<string> = { initial: "", read: text => text, typed: true };

export const recordId: QueryField<string> = { initial: "", read: text => text, scoped: true };

export const pageNumber: QueryField<number> = {
  initial: 1,
  read: text => (/^[1-9]\d{0,5}$/.test(text) ? Number(text) : undefined),
};

/** The settings in an address. What is missing or unknown there has its initial value. */
export function readQuery<F extends QueryFields>(fields: F, query: LocationQuery): QueryValues<F> {
  return Object.fromEntries(
    Object.entries(fields).map(([name, field]) => {
      const raw = query[name];
      const text = Array.isArray(raw) ? raw[0] : raw;
      return [name, (text == null ? undefined : field.read(text)) ?? field.initial];
    })
  ) as QueryValues<F>;
}

/** The address of these settings: only those that differ from the initial ones, next to whatever else it holds. */
export function writeQuery<F extends QueryFields>(
  fields: F,
  values: QueryValues<F>,
  query: LocationQuery
): LocationQueryRaw {
  const next: LocationQueryRaw = { ...query };
  for (const [name, field] of Object.entries(fields)) {
    const value = values[name as keyof F] as string | number;
    if (value === field.initial) Reflect.deleteProperty(next, name);
    else next[name] = String(value);
  }
  return next;
}
