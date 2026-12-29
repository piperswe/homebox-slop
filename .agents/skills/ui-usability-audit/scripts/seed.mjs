// Fills the demo account with varied, realistic records and writes their IDs.
//   node seed.mjs <run-dir>
// Once per run folder. A failed request is reported and makes the script exit 1
// without ids.json: the API has changed. Correct the request here, then start
// again with a new run folder.
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { frontend, openRun } from "./app.mjs";

const [dir] = process.argv.slice(2);
const { url, session } = await openRun(dir);
const idsFile = `${dir}/ids.json`;
if (existsSync(idsFile)) throw new Error(`${dir} is already seeded`);
const headers = {
  Authorization: session.token,
  "content-type": "application/json",
};
const key = () => crypto.randomUUID();
let failures = 0;
async function call(method, path, body) {
  const form = body instanceof FormData;
  const response = await fetch(`${url}/api/v1${path}`, {
    method,
    headers: form ? { Authorization: session.token } : headers,
    body: form ? body : body && JSON.stringify(body),
  });
  const text = await response.text();
  if (!response.ok) {
    failures++;
    console.error("FAILED", method, path, response.status, text.slice(0, 300));
    return {};
  }
  return text ? JSON.parse(text) : {};
}
const get = path => call("GET", path);
const post = (path, body) => call("POST", path, body);
const put = (path, body) => call("PUT", path, body);
/** The date `offset` days from today, so that "overdue" and "soon" stay true. */
const day = offset => {
  const date = new Date();
  date.setDate(date.getDate() + offset);
  return date.toLocaleDateString("en-CA"); // YYYY-MM-DD, in local time as in the browser
};

// The server answers before its own six demo items are in.
for (let tries = 0; (await get("/entities?pageSize=10&isLocation=false")).total < 6; tries++) {
  if (tries > 30) throw new Error("the demo items did not appear");
  await new Promise(resolve => setTimeout(resolve, 500));
}

await put("/groups", {
  name: "Maple Street House",
  currency: "USD",
  cablesEnabled: true,
  garage: { enabled: true, timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone },
});
const types = await get("/entity-types");
const locationType = types.find(type => type.isLocation).id;
const itemType = types.find(type => !type.isLocation).id;

const location = async (name, parentId, description = "") =>
  (
    await post("/entities", {
      name,
      quantity: 1,
      entityTypeId: locationType,
      parentId,
      description,
    })
  ).id;
const house = await location("House", undefined, "Main house");
const workshop = await location("Workshop", await location("Basement", house), "Tools and electronics bench");
const shelf = await location("Shelf B", workshop);
const bin = await location("Bin 14 – USB & video adapters", shelf, "Clear 6 qt bin");
const attic = await location("Attic", house);
const shed = await location("Garden shed");
const longLocation = await location("Storage unit #204, Lakeside Self Storage, 4410 N. Industrial Parkway");

const tag = async (name, color = "", icon = "", parentId) =>
  (await post("/tags", { name, color, icon, description: "", parentId })).id;
const electronics = await tag("Electronics", "#2563eb", "mdi-laptop");
const tools = await tag("Tools", "#ea580c", "mdi-hammer");
const camera = await tag("Camera gear", "#7c3aed", "mdi-camera", electronics);
const fragile = await tag("Fragile", "#facc15");
await tag("Loaned out");

async function item(name, fields = {}, { parentId = workshop, tagIds = [] } = {}) {
  const { quantity = 1, description = "" } = fields;
  const { id } = await post("/entities", {
    name,
    quantity,
    description,
    parentId,
    tagIds,
    entityTypeId: itemType,
  });
  if (id && Object.keys(fields).length) {
    const saved = await get(`/entities/${id}`);
    await put(`/entities/${id}`, {
      ...saved,
      entityTypeId: itemType,
      parentId,
      tagIds,
      ...fields,
    });
  }
  return id;
}

