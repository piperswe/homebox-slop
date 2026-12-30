import type { CablesEndpoint, CablesPath, CablesProfile } from "./api/types/data-contracts";

import { newUUID as cableUUID } from "./uuid";

export { cableUUID };

export const templates = {
  custom: ["unknown", "unknown"],
  "USB-C ↔ USB-C": ["usb.c", "usb.c"],
  "USB-A ↔ USB-C": ["usb.a", "usb.c"],
  RJ45: ["ethernet.8p8c", "ethernet.8p8c"],
  HDMI: ["hdmi.a", "hdmi.a"],
  "NEMA 5-15 → IEC C13": ["power.nema_5_15", "iec.c13"],
  adapter: ["unknown", "unknown"],
  bulk_wire_spool: [],
} as const;

export function endpoint(index: number, connector = "unknown"): CablesEndpoint {
  return {
    id: cableUUID(),
    label: index < 26 ? String.fromCharCode(65 + index) : String(index + 1),
    connector,
    role: "unknown",
    termination: connector === "unknown" ? "unknown" : "plug",
    subtype: "",
    details: "",
  };
}

export function pathBetween(from: string, to: string): CablesPath {
  return {
    id: cableUUID(),
    from,
    to,
    kind: "unknown",
    direction: "unknown",
    protocols: [],
    mapping: "",
    channels: [],
  };
}

export function newProfile(template: keyof typeof templates): CablesProfile {
  const endpoints = templates[template].map((key, i) => endpoint(i, key));
  if (template === "NEMA 5-15 → IEC C13") endpoints[1]!.termination = "receptacle";
  return {
    kind:
      template === "bulk_wire_spool" || template === "adapter"
        ? template
        : template === "RJ45"
          ? "patch_lead"
          : "cable",
    colors: "",
    construction: "unknown",
    shielding: "unknown",
    lengthEvidence: "unknown",
    environmentRating: "",
    jacket: "",
    reserved: false,
    endpoints,
    configurations: [],
    paths: [],
  };
}

export function removeEndpoint(p: CablesProfile, id: string) {
  p.endpoints = p.endpoints.filter(e => e.id !== id);
  p.paths = p.paths.filter(path => path.from !== id && path.to !== id);
  for (const config of p.configurations) config.tips = config.tips.filter(tip => tip.interfaceId !== id);
}

export const units = { mm: 1, cm: 10, m: 1000, in: 25.4, ft: 304.8 };
export type LengthUnit = keyof typeof units;
export function millimetres(value: number | "", unit: LengthUnit) {
  return value === "" ? null : Math.round(value * units[unit]);
}

/**
 * Stored millimetres as an amount to edit: in the first unit that gives back exactly the same
 * millimetres, with as few decimals as that takes. 1829 mm is 6 ft, as a cable of 6 ft is saved.
 */
export function editableLength(mm: number, preferred: LengthUnit): { value: number; unit: LengthUnit } {
  for (const unit of [preferred, ...(["m", "cm", "mm"] as const)]) {
    for (let decimals = 0; decimals <= 3; decimals++) {
      const value = Number((mm / units[unit]).toFixed(decimals));
      if (millimetres(value, unit) === mm) return { value, unit };
    }
  }
  return { value: mm, unit: "mm" };
}
