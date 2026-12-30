import { useI18n } from "vue-i18n";
import type { CableResult, CablesConnector, CablesProperty } from "~/lib/api/types/data-contracts";
import { formatCableQuantity } from "~/lib/cable-quantity";
import { knownKeys } from "~/lib/cable-tests";

export function useCableDisplay() {
  const { t, te } = useI18n();

  function optionLabel(code: string, fallback = code) {
    const key = "cables.values." + code;
    return te(key, "en") ? t(key) : fallback;
  }

  function propertyLabel(code: string, properties?: readonly CablesProperty[]) {
    const key = "cables.properties." + code.replaceAll(".", "_");
    return te(key, "en") ? t(key) : (properties?.find(p => p.key === code)?.label ?? code);
  }

  function connectorLabel(key: string, connectors: readonly CablesConnector[] = []) {
    return connectors.find(c => c.key === key)?.label ?? t("cables.ui.unavailable_connector", { key });
  }

  function quantity(value: number, unit: string) {
    const formatted = formatCableQuantity(value, unit, getLocaleCode());
    return [formatted.values[0], formatted.unit].filter(Boolean).join(" ");
  }

  function length(value: number | null | undefined) {
    return value == null ? t("cables.ui.unknown_length") : quantity(value, "mm");
  }

  /** What is left on a spool. Its original length says nothing about that. */
  function remaining(value: number | null | undefined) {
    return t("cables.ui.remaining", { length: value == null ? t("cables.ui.not_recorded") : quantity(value, "mm") });
  }

  function observationValue(result: CableResult) {
    let value = result.keyValue ?? result.members?.join(", ");
    if (result.keyValue && knownKeys[result.property]?.includes(result.keyValue)) {
      value = optionLabel(result.keyValue);
    }
    if (result.numberValue != null) {
      // The property label already identifies the count (for example, Conductors).
      value = quantity(result.numberValue, result.unit === "count" ? "" : result.unit);
    } else if (result.boolValue != null) {
      value = t(result.boolValue ? "global.yes" : "global.no");
    } else if (result.mode) {
      const { width, height, refreshMhz, hdr, chroma, depthBits } = result.mode;
      value = [
        width + "×" + height,
        quantity(refreshMhz, "mHz"),
        hdr,
        chroma,
        depthBits ? quantity(depthBits, "bit") : "",
      ]
        .filter(Boolean)
        .join(" ");
    } else if (result.range) {
      const { lower, upper, lowerInclusive, upperInclusive } = result.range;
      const { values, unit } = formatCableQuantity([lower, upper], result.unit, getLocaleCode());
      const bounds = (lowerInclusive ? "[" : "(") + values.join(" – ") + (upperInclusive ? "]" : ")");
      value = [bounds, unit].filter(Boolean).join(" ");
    }
    return value;
  }

  function observationFlags(result: CableResult) {
    return [
      result.verified && t("cables.values.verified"),
      result.conflict && t("cables.ui.conflict"),
      result.needsRetest && t("cables.ui.needs_retest"),
      result.corrected && t("cables.ui.corrected"),
    ].filter(Boolean);
  }

  function observation(result: CableResult, properties?: readonly CablesProperty[]) {
    return [
      propertyLabel(result.property, properties),
      observationValue(result),
      optionLabel(result.source),
      optionLabel(result.status),
      optionLabel(result.outcome),
      ...observationFlags(result),
    ]
      .filter(Boolean)
      .join(" · ");
  }

  return {
    optionLabel,
    propertyLabel,
    connectorLabel,
    quantity,
    length,
    remaining,
    observation,
    observationValue,
    observationFlags,
  };
}