// Everything filled in: fields of each kind, notes, photo, link, a warranty about to end.
const full = await item(
  "Sony α7 IV mirrorless camera",
  {
    description: "Full-frame body with 28-70 mm kit lens",
    manufacturer: "Sony",
    modelNumber: "ILCE-7M4",
    serialNumber: "SN-4418820",
    insured: true,
    purchasePrice: 2499.99,
    purchaseFrom: "B&H Photo",
    purchaseDate: day(-400),
    warrantyExpires: day(12),
    warrantyDetails: "Extended 2-year plan",
    notes: "**Sensor cleaned** in June.\n\n- Spare battery in side pocket\n- Strap is third-party",
    fields: [
      { type: "text", name: "Shutter count", textValue: "18,204" },
      { type: "boolean", name: "Lent to Sam", booleanValue: true },
      { type: "number", name: "Batteries", numberValue: 3 },
    ],
  },
  { tagIds: [electronics, camera, fragile] },
);
const photo = new FormData();
photo.append(
  "file",
  new Blob([readFileSync(`${frontend}public/pwa-512x512.png`)], {
    type: "image/png",
  }),
  "camera.png",
);
photo.append("type", "photo");
photo.append("primary", "true");
photo.append("name", "camera.png");
await post(`/entities/${full}/attachments`, photo);
await post(`/entities/${full}/attachments/external`, {
  source_type: "link",
  external_id: "https://example.test/receipt",
  title: "Purchase receipt",
  attachment_type: "receipt",
});

// Almost nothing filled in, which is what most items look like.
const plain = await item("Extension cord");
const drill = await item(
  "Cordless drill",
  {
    manufacturer: "DeWalt",
    purchasePrice: 129,
    purchaseDate: day(-900),
    lifetimeWarranty: true,
    insured: true,
  },
  { tagIds: [tools] },
);
await item(
  "Stand mixer",
  {
    purchasePrice: 449.95,
    purchaseDate: day(-1200),
    warrantyExpires: day(-60),
  },
  { parentId: house },
);
await item("AA batteries", { quantity: 48 }, { parentId: bin });
await item(
  "Christmas lights – warm white, 100 ft, 200 LEDs, outdoor rated, spare fuses taped to the plug end",
  { quantity: 6, purchasePrice: 18.5 },
  { parentId: attic, tagIds: [fragile] },
);
await item(
  "Old laptop",
  {
    purchasePrice: 1100,
    soldTo: "Private buyer",
    soldPrice: 180,
    soldDate: day(-30),
  },
  { parentId: bin },
);
await item("Broken blender", { archived: true }, { parentId: longLocation });
// Enough for a second page of results.
for (let i = 1; i <= 38; i++) {
  await item(`Storage box ${i}`, i % 4 ? {} : { purchasePrice: 12.5 }, {
    parentId: longLocation,
  });
}

await post(`/entities/${drill}/maintenance`, {
  name: "Replace brushes",
  scheduledDate: day(-5),
  cost: "14.00",
});
await post(`/entities/${full}/maintenance`, {
  name: "Sensor cleaning",
  completedDate: day(-190),
  cost: "60.00",
});
await post(`/entities/${full}/maintenance`, {
  name: "Sensor cleaning",
  scheduledDate: day(20),
  cost: "60.00",
});

await post("/templates", {
  name: "Power tool",
  description: "Cordless tools",
  defaultQuantity: 1,
  defaultInsured: true,
  defaultTagIds: [tools],
  fields: [{ type: "text", name: "Battery platform", textValue: "20V" }],
  includePurchaseFields: true,
  includeWarrantyFields: true,
});
await post("/label-templates", {
  name: "Shelf label",
  description: "24 mm tape for shelves",
  width: 62,
  height: 24,
  dpi: 300,
  outputFormat: "png",
  isShared: true,
  canvasData: { version: "6.0.0", objects: [] },
});
await post("/notifiers", {
  name: "House Discord",
  url: "discord://token@id",
  isActive: false,
});
await post("/groups/invitations", {
  uses: 3,
  expiresAt: new Date(Date.now() + 7 * 864e5).toISOString(),
});
await post("/users/self/api-keys", {
  name: "Home Assistant",
  cableScope: "read",
});
for (const [offset, total, itemCount] of [
  [-120, 6400, 25],
  [-60, 7050, 31],
  [-30, 8300, 40],
]) {
  await post("/value/history", {
    date: day(offset),
    total,
    household: total + 500,
    itemCount,
  });
}

