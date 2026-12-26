import { describe, expect, it } from "vitest";
import { formatVehicleDate, vehicleKindName } from "./garage";
import { isGarageRequest } from "./offline/garage";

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
    expect(vehicleKindName([], "automobile", () => "Auto")).toBe("Auto");
    expect(vehicleKindName([], "fixture-tricycle", key => key)).toBe("fixture-tricycle");
  });

  it.each([
    "/api/v1/garage",
    "/boxes/api/v1/garage/definitions",
    "/api/v1/entities/item/vehicle?identifiers=true",
    "/api/v1/entities/item/connectors",
    "/boxes/api/v1/entities/item/connector-drafts/draft",
    "/api/v1/garage/integration/summary",
    "/api/v1/entities/item/appointments?limit=10",
    "/boxes/api/v1/entities/item/appointments/booking",
    "/api/v1/entities/item/attachments/photo?garagePhoto=true",
  ])("fetches sensitive Garage reads through the network %s", path => {
    expect(isGarageRequest({ url: new URL(path, "http://localhost") })).toBe(true);
  });

  it("keeps the existing inventory routes outside the Garage cache rule", () => {
    expect(isGarageRequest({ url: new URL("http://localhost/api/v1/entities/item") })).toBe(false);
    expect(isGarageRequest({ url: new URL("http://localhost/api/v1/entities/item/attachments/photo") })).toBe(false);
  });
});
