import { adaptiveDetail } from "./garage-fixture";
import { expect, test, type Page } from "../playwright";
import { randomUUID } from "node:crypto";
import { setSessionCookies } from "./session";

const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAADAAAAAwCAIAAADYYG7QAAAAQklEQVR4nO3OQQ0AIAwAsWnCKcLwhAuOR5MK6Kx9vjL5QEhISKgeCAkJCdUDISEhoXogJCQkVA+EhISE6oGQkNBjF1vxENOxtFVfAAAAAElFTkSuQmCC",
  "base64"
);
test.use({ serviceWorkers: "block" });

async function fixture(page: Page) {
  const email = `item-route-${randomUUID()}@example.test`;
  const password = "Synthetic item route regression password";
  expect(
    (
      await page.request.post("/api/v1/users/register", { data: { name: "Route fixture", email, password, token: "" } })
    ).status()
  ).toBe(204);
  const login = await page.request.post("/api/v1/users/login", {
    data: { username: email, password, stayLoggedIn: false },
  });
  expect(login.ok()).toBeTruthy();
  await setSessionCookies(page, await login.json());
  const self = await page.request.get("/api/v1/users/self");
  expect(self.ok()).toBeTruthy();
  const tenant = (await self.json()).item.defaultGroupId as string;
  const types = await (await page.request.get("/api/v1/entity-types")).json();
  const create = async (name: string, isLocation: boolean, parentId?: string) => {
    const res = await page.request.post("/api/v1/entities", {
      data: {
        name,
        quantity: 1,
        parentId,
        entityTypeId: types.find((t: { isLocation: boolean }) => t.isLocation === isLocation).id,
      },
    });
    expect(res.ok(), await res.text()).toBeTruthy();
    return (await res.json()).id as string;
  };
  const location = await create("Route fixture location", true);
  const a = await create("Route fixture A", false, location);
  const b = await create("Route fixture B", false, location);
  const show = async (id: string, suffix = "") => {
    await page.goto(`/item/${id}${suffix}`);
    await expect(
      page.getByRole("heading", { name: id === a ? "Route fixture A" : "Route fixture B", exact: true })
    ).toBeVisible();
  };
  const read = async (id: string) => {
    const res = await page.request.get(`/api/v1/entities/${id}`);
    expect(res.ok()).toBeTruthy();
    return res.json();
  };
  return { a, b, tenant, location, show, read };
}

async function navigate(page: Page, target: string) {
  await page.evaluate(async path => {
    const root = document.getElementById("__nuxt") as HTMLElement & {
      __vue_app__: { config: { globalProperties: { $router: { push: (path: string) => Promise<unknown> } } } };
    };
    await root.__vue_app__.config.globalProperties.$router.push(path);
  }, target);
}

async function openDelete(page: Page) {
  await page.getByRole("button", { name: "More actions" }).click();
  await page.getByRole("menuitem", { name: "Delete", exact: true }).click();
}

const entityPath = (id: string) => `/api/v1/entities/${id}`;
const readPath = (id: string) => entityPath(id) + (adaptiveDetail ? "/detail-context" : "");
const writePath = (id: string) => entityPath(id) + (adaptiveDetail ? "/detail-edit" : "");
const confirm = (page: Page) => page.getByRole("button", { name: "Confirm", exact: true });
async function flush(page: Page) {
  await page.evaluate(
    () => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
  );
}

