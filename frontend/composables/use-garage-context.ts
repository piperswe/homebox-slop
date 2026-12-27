import { useI18n } from "vue-i18n";
import { baseRoute } from "~~/lib/api/base";
import type { ComponentView, InstallationView } from "~~/lib/api/types/data-contracts";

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
  return useCollectionFeature("garage-navigation");
}

export function useCableNavigation() {
  return useCollectionFeature("cable-navigation");
}

function useCollectionFeature(key: string) {
  const { tenant, session } = useGarageContext();
  const settings = useState<{ tenant: string; session: string; enabled: boolean } | null>(key, () => null);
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

export function useConfirmGarageSale() {
  const { t } = useI18n();
  const { tenant, session } = useGarageContext();
  const api = useUserApi();
  const confirm = useConfirm();

  return async (id: string, day: string, response: { status: number; data: unknown } | null | undefined) => {
    const groupId = tenant.value;
    const user = session.value;
    if (
      !groupId ||
      !user ||
      !day ||
      response?.status !== 409 ||
      (response.data as { error?: string } | undefined)?.error !==
        "review fitted and retained components before recording the sale"
    )
      return;

    async function fitted(itemId: string) {
      const rows: InstallationView[] = [];
      let cursor: string | undefined;
      do {
        const result = await api.garage.installations(groupId!, itemId, cursor);
        if (result.error || tenant.value !== groupId || session.value !== user) return;
        rows.push(
          ...result.data.installations.filter(
            row => !row.voided && row.start.date <= day && (!row.end || row.end.date > day)
          )
        );
        cursor = result.data.nextCursor ?? undefined;
      } while (cursor);
      return rows;
    }

    const retained = await fitted(id);
    if (!retained || retained.some(row => row.partId === id)) return;
    const included = [...retained];
    const mounted = new Set([id, ...retained.map(row => row.partId)]);
    // A sold assembly carries every component fitted inside it on the sale
    // date. Only the direct installation revisions are submitted to the
    // server, but descendants must not appear in the independently kept set.
    for (let index = 0; index < included.length; index++) {
      const children = await fitted(included[index]!.partId);
      if (!children) return;
      for (const child of children) {
        if (child.hostId !== included[index]!.partId || mounted.has(child.partId)) continue;
        mounted.add(child.partId);
        included.push(child);
      }
    }
    let cursor: string | null | undefined;
    const kept: ComponentView[] = [];
    do {
      const result = await api.garage.components(groupId, id, cursor ?? undefined);
      if (result.error || tenant.value !== groupId || session.value !== user) return;
      kept.push(...result.data.components.filter(part => part.partId !== id && !mounted.has(part.partId)));
      cursor = result.data.nextCursor;
    } while (cursor);

    if (!retained.length && !kept.length) return;
    const message = [
      included.length ? t("garage_parts.sale_confirm", { names: included.map(row => row.partName).join(", ") }) : "",
      kept.length ? t("garage_parts.sale_keep", { names: kept.map(row => row.name).join(", ") }) : "",
    ]
      .filter(Boolean)
      .join(" ");
    const { isCanceled } = await confirm.open({
      message,
      href: baseRoute(`/garage/${id}`),
    });
    if (isCanceled || tenant.value !== groupId || session.value !== user) return;
    return {
      garageSaleIncludes: retained.map(row => ({ id: row.id, revision: row.revision })),
      garageSaleKeeps: kept.map(row => ({ partId: row.partId, revision: row.revision })),
    };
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
