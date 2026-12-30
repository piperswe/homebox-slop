import { useI18n } from "vue-i18n";
import { GarageScheduleState, type GarageServicePlanProgress } from "~/lib/api/types/data-contracts";
import { usageDecimal } from "~/lib/garage-usage";

const urgent = [
  GarageScheduleState.ScheduleOverdue,
  GarageScheduleState.ScheduleDue,
  GarageScheduleState.ScheduleDueSoon,
];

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

  function calendarText({ calendar, window }: GarageServicePlanProgress) {
    const due = calendar?.due ?? window;
    if (!due?.earliest && !due?.latest) return "";
    // A service can also be due by its usage or within a range of days. Only a known day can be today.
    const left = calendar?.due && due.earliest === due.latest ? calendar.remainingDays : undefined;
    if (left && left.minimum === 0 && left.maximum === 0) return t("garage.schedules.due_today");
    return t("garage.schedules.due_on", { date: fmtDateRange(due.earliest, due.latest) });
  }

  function usageText({ usage }: GarageServicePlanProgress) {
    if (!usage?.remaining) return "";
    const amount = usageDecimal(usage.remaining.replace(/^-/, ""), locale.value);
    const unit = t(`garage.usage.units.${usage.unit}`, usage.unit);
    if (/^-?0*(\.0*)?$/.test(usage.remaining)) return t("garage.schedules.usage_reached");
    return t(usage.remaining.startsWith("-") ? "garage.schedules.usage_over" : "garage.schedules.usage_left", {
      amount,
      unit,
    });
  }

  function dueText(status: GarageServicePlanProgress) {
    const parts = [
      { state: status.calendar?.due ? status.calendar.state : status.state, text: calendarText(status) },
      { state: status.usage?.state, text: usageText(status) },
    ].filter(part => part.text);
    // Of two limits, name the one that is reached: the other can be months away.
    const deciding = urgent.includes(status.state) ? parts.filter(part => part.state === status.state) : parts;
    const texts = (deciding.length ? deciding : parts).map(part => part.text);
    return texts.length ? texts.join(" · ") : reasonText(status.reasons ?? []);
  }

  return { dueText, reasonText };
}