for (const when of ["preview", "confirmation", "submitted"] as const) {
  test(`item delete retains its original target across navigation during ${when}`, async ({ page }) => {
    const f = await fixture(page);
    const deletes: string[] = [];
    const release = Promise.withResolvers<void>();
    const requested = Promise.withResolvers<void>();
    await page.route(
      url =>
        url.pathname === entityPath(f.a) ||
        url.pathname === entityPath(f.b) ||
        url.pathname === `${entityPath(f.a)}/deletion-preview`,
      async route => {
        const path = new URL(route.request().url()).pathname;
        if (route.request().method() === "DELETE") {
          deletes.push(path);
          if (when === "submitted") {
            requested.resolve();
            await release.promise;
          }
          // Do not delete any entity even if this regression fails.
          return route.fulfill({ status: 204 });
        }
        if (when === "preview" && path.endsWith("/deletion-preview")) {
          const response = await route.fetch();
          requested.resolve();
          await release.promise;
          return route.fulfill({ response });
        }
        return route.continue();
      }
    );
    try {
      await f.show(f.a);
      await openDelete(page);
      if (when === "preview") await requested.promise;
      else await expect(confirm(page)).toBeVisible();
      if (when === "submitted") {
        await confirm(page).click();
        await requested.promise;
        expect(deletes).toEqual([entityPath(f.a)]);
      }
      await navigate(page, `/item/${f.b}`);
      await expect(page).toHaveURL(`/item/${f.b}`);
      // The singleton confirmation makes the background inert to role locators.
      await expect(page.locator("h1").filter({ hasText: "Route fixture B" })).toBeVisible();
      if (when === "preview" || when === "submitted") {
        const response = page.waitForResponse(r =>
          when === "preview"
            ? new URL(r.url()).pathname.endsWith("/deletion-preview")
            : r.request().method() === "DELETE"
        );
        release.resolve();
        await response;
        await flush(page);
      }
      if (when === "preview") await expect(confirm(page)).toBeHidden();
      if (when === "confirmation" && (await confirm(page).isVisible())) {
        await confirm(page).click();
        await flush(page);
      }
      expect(deletes).toEqual(when === "submitted" ? [entityPath(f.a)] : []);
      await expect(page).toHaveURL(`/item/${f.b}`);
      await expect(page.getByRole("heading", { name: "Route fixture B", exact: true })).toBeVisible();
      expect((await f.read(f.a)).name).toBe("Route fixture A");
      expect((await f.read(f.b)).name).toBe("Route fixture B");
    } finally {
      release.resolve();
    }
  });
}

test("a collection switch invalidates a pending item delete confirmation", async ({ page }) => {
  const f = await fixture(page);
  const other = await page.request.post("/api/v1/groups", { data: { name: "Second route collection" } });
  expect(other.ok()).toBeTruthy();
  const tenant = (await other.json()).id as string;
  const deletes: string[] = [];
  await page.route(
    url => url.pathname === entityPath(f.a) || url.pathname === entityPath(f.b),
    route => {
      if (route.request().method() !== "DELETE") return route.continue();
      deletes.push(route.request().url());
      return route.fulfill({ status: 204 });
    }
  );
  await f.show(f.a);
  await expect.poll(() => page.evaluate(() => sessionStorage.getItem("homebox/active-collection"))).toBe(f.tenant);
  await openDelete(page);
  await expect(confirm(page)).toBeVisible();
  await page.evaluate(collectionId => {
    const key = "homebox/active-collection";
    const oldValue = sessionStorage.getItem(key);
    sessionStorage.setItem(key, collectionId);
    window.dispatchEvent(
      new StorageEvent("storage", { key, oldValue, newValue: collectionId, storageArea: sessionStorage })
    );
  }, tenant);
  await expect(page.locator("h1").filter({ hasText: "Route fixture A" })).toBeHidden();
  if (await confirm(page).isVisible()) await confirm(page).click();
  await flush(page);
  expect(deletes).toEqual([]);
});

test("appointment-only history requests explicit Garage confirmation", async ({ page }) => {
  const f = await fixture(page);
  let deleteURL: URL | undefined;
  await page.route(
    url => url.pathname === `${entityPath(f.a)}/deletion-preview`,
    async route => {
      const response = await route.fetch();
      const data = await response.json();
      // A synthetic appointment-only API preview, with all other counts from
      // an otherwise history-free entity. No actual entity is deleted.
      expect(data.serviceAppointments).toBe(0);
      await route.fulfill({ response, json: { ...data, serviceAppointments: 1 } });
    }
  );
  await page.route(
    url => url.pathname === entityPath(f.a),
    route => {
      if (route.request().method() !== "DELETE") return route.continue();
      deleteURL = new URL(route.request().url());
      return route.fulfill({ status: 204 });
    }
  );
  await f.show(f.a);
  await openDelete(page);
  await expect(page.getByRole("alertdialog")).toContainText("1 service appointments");
  await confirm(page).click();
  await expect.poll(() => deleteURL?.searchParams.get("confirmGarageHistory")).toBe("true");
  await expect(page).toHaveURL("/home");
  expect((await f.read(f.a)).name).toBe("Route fixture A");
});

