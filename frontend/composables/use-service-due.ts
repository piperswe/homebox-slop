import { useI18n } from "vue-i18n";
import { GarageScheduleState, type GarageServicePlanProgress } from "~/lib/api/types/data-contracts";
import { usageDecimal } from "~/lib/garage-usage";

const urgent = [
  GarageScheduleState.ScheduleOverdue,
  GarageScheduleState.ScheduleDue,
  GarageScheduleState.ScheduleDueSoon,
];

/** What says when a service is due. A status has it, and so has the next work of an item. */
type ServiceDue = Pick<GarageServicePlanProgress, "state"> & {
  [key in "calendar" | "window" | "usage" | "reasons"]?: GarageServicePlanProgress[key] | null;
};

/** Says in a few words when a service is due, or what is missing to know it. */
export function useServiceDue() {
  const { t, te, locale } = useI18n();

  function reasonText(reasons: string[]) {
    return reasons
      .map(reason => {
        const path = `garage.schedules.reason.${reason}`;
        return te(path) ? t(path) : reason.replaceAll("_", " ");
      })
      .reduce((text, next) => (text ? `${text}${/\p{P}$/u.test(text) ? "" : " ·"} ${next}` : next), "");
  }

  function calendarText({ calendar, window }: ServiceDue) {
    const due = calendar?.due ?? window;
    if (!due?.earliest && !due?.latest) return "";
    // A service can also be due by its usage or within a range of days. Only a known day can be today.
    const left = calendar?.due && due.earliest === due.latest ? calendar.remainingDays : undefined;
    if (left && left.minimum === 0 && left.maximum === 0) return t("garage.schedules.due_today");
    return t("garage.schedules.due_on", { date: fmtDateRange(due.earliest, due.latest) });
  }

  /** Between which days a service is due, if one of them can have passed already. */
  function possibleDates(status: ServiceDue) {
    return status.reasons?.includes("within_due_date_range") ? calendarText(status) : "";
  }

  function usageText({ usage }: ServiceDue) {
    if (!usage) return "";
    // After a gap in the readings, only the least possible use is known.
    if (!usage.remaining) {
      if (usage.state === GarageScheduleState.ScheduleDue) return t("garage.schedules.usage_reached");
      if (usage.state !== GarageScheduleState.ScheduleOverdue) return "";
      return t("garage.schedules.usage_past", {
        amount: usageDecimal(usage.threshold, locale.value),
        unit: t(`garage.usage.units.${usage.unit}`, usage.unit),
      });
    }
    const amount = usageDecimal(usage.remaining.replace(/^-/, ""), locale.value);
    const unit = t(`garage.usage.units.${usage.unit}`, usage.unit);
    if (/^-?0*(\.0*)?$/.test(usage.remaining)) return t("garage.schedules.usage_reached");
    return t(usage.remaining.startsWith("-") ? "garage.schedules.usage_over" : "garage.schedules.usage_left", {
      amount,
      unit,
    });
  }

  function dueText(status: ServiceDue) {
    const reasons = reasonText(status.reasons ?? []);
    // One limit is not known, so the date of the other is not when it is due.
    if (status.state === GarageScheduleState.ScheduleReview && reasons)
      return [possibleDates(status), reasons].filter(Boolean).join(" · ");
    const parts = [
      { state: status.calendar?.due ? status.calendar.state : status.state, text: calendarText(status) },
      { state: status.usage?.state, text: usageText(status) },
    ].filter(part => part.text);
    // Of two limits, name the one that is reached: the other can be months away.
    const deciding = urgent.includes(status.state) ? parts.filter(part => part.state === status.state) : parts;
    const join = (texts: typeof parts) => texts.map(part => part.text).join(" · ");
    return join(deciding) || reasons || join(parts);
  }

  return { dueText, possibleDates, reasonText };
}
