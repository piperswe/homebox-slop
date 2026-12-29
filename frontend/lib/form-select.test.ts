import { expect, it } from "vitest";
import { isBlank, optionIndex, optionKey, toggled, typeaheadOption, type FormSelectOption } from "./form-select";

it("tells apart every value a form can store", () => {
  const values = ["", "0", "null", "undefined", "false", "true", 0, 1, false, true, null, undefined];
  expect(new Set(values.map(optionKey)).size).toBe(values.length);
  const options = values.map(value => ({ value, label: String(value) }));
  for (const [i, value] of values.entries()) expect(optionIndex(options, value)).toBe(i);
});

it("shows an absent field as the none choice, and nothing else", () => {
  const none = [
    { value: null, label: "None" },
    { value: "a", label: "A" },
  ];
  expect(optionIndex(none, undefined)).toBe(0);
  expect(optionIndex(none, "")).toBe(-1);
  expect(optionIndex(none, "removed")).toBe(-1);
  expect(optionIndex([{ value: "", label: "Choose" }], null)).toBe(-1);
});

it("requires a value, and accepts zero and false as one", () => {
  expect(["", null, undefined].every(isBlank)).toBe(true);
  expect([0, false, "0"].some(isBlank)).toBe(false);
});

it("finds an option by typing as a native select does", () => {
  const options: FormSelectOption<string>[] = ["Any", "Battery", "Black", "Blue", "Closed"].map(label => ({
    value: label,
    label,
    disabled: label === "Closed",
  }));
  const from = (current: number, search: string) => typeaheadOption(options, current, search)?.label;
  expect(from(0, "b")).toBe("Battery");
  expect(from(1, "b")).toBe("Black");
  expect(from(3, "b")).toBe("Battery");
  expect(from(1, "bb")).toBe("Black");
  expect(from(2, "bl")).toBe("Black");
  expect(from(1, "BLU")).toBe("Blue");
  expect(from(-1, "a")).toBe("Any");
  expect(from(0, "c")).toBeUndefined();
  expect(from(0, "x")).toBeUndefined();
  expect(typeaheadOption([], -1, "a")).toBeUndefined();
});

it("adds and removes one checkbox value without touching the list it was given", () => {
  const list = ["a", "b"];
  expect(toggled(list, "c", true)).toEqual(["a", "b", "c"]);
  expect(toggled(list, "a", false)).toEqual(["b"]);
  expect(toggled(list, "b", true)).toEqual(["a", "b"]);
  expect(toggled(list, "c", false)).toEqual(["a", "b"]);
  expect(list).toEqual(["a", "b"]);
});