test("leaving Edit while its save is pending reloads after the committed save", async ({ page }) => {
  const f = await fixture(page);
  await f.show(f.a, "/edit");
  await page.getByRole("textbox", { name: /^Name/ }).fill("Updated route fixture A");
  const started = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  let readsDuringSave = 0;
  let saving = false;
  await page.route(
    url => url.pathname === readPath(f.a) || url.pathname === writePath(f.a),
    async route => {
      if (route.request().method() === "PUT") {
        saving = true;
        started.resolve();
        await release.promise;
        const response = await route.fetch();
        expect(response.ok(), await response.text()).toBeTruthy();
        saving = false;
        return route.fulfill({ response });
      }
      if (saving && route.request().method() === "GET") readsDuringSave++;
      return route.continue();
    }
  );
  try {
    await page.getByRole("button", { name: adaptiveDetail ? "Save changes" : "Save", exact: true }).click();
    await started.promise;
    await page.getByRole("link", { name: "Overview", exact: true }).click();
    await expect(page).toHaveURL(`/item/${f.a}${adaptiveDetail ? "/edit" : ""}`);
    await flush(page);
    expect(readsDuringSave).toBe(0);
    release.resolve();
    await expect(page.getByRole("heading", { name: "Updated route fixture A", exact: true })).toBeVisible();
    expect((await f.read(f.a)).name).toBe("Updated route fixture A");
  } finally {
    release.resolve();
  }
});

