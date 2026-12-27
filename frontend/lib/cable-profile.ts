import type { CablesEndpoint, CablesPath, CablesProfile } from "./api/types/data-contracts";

// getRandomValues is available on plain-HTTP LAN origins as well as HTTPS.
export function cableUUID(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6]! & 0x0f) | 0x40;
  bytes[8] = (bytes[8]! & 0x3f) | 0x80;
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, "0")).join("");
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join("-");
}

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
export function millimetres(value: number | "", unit: keyof typeof units) {
  return value === "" ? null : Math.round(value * units[unit]);
}
