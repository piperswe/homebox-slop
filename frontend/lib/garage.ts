import { garageFormatLocale } from "./garage-ownership";
import type { EntityDeletionPreview, GarageVehicleKind, VehicleActivity } from "./api/types/data-contracts";

export function vehicleKindName(
  kinds: GarageVehicleKind[],
  key: string | null | undefined,
  t: (key: string) => string,
  te: (key: string, locale?: string) => boolean
) {
  if (!key) return "";
  const translation = `garage.kinds.${key}`;
  return te(translation) || te(translation, "en")
    ? t(translation)
    : (kinds.find(kind => kind.key === key)?.name ?? key);
}

export function garagePhotoURL(attachmentURL: string) {
  const url = new URL(attachmentURL, window.location.origin);
  url.searchParams.set("garagePhoto", "true");
  return url.href;
}

export function formatVehicleDate(event: VehicleActivity, locale: string, timeZone = "UTC") {
  const dateOnly = ["sold", "purchased", "maintenance", "disposition"].includes(event.kind);
  return new Intl.DateTimeFormat(garageFormatLocale(locale), {
    dateStyle: "medium",
    timeZone: dateOnly ? "UTC" : timeZone,
  }).format(new Date(event.at));
}

export function hasGarageDeletionHistory(preview: EntityDeletionPreview | null | undefined): boolean {
  return Boolean(
    preview?.ownershipRecords ||
    preview?.garageCorrections ||
    preview?.vehicleProfiles ||
    preview?.usageMeters ||
    preview?.energyEvents ||
    preview?.serviceVisits ||
    preview?.serviceAppointments ||
    preview?.historicalServices ||
    preview?.equipmentRoles ||
    preview?.schedulePlans ||
    preview?.scheduleContexts ||
    preview?.scheduleConditions ||
    preview?.garageDocuments ||
    preview?.garageProvenance ||
    preview?.garageCoverageTerms ||
    preview?.garageRenewalTerms ||
    preview?.garagePlatePeriods ||
    preview?.issues ||
    preview?.inspectionChecklists ||
    preview?.inspections ||
    preview?.restorationProjects
  );
}
