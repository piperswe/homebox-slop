import type { InjectionKey } from "vue";
import type { GarageAPI } from "~/lib/api/classes/garage";

type ReadMeters = GarageAPI["meters"];
const meterSource: InjectionKey<ReadMeters> = Symbol("detail meters");

// Only panels in this mounted item share responses. A consumer aborting its
// selection must not cancel an in-flight request needed by a sibling panel.
export function provideDetailMeters(id: Ref<string>) {
  const { tenant, session, readOnly } = useGarageContext();
  const { garage } = useUserApi();
  const pages = new Map<string, ReturnType<ReadMeters>>();
  let scope = new AbortController();
  function invalidate() {
    pages.clear();
  }
  function dispose() {
    invalidate();
    scope.abort();
    scope = new AbortController();
  }
  watch([tenant, session, readOnly, id], dispose, { flush: "sync" });
  onScopeDispose(dispose);
  onPageRefresh(async () => invalidate());
  const read: ReadMeters = async (group, item, cursor, signal) => {
    if (group !== tenant.value || item !== id.value || !session.value || readOnly.value) {
      return garage.meters(group, item, cursor, signal);
    }
    const key = cursor ?? "";
    const controller = scope;
    let request = pages.get(key);
    if (!request) {
      request = garage.meters(group, item, cursor, controller.signal);
      pages.set(key, request);
    }
    try {
      const result = await request;
      if (result.error || result.data.groupId !== group || result.data.entityId !== item) {
        if (pages.get(key) === request) pages.delete(key);
        return result;
      }
      return { ...result, data: { ...result.data, meters: [...result.data.meters] } };
    } catch (error) {
      if (pages.get(key) === request) pages.delete(key);
      throw error;
    }
  };
  provide(meterSource, read);
  return invalidate;
}

export function useDetailMeters() {
  const { garage } = useUserApi();
  return inject(meterSource, garage.meters.bind(garage));
}
