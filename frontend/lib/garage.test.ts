import { describe, expect, it } from "vitest";
import { formatVehicleDate, vehicleKindName } from "./garage";
import { isGarageRequest } from "./offline/garage";

it.each([
  "/api/v1/entities/item/detail-context",
  "/homebox/api/v1/entities/item/detail-context/activity?cursor=older",
  "/api/v1/entities/item/detail-context/work",
  "/api/v1/entities/item/detail-edit",
  "/api/v1/entities/item/garage-ownership",
  "/api/v1/entities/item/garage-ownership/documents?category=title",
  "/api/v1/entities/item/attachments/file?garageEvidence=true",
  "/api/v1/garage/warranties",
])("keeps private ownership data out of the service worker cache: %s", path => {
  expect(isGarageRequest({ url: new URL(path, "http://localhost") })).toBe(true);
});

describe("Garage presentation", () => {
  it("preserves the calendar day of a dated inventory observation", () => {
    expect(formatVehicleDate({ kind: "sold", at: "2020-04-16T00:00:00Z" }, "en-US", "America/Chicago")).toBe(
      "Apr 16, 2020"
    );
    expect(formatVehicleDate({ kind: "enabled", at: "2020-04-16T00:00:00Z" }, "en-US", "America/Chicago")).toBe(
      "Apr 15, 2020"
    );
  });

  it("uses stable kind keys for translation and future kind display", () => {
    expect(
      vehicleKindName(
        [],
        "automobile",
        () => "Auto",
        () => true
      )
    ).toBe("Auto");
    expect(
      vehicleKindName(
        [],
        "fixture-tricycle",
        key => key,
        () => false
      )
    ).toBe("fixture-tricycle");
  });

  it.each([
    "/api/v1/garage",
    "/boxes/api/v1/garage/definitions",
    "/api/v1/entities/item/vehicle?identifiers=true",
    "/boxes/api/v1/entities/item/appointments",
    "/api/v1/entities/item/connectors",
    "/boxes/api/v1/entities/item/connector-drafts/draft",
    "/api/v1/garage/integration/summary",
    "/api/v1/entities/item/appointments?limit=10",
    "/boxes/api/v1/entities/item/appointments/booking",
    "/api/v1/entities/item/installations",
    "/api/v1/entities/item/components",
    "/api/v1/entities/item/tire-sets",
    "/api/v1/entities/item/wheel-item",
    "/api/v1/entities/item/wheel-measurements",
    "/api/v1/entities/item/attachments/photo?garagePhoto=true",
    "/api/v1/entities/item/energy?includeStations=true",
    "/api/v1/entities/item/energy/sources",
  ])("fetches sensitive Garage reads through the network %s", path => {
    expect(isGarageRequest({ url: new URL(path, "http://localhost") })).toBe(true);
  });

  it("keeps the existing inventory routes outside the Garage cache rule", () => {
    expect(isGarageRequest({ url: new URL("http://localhost/api/v1/entities/item") })).toBe(false);
    expect(isGarageRequest({ url: new URL("http://localhost/api/v1/entities/item/attachments/photo") })).toBe(false);
  });
});
