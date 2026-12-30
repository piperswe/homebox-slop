import { expect, type Locator, type Page } from "@playwright/test";

/** Opens the list of a FormSelect or a connector picker and returns it. */
export async function openList(control: Locator) {
  // The rest of the page is hidden from roles while a list is open, so keep the element.
  const element = (await control.elementHandle())!;
  await control.click();
  await expect.poll(() => element.getAttribute("aria-controls")).toBeTruthy();
  const list = control.page().locator(`[id=${JSON.stringify(await element.getAttribute("aria-controls"))}]`);
  await expect(list).toBeVisible();
  return list;
}

export async function closeList(list: Locator) {
  await list.page().keyboard.press("Escape");
  await expect(list).toHaveCount(0);
}

/** Clicks an option, which can ask for confirmation before the form changes. */
export async function pick(control: Locator, choice: string | { label: string | RegExp }) {
  const list = await openList(control);
  const option =
    typeof choice === "string"
      ? list.locator(`[role=option][data-value=${JSON.stringify(choice)}]`)
      : list.getByRole("option", { name: choice.label, exact: true });
  await option.click();
  await expect(list).toHaveCount(0);
}

/** Picks an option by its stored value, or by the text a user sees. */
export async function choose(control: Locator, choice: string | { label: string | RegExp }) {
  await pick(control, choice);
  if (typeof choice === "string") await expect(control).toHaveAttribute("data-value", choice);
}

/** What a control offers right now: the stored values, or the text a user sees. */
export async function offered(control: Locator, what: "value" | "label" = "value") {
  const list = await openList(control);
  const options = list.getByRole("option");
  await expect(options.first()).toBeVisible();
  const values = await options.evaluateAll(
    (all, what) =>
      all.map(option => (what === "value" ? option.getAttribute("data-value")! : option.textContent!.trim())),
    what
  );
  await closeList(list);
  return values;
}

/** Picks the 15th of the month that a date field opens on. */
export async function pickMiddleOfMonth(field: Locator) {
  const page = field.page();
  await field.click();
  await page.locator(".dp__menu").getByText("15", { exact: true }).click();
  await page.locator(".dp__menu .dp__action_select").click();
}

/** Types a length of a cable or wire in a unit of its own. */
export async function fillLength(root: Page | Locator, label: string, amount: string, unit = "m") {
  await choose(root.getByRole("combobox", { name: label + ": unit", exact: true }), unit);
  await root.getByRole("spinbutton", { name: label, exact: true }).fill(amount);
}
