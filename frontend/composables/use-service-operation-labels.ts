import { useI18n } from "vue-i18n";
import type { GarageOperationDefinition } from "~/lib/api/types/data-contracts";

type OperationDisplay = { displayLabel?: string | null; labelVariant?: string | null };

export function useServiceOperationLabels() {
  const { t, te } = useI18n();

  function operationLabel(operation: Pick<GarageOperationDefinition, "key" | "label">, display: OperationDisplay = {}) {
    const key = `service_log.catalog.${operation.key}`;
    const contextual = `${key}_${display.labelVariant}`;
    if (display.labelVariant && te(contextual)) return t(contextual);
    return display.displayLabel || (te(key) ? t(key) : operation.label);
  }

  function operationFieldLabel(operation: string, field: { id: string; label: string }) {
    const key = `service_log.field_labels.${operation}.${field.id}`;
    return te(key) ? t(key) : field.label;
  }

  function operationFieldHint(operation: string, field: string) {
    const key = `service_log.field_hints.${operation}.${field}`;
    return te(key) ? t(key) : undefined;
  }

  return { operationLabel, operationFieldLabel, operationFieldHint };
}