test("pull-to-refresh applies server fields while an upload and a deletion change item identity", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const f = await fixture(page);
  const upload = await page.request.post(`${entityPath(f.a)}/attachments`, {
    multipart: {
      file: { name: "old-fixture.png", mimeType: "image/png", buffer: PNG },
      name: "old-fixture.png",
      type: "photo",
    },
  });
  expect(upload.ok(), await upload.text()).toBeTruthy();
  await f.show(f.a, "?tab=attachments");
  await expect(page.getByRole("img", { name: "Photo" })).toBeVisible();
  const patch = await page.request.patch(entityPath(f.a), { data: { id: f.a, quantity: 7 } });
  expect(patch.ok()).toBeTruthy();
  const release = Promise.withResolvers<void>();
  const answered = Promise.withResolvers<void>();
  let hold = true;
  await page.route(
    url => url.pathname === readPath(f.a),
    async route => {
      if (route.request().method() !== "GET" || !hold) return route.continue();
      hold = false;
      const response = await route.fetch();
      answered.resolve();
      await release.promise;
      return route.fulfill({ response });
    }
  );
  try {
    await page
      .locator("main")
      .first()
      .evaluate(main => {
        window.scrollTo({ top: 0, behavior: "instant" });
        for (const [type, y] of [
          ["touchstart", 300],
          ["touchmove", 500],
          ["touchend", 500],
        ] as const) {
          const event = new Event(type, { bubbles: true });
          Object.defineProperty(event, "touches", { value: [{ clientX: 195, clientY: y }] });
          main.dispatchEvent(event);
        }
      });
    await answered.promise;
    const photo = page.getByRole("img", { name: "Photo" });
    await photo.scrollIntoViewIfNeeded();
    await expect.poll(() => photo.evaluate(img => (img as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
    await photo.click();
    const viewer = page.getByRole("dialog");
    await viewer.getByRole("button", { name: "Delete", exact: true }).click();
    await confirm(page).click();
    await expect(page.getByRole("img", { name: "Photo" })).toHaveCount(0);
    await page
      .getByTestId("attach-file-input")
      .setInputFiles({ name: "new-fixture.png", mimeType: "image/png", buffer: PNG });
    await expect(page.getByRole("img", { name: "Photo" })).toHaveCount(1);
    const current = (await f.read(f.a)).attachments;
    expect(current.map((a: { title: string }) => a.title)).toEqual(["new-fixture.png"]);
    // The upload response may precede background thumbnail generation. Both
    // the new original and its thumbnail identify exactly the newly added file.
    const newSource = new RegExp(`/attachments/(${current[0].id}|${current[0].thumbnail?.id ?? current[0].id})(\\?|$)`);
    await expect(page.getByRole("img", { name: "Photo" })).toHaveAttribute("src", newSource);
    release.resolve();
    await page.getByRole("tab", { name: "Overview", exact: true }).click();
    await expect(page.getByRole("definition").filter({ hasText: /^7/ })).toBeVisible();
    await page.getByRole("tab", { name: "Attachments", exact: true }).click();
    await expect(page.getByRole("img", { name: "Photo" })).toHaveCount(1);
    await expect(page.getByRole("img", { name: "Photo" })).toHaveAttribute("src", newSource);
    expect((await f.read(f.a)).attachments.map((a: { title: string }) => a.title)).toEqual(["new-fixture.png"]);
  } finally {
    release.resolve();
  }
});

test("an edit attachment-list deletion finishing on Details cannot resurrect its attachment", async ({ page }) => {
  const f = await fixture(page);
  const added = await page.request.post(`${entityPath(f.a)}/attachments`, {
    multipart: {
      file: { name: "edit-list-fixture.png", mimeType: "image/png", buffer: PNG },
      name: "edit-list-fixture.png",
      type: "attachment",
    },
  });
  expect(added.ok(), await added.text()).toBeTruthy();
  const attachment = (await f.read(f.a)).attachments.find(
    (a: { title: string }) => a.title === "edit-list-fixture.png"
  );
  expect(attachment).toBeTruthy();
  await f.show(f.a, "/edit");
  const row = page.getByRole("listitem").filter({ hasText: "edit-list-fixture.png" });
  const started = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === `${entityPath(f.a)}/attachments/${attachment.id}`,
    async route => {
      if (route.request().method() !== "DELETE") return route.continue();
      started.resolve();
      await release.promise;
      const response = await route.fetch();
      expect(response.status()).toBe(204);
      return route.fulfill({ response });
    }
  );
  try {
    await row.getByRole("button", { name: "Delete", exact: true }).click();
    await confirm(page).click();
    await started.promise;
    await page.getByRole("link", { name: "Overview", exact: true }).click();
    await expect(page).toHaveURL(`/item/${f.a}`);
    await page.getByRole("tab", { name: "Attachments", exact: true }).click();
    await expect(page.getByText("edit-list-fixture.png", { exact: true })).toBeVisible();
    release.resolve();
    await expect(page.getByText("edit-list-fixture.png", { exact: true })).toHaveCount(0);
    expect((await f.read(f.a)).attachments).toEqual([]);
  } finally {
    release.resolve();
  }
});

test("confirmation cannot send a delete while the new route's item load is still pending", async ({ page }) => {
  const f = await fixture(page);
  await f.show(f.a);
  await openDelete(page);
  await expect(confirm(page)).toBeVisible();
  const requested = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  const deletes: string[] = [];
  await page.route(
    url => url.pathname === entityPath(f.a) || url.pathname === readPath(f.b),
    async route => {
      const path = new URL(route.request().url()).pathname;
      if (route.request().method() === "DELETE") {
        deletes.push(path);
        return route.fulfill({ status: 204 });
      }
      if (path === readPath(f.b) && route.request().method() === "GET") {
        requested.resolve();
        await release.promise;
      }
      return route.continue();
    }
  );
  try {
    await navigate(page, `/item/${f.b}`);
    await requested.promise;
    await expect(page).toHaveURL(`/item/${f.b}`);
    if (await confirm(page).isVisible()) await confirm(page).click();
    await flush(page);
    expect(deletes).toEqual([]);
    release.resolve();
    await expect(page.getByRole("heading", { name: "Route fixture B", exact: true })).toBeVisible();
    expect((await f.read(f.a)).name).toBe("Route fixture A");
    expect((await f.read(f.b)).name).toBe("Route fixture B");
  } finally {
    release.resolve();
  }
});

test("field saves correlate duplicate drafts and preserve changes made during the request", async ({ page }) => {
  const f = await fixture(page);
  const path = writePath(f.a);
  await page.goto(`/item/${f.a}/edit`);
  const advanced = page.getByRole("switch", { name: "Advanced" });
  if ((await advanced.getAttribute("aria-checked")) !== "true") await advanced.click();
  await page.evaluate(() => Object.defineProperty(Crypto.prototype, "randomUUID", { value: undefined }));
  const add = page.getByRole("button", { name: "Add", exact: true });
  await add.click();
  await add.click();
  const fieldNames = page.getByRole("textbox", { name: "Name", exact: true });
  await expect(fieldNames).toHaveCount(2);
  const sent = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  let writes = 0;
  let created: Record<string, string> = {};
  let sentRefs: string[] = [];
  await page.route(`**${path}`, async route => {
    if (route.request().method() !== "PUT") return route.continue();
    writes++;
    if (writes !== 1) return route.continue();
    const body = route.request().postDataJSON();
    sentRefs = (adaptiveDetail ? body.item : body).fields.map((field: { clientRef: string }) => field.clientRef);
    const response = await route.fetch();
    created = (await response.json()).createdFieldIds;
    sent.resolve();
    await release.promise;
    await route.fulfill({ response });
  });
  try {
    await page.keyboard.press("Control+Meta+Shift+S");
    await sent.promise;
    await expect(fieldNames.first()).toHaveValue("Field Name");
    if (adaptiveDetail) {
      await expect(fieldNames.first().locator("xpath=ancestor::*[@inert]")).toHaveCount(1);
      expect(new Set(sentRefs).size).toBe(2);
      release.resolve();
      await expect(page).toHaveURL(`/item/${f.a}`);
      const stored = (await f.read(f.a)).fields as { id: string }[];
      expect(new Set(stored.map(field => field.id)).size).toBe(2);
      await page.goto(`/item/${f.a}/edit`);
      if ((await advanced.getAttribute("aria-checked")) !== "true") await advanced.click();
      await fieldNames.first().fill("Updated after save");
      await page.getByRole("button", { name: "Remove", exact: true }).last().click();
      await add.click();
      await page.getByRole("button", { name: "Save changes", exact: true }).click();
      await expect(page).toHaveURL(`/item/${f.a}`);
      const saved = (await f.read(f.a)).fields as { id: string; name: string }[];
      expect(saved).toHaveLength(2);
      expect(stored.map(field => field.id)).toContain(saved.find(field => field.name === "Updated after save")?.id);
      expect(stored.map(field => field.id)).not.toContain(saved.find(field => field.name === "Field Name")?.id);
      expect(writes).toBe(2);
      return;
    }
    await fieldNames.first().fill("Updated during save");
    await page.getByRole("button", { name: "Remove", exact: true }).last().click();
    await add.click();
    await expect(fieldNames.last()).toHaveValue("Field Name");
    const first = page.waitForResponse(
      response => response.request().method() === "PUT" && response.url().endsWith(path)
    );
    release.resolve();
    expect((await first).ok()).toBeTruthy();
    await expect(page.getByText("Item saved", { exact: false }).first()).toBeVisible();
    expect(writes).toBe(1);
    await expect(page).toHaveURL(/\/edit$/);
    const second = page.waitForResponse(
      response => response.request().method() === "PUT" && response.url().endsWith(path)
    );
    await page.keyboard.press("Control+Shift+S");
    expect((await second).ok()).toBeTruthy();
    const persisted = (await f.read(f.a)).fields as { id: string; name: string }[];
    expect(persisted).toHaveLength(2);
    expect(persisted.find(field => field.name === "Updated during save")?.id).toBe(created[sentRefs[0]!]);
    expect(persisted.find(field => field.name === "Field Name")?.id).not.toBe(created[sentRefs[1]!]);
  } finally {
    release.resolve();
  }
});

test("a failed sync-child save rolls back and the next save reaches the original item", async ({ page }) => {
  const f = await fixture(page);
  const path = writePath(f.a);
  await page.goto(`/item/${f.a}/edit`);
  const toggle = page.locator("#sync-child-locations");
  await expect(toggle).toHaveAttribute("aria-checked", "false");
  let writes = 0;
  await page.route(`**${path}`, async route => {
    if (route.request().method() !== "PUT") return route.continue();
    writes++;
    if (writes === 1) return route.fulfill({ status: 500, json: { error: "Synthetic update failure" } });
    await route.continue();
  });
  await toggle.click();
  if (adaptiveDetail) {
    const save = page.getByRole("button", { name: "Save changes", exact: true });
    await save.click();
    await expect.poll(() => writes).toBe(1);
    await expect(toggle).toHaveAttribute("aria-checked", "true");
    expect((await f.read(f.a)).syncChildEntityLocations).toBe(false);
    await page.getByRole("button", { name: "Retry original save" }).click();
    await expect(page).toHaveURL(`/item/${f.a}`);
    expect(writes).toBe(2);
    expect((await f.read(f.a)).syncChildEntityLocations).toBe(true);
    return;
  }
  await expect.poll(() => writes).toBe(1);
  await expect(toggle).toHaveAttribute("aria-checked", "false");
  const saved = page.waitForResponse(
    response => response.request().method() === "PUT" && response.url().endsWith(path)
  );
  await toggle.click();
  expect((await saved).ok()).toBeTruthy();
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  expect((await f.read(f.a)).syncChildEntityLocations).toBe(true);
});

test("location attachment metadata retries the refresh without repeating a committed update", async ({ page }) => {
  const f = await fixture(page);
  const entity = entityPath(f.location);
  const uploaded = await page.request.post(`${entity}/attachments`, {
    multipart: {
      name: "Location metadata fixture",
      file: { name: "location-metadata.txt", mimeType: "text/plain", buffer: Buffer.from("Synthetic location note") },
    },
  });
  expect(uploaded.ok()).toBeTruthy();
  const attachment = (await uploaded.json()).attachments[0];
  const metadata = `${entity}/attachments/${attachment.id}/metadata`;
  let writes = 0;
  let failedLoad = false;
  let failedRefresh = false;
  await page.route(`**${metadata}`, async route => {
    if (route.request().method() === "PATCH") writes++;
    if (route.request().method() === "GET" && !failedLoad) {
      failedLoad = true;
      await route.abort("failed");
    } else {
      await route.continue();
    }
  });
  await page.route(
    url => url.pathname === entity,
    async route => {
      if (writes && !failedRefresh && route.request().method() === "GET") {
        failedRefresh = true;
        await route.abort("failed");
      } else {
        await route.continue();
      }
    }
  );

  await page.goto(`/location/${f.location}/edit`);
  await page.locator(`#attachment-${attachment.id}`).getByRole("button", { name: "Edit", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Attachment Edit" });
  await expect(dialog.getByRole("alert")).toContainText("Could not load attachment details");
  await dialog.getByRole("button", { name: /Reload/ }).click();
  await dialog.getByRole("textbox", { name: "Attachment Title" }).fill("Updated metadata title");
  await dialog.getByRole("button", { name: "Update", exact: true }).click();
  await expect(dialog.getByRole("alert")).toContainText("Changes were saved");
  await dialog.getByRole("button", { name: "Retry", exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page.locator(`#attachment-${attachment.id}`)).toContainText("Updated metadata title");
  expect(writes).toBe(1);
  const stored = await page.request.get(metadata);
  expect((await stored.json()).title).toBe("Updated metadata title");
});

test("location deletion only navigates after a 204 response", async ({ page }) => {
  const f = await fixture(page);
  const types = await (await page.request.get("/api/v1/entity-types")).json();
  const created = await page.request.post("/api/v1/entities", {
    data: {
      name: "Empty disposable location",
      entityTypeId: types.find((type: { isLocation: boolean }) => type.isLocation).id,
      quantity: 1,
    },
  });
  expect(created.ok()).toBeTruthy();
  const { id } = await created.json();
  let attempts = 0;
  await page.route(`**${entityPath(id)}`, async route => {
    if (route.request().method() !== "DELETE") return route.continue();
    attempts++;
    if (attempts === 1) return route.fulfill({ status: 200, contentType: "text/html", body: "<html></html>" });
    await route.continue();
  });
  const path = `/location/${id}`;
  await page.goto(path);
  const deleteLocation = () => page.getByRole("button", { name: "Delete", exact: true }).click();
  await deleteLocation();
  await confirm(page).click();
  await expect.poll(() => attempts).toBe(1);
  await expect(page).toHaveURL(path);
  await expect(page.getByText("Failed to delete location", { exact: false }).first()).toBeVisible();
  await deleteLocation();
  await confirm(page).click();
  await expect(page).toHaveURL("/locations");
  expect((await page.request.get(entityPath(id))).status()).toBe(404);
  expect((await page.request.get(entityPath(f.location))).status()).toBe(200);
});

test("a queued reload cannot poison a later visit after the shell unmounts", async ({ page }) => {
  const f = await fixture(page);
  await f.show(f.a);
  const started = Promise.withResolvers<void>();
  const release = Promise.withResolvers<void>();
  await page.route(
    url => url.pathname === entityPath(f.a),
    async route => {
      if (route.request().method() === "PATCH") {
        started.resolve();
        await release.promise;
      }
      await route.continue();
    }
  );
  const committed = page.waitForResponse(
    response => new URL(response.url()).pathname === entityPath(f.a) && response.request().method() === "PATCH"
  );
  const heading = page.getByRole("heading", { name: "Route fixture B", exact: true });
  try {
    await page.getByRole("button", { name: "Increase quantity" }).click();
    await started.promise;
    await navigate(page, `/item/${f.b}`);
    await expect(heading).toBeVisible();
    await navigate(page, "/home");
    await expect(heading).toHaveCount(0);
  } finally {
    release.resolve();
  }
  expect((await committed).ok()).toBeTruthy();
  await flush(page);
  await navigate(page, `/item/${f.b}`);
  await expect(heading).toBeVisible();
  expect((await f.read(f.a)).quantity).toBe(2);
});
