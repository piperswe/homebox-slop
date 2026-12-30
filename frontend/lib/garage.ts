import type { EntityDeletionPreview, GarageVehicleKind } from "./api/types/data-contracts";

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

/** The drivetrain is free text. Only the common short forms get the capitals they are known by. */
export function drivetrainName(value: string) {
  return /^(awd|fwd|rwd|[24]wd|4x4)$/i.test(value.trim()) ? value.trim().toUpperCase().replace("X", "x") : value;
}

export function garagePhotoURL(attachmentURL: string) {
  const url = new URL(attachmentURL, window.location.origin);
  url.searchParams.set("garagePhoto", "true");
  return url.href;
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