const cable = await item("USB4 cable 1 m", { purchasePrice: 29 }, { parentId: bin, tagIds: [electronics] });
await put(`/entities/${cable}/cable-profile`, {
  requestKey: key(),
  profile: {
    kind: "cable",
    lengthMm: 1000,
    lengthEvidence: "marked",
    colors: "Black",
    endpoints: ["A", "B"].map(label => ({
      label,
      id: key(),
      connector: "usb.c",
      role: "unknown",
      termination: "plug",
    })),
  },
});

const vehicle = await item(
  "2018 Volvo V60",
  {
    manufacturer: "Volvo",
    purchasePrice: 24500,
    purchaseDate: day(-2000),
    insured: true,
  },
  { parentId: house },
);
const garage = `/entities/${vehicle}`;
await put(`${garage}/vehicle`, {
  kind: "automobile",
  modelYear: 2018,
  drivetrain: "awd",
  requestKey: key(),
});
const odometer = await post(`${garage}/meters`, {
  name: "Odometer",
  dimension: "distance",
  mode: "counter",
  displayUnit: "mi",
  primary: true,
  annualUse: "11000",
  requestKey: key(),
});
for (const [offset, rawValue] of [
  [-200, "36100"],
  [-90, "39000"],
  [-5, "41820"],
]) {
  await post(`${garage}/meters/${odometer.id}/readings`, {
    requestKey: key(),
    at: { date: day(offset), order: 1 },
    rawValue,
    unit: "mi",
  });
}
const provider = await post("/garage/providers", {
  name: "North Loop Auto",
  contact: "555-0142",
  requestKey: key(),
});
await post(`${garage}/visits`, {
  requestKey: key(),
  title: "40,000-mile service",
  date: day(-80),
  notes: "Oil and filter changed.",
  providerId: provider.id,
  payer: "current_owner",
  costKind: "actual",
  currency: "usd",
  totalMinor: 18500,
  lines: [
    {
      operationKey: "engine_oil.replace",
      operationRevision: 1,
      answers: {},
      amountMinor: 18500,
    },
  ],
});
const plan = await post(`${garage}/schedules`, {
  name: "Volvo maintenance",
  basis: "manufacturer",
  enabled: true,
  requestKey: key(),
});
await post(`${garage}/schedules/${plan.id}/rules`, {
  name: "Annual inspection",
  target: { operation: "vehicle.inspect", effect: "inspection_recorded" },
  operationRevision: 1,
  mode: "rolling",
  confirmed: true,
  limits: [{ variant: "subsequent", months: 12 }],
  requestKey: key(),
});
await post(`${garage}/issues`, {
  requestKey: key(),
  title: "Vibration at highway speed",
  severity: "high",
  symptoms: "Above 65 mph",
  firstDate: day(-28),
});
await post(`${garage}/ownership-costs/expenses`, {
  requestKey: key(),
  date: day(-240),
  title: "Registration",
  kind: "expense",
  category: "registration",
  currency: "usd",
  amountMinor: 18900,
});
await post(`${garage}/ownership-costs/valuations`, {
  requestKey: key(),
  date: day(-60),
  amountMinor: 1890000,
  source: "KBB",
});

const { assetId } = await get(`/entities/${full}`);
const ids = {
  item: { full, plain, cable, vehicle },
  location: { workshop, long: longLocation },
  tag: { electronics },
  template: { template: (await get("/templates"))[0]?.id },
  "label-templates": { label: (await get("/label-templates"))[0]?.id },
  garage: { vehicle },
  assets: { asset: assetId },
  a: { asset: assetId },
  label: { electronics },
};
if (failures) {
  console.error(`${failures} requests failed`);
  process.exit(1);
}
writeFileSync(idsFile, JSON.stringify(ids, null, 2));
console.log("Seeded", idsFile);
