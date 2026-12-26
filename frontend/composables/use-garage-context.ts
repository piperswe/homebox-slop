import { useI18n } from "vue-i18n";
import { baseRoute } from "~~/lib/api/base";

/** Scope transient Garage data to the active collection and signed-in session. */
export function useGarageContext() {
  const { selectedId } = useCollections();
  const preferences = useViewPreferences();
  const auth = useAuthContext();
  const { readOnly } = useConnectivity();
  const tenant = computed(() => selectedId.value ?? preferences.value.collectionId ?? null);
  const session = computed(() => (auth.token ? auth.attachmentToken || auth.user?.id || "session" : null));
  return { tenant, session, readOnly };
}

export function useGarageNavigation() {
  const { tenant, session } = useGarageContext();
  const settings = useState<{ tenant: string; session: string; enabled: boolean } | null>(
    "garage-navigation",
    () => null
  );
  const enabled = computed(
    () =>
      !!settings.value?.enabled && settings.value.tenant === tenant.value && settings.value.session === session.value
  );
  function setEnabled(groupId: string, enabled: boolean) {
    if (session.value && tenant.value === groupId) {
      settings.value = { tenant: groupId, session: session.value, enabled };
    }
  }
  return { enabled, setEnabled };
}

/** A 409 on an inventory write can require reviewing a vehicle's pending work. */
export function useConfirmGarageResume() {
  const { t } = useI18n();
  const { tenant, session } = useGarageContext();
  const api = useUserApi();
  const confirm = useConfirm();

  return async (id: string, response: { status: number; data: unknown } | null | undefined) => {
    const groupId = tenant.value;
    const user = session.value;
    const error = response?.data as { error?: string } | undefined;
    if (
      response?.status !== 409 ||
      error?.error !== "review pending work before returning this vehicle to Active" ||
      !groupId ||
      !user
    )
      return false;
    const vehicle = await api.garage.get(groupId, id);
    if (
      vehicle.error ||
      vehicle.data.groupId !== groupId ||
      !vehicle.data.profile ||
      vehicle.data.lifecycle === "active"
    )
      return false;
    if (tenant.value !== groupId || session.value !== user) return false;
    const { isCanceled } = await confirm.open({
      message: vehicle.data.scheduleProjectionLimited
        ? t("garage.resume_limited_confirm")
        : t("garage.resume_confirm", { count: vehicle.data.pendingMaintenance + (vehicle.data.pendingSchedules ?? 0) }),
      href: baseRoute(`/item/${id}/maintenance`),
    });
    return !isCanceled && tenant.value === groupId && session.value === user;
  };
}

/** Cancelled navigation must not surface a late response or an unhandled rejection. */
export async function garageRequest<T>(result: Promise<T>, signal: AbortSignal): Promise<T | undefined> {
  try {
    const response = await result;
    if (!signal.aborted) return response;
  } catch (error) {
    if (!signal.aborted) throw error;
  }
}
