import { useI18n } from "vue-i18n";
import type { EntityOut, EntitySummary } from "~~/lib/api/types/data-contracts";
import { createScanGuard } from "~~/lib/scan/guard";
import type { DetectedBarcode } from "~~/lib/scan/decoder";
import { needsConfirmation } from "~~/lib/scan/classify";
import {
  bulkMoveLabel,
  moveRequestSignal,
  readMoveEntity,
  resolveMoveLabel,
  validMoveEntity,
} from "~~/lib/scan/bulk-move";
import { itemWrites } from "~~/lib/serial-queue";
import { normalizeAssetId } from "~~/lib/box-finder/target";
import { toast } from "~/components/ui/sonner";

export function useBulkMoveScanner(onInvalidated: () => void) {
  const { t } = useI18n();
  const route = useRoute();
  const prefs = useViewPreferences();
  const auth = useAuthContext();
  const { readOnly } = useConnectivity();
  const base = useAppBase();
  const collection = () => prefs.value.collectionId || auth.user?.defaultGroupId;
  const editRoute = computed(() => /^\/(item|location)\/[^/]+\/edit\/?$/i.test(route.path));
  const available = computed(() => !readOnly.value && !editRoute.value && !!collection());
  const active = ref(false);
  const moving = ref(false);
  const destination = shallowRef<EntityOut | null>(null);
  const selection = shallowRef<EntitySummary | null>(null);
  const moved = ref(0);
  const status = ref("");
  const looking = ref(false);
  const writing = ref(false);
  const busy = computed(() => looking.value || writing.value);
  const guard = createScanGuard();
  const seenMoves = new Set<string>();
  let generation = 0;
  let inventory:
    | {
        tenant: string;
        owner: string;
        session: string;
        api: ReturnType<typeof useUserApi>;
      }
    | undefined;
  let dirty = false;
  let visible: string[] = [];
  let held = new Set<string>();
  let previousFrame = new Set<string>();

  const sameInventory = (scope: NonNullable<typeof inventory>) =>
    scope.tenant === collection() && scope.owner === auth.user?.id && scope.session === offlineSession();

  function report(key: string, name = "") {
    status.value = t(`scanner.bulk_move.${key}`, { name });
  }

  function refresh() {
    emitServerEvent(ServerEvent.EntityMutation);
    void runPageRefresh();
  }

  function resetPhase() {
    generation++;
    guard.reset();
    previousFrame.clear();
    held = new Set([...held, ...visible]);
    looking.value = false;
  }

  function stop() {
    const shouldRefresh = dirty && inventory && sameInventory(inventory);
    resetPhase();
    held.clear();
    visible = [];
    active.value = false;
    moving.value = false;
    destination.value = null;
    selection.value = null;
    moved.value = 0;
    dirty = false;
    seenMoves.clear();
    inventory = undefined;
    if (shouldRefresh) refresh();
  }

  function begin() {
    const tenant = collection();
    const owner = auth.user?.id;
    if (!available.value || !tenant || !owner || writing.value) return;
    resetPhase();
    held.clear();
    visible = [];
    inventory = {
      tenant,
      owner,
      session: offlineSession(),
      api: useUserApi(tenant),
    };
    active.value = true;
    status.value = "";
  }

  function invalidateIfNeeded() {
    if (inventory && (!available.value || !sameInventory(inventory))) {
      onInvalidated();
      toast.info(t("scanner.bulk_move.session_ended"));
    }
  }

  watch([available, collection, () => auth.user?.id], invalidateIfNeeded, {
    flush: "sync",
  });
  onMounted(() => window.addEventListener("storage", invalidateIfNeeded));
  onBeforeUnmount(() => {
    window.removeEventListener("storage", invalidateIfNeeded);
    stop();
  });

  function changeDestination() {
    resetPhase();
    moving.value = false;
    destination.value = null;
    selection.value = null;
    moved.value = 0;
    seenMoves.clear();
    status.value = "";
  }

  function startMoving() {
    if (!destination.value || busy.value) return;
    resetPhase();
    moving.value = true;
    status.value = "";
  }

  async function selectDestination(value: EntitySummary | null) {
    const scope = inventory;
    if (!scope || writing.value) return;
    changeDestination();
    selection.value = value;
    if (!value) return;
    const ticket = generation;
    looking.value = true;
    try {
      const entity = await readMoveEntity(scope.api, value.id);
      if (ticket !== generation || !sameInventory(scope)) return;
      if (validMoveEntity(entity, true)) destination.value = entity;
      else report("invalid_destination");
    } catch {
      if (ticket === generation) report("lookup_failed");
    } finally {
      if (ticket === generation) {
        looking.value = false;
        if (!destination.value) selection.value = null;
      }
    }
  }

  async function move(entity: EntityOut, scan: DetectedBarcode, label: ReturnType<typeof bulkMoveLabel>) {
    const scope = inventory;
    const target = destination.value;
    if (!scope || !target) return;
    const ticket = generation;
    const sameRound = () => ticket === generation && scope === inventory;
    const canSend = () => sameRound() && sameInventory(scope) && available.value;
    writing.value = true;
    let dispatched = false;
    let outcome:
      "moved" | "already_here" | "invalid_item" | "invalid_destination" | "move_failed" | "unconfirmed" | undefined;
    try {
      outcome = await itemWrites.run(async () => {
        if (!canSend()) return;
        const [current, location] = await Promise.all([
          readMoveEntity(scope.api, entity.id),
          readMoveEntity(scope.api, target.id),
        ]);
        if (!canSend()) return;
        if (!validMoveEntity(location, true)) return "invalid_destination" as const;
        if (
          !validMoveEntity(current, false) ||
          ((label.kind === "asset" || label.kind === "printedAsset") &&
            normalizeAssetId(current.assetId) !== normalizeAssetId(label.id))
        )
          return "invalid_item" as const;
        if (current.parent?.id === target.id) return "already_here" as const;
        dispatched = true;
        const response = await scope.api.items
          .patch(current.id, { id: current.id, parentId: target.id }, moveRequestSignal())
          .catch(() => null);
        if (response && !response.error && response.data?.id === current.id && response.data.parent?.id === target.id) {
          return "moved" as const;
        }
        if (response?.refused) return "move_failed" as const;
        if (!sameInventory(scope)) return "unconfirmed" as const;
        const placement = await readMoveEntity(scope.api, current.id).catch(() => null);
        if (placement?.parent?.id === target.id) return "moved" as const;
        return placement && response && response.status >= 400 && response.status < 500 && !response.networkError
          ? ("move_failed" as const)
          : ("unconfirmed" as const);
      });
    } catch {
      outcome = dispatched ? "unconfirmed" : "move_failed";
    } finally {
      writing.value = false;
    }
    if (!outcome || !sameInventory(scope)) return;
    if (sameRound()) {
      if (outcome === "unconfirmed" && dispatched) dirty = true;
      if (outcome === "moved") {
        seenMoves.add(entity.id);
        moved.value = seenMoves.size;
        dirty = true;
      }
      report(outcome, entity.name);
      guard.markMissed(scan.rawValue);
      if (outcome === "invalid_destination") {
        changeDestination();
        report(outcome, target.name);
      }
    } else if (dispatched) {
      const message = t(`scanner.bulk_move.${outcome}`, { name: entity.name });
      if (outcome === "moved") {
        toast.success(message);
        refresh();
      } else {
        if (outcome === "unconfirmed") refresh();
        toast.error(message);
      }
    }
  }

  function observe(barcodes: DetectedBarcode[]) {
    visible = barcodes.map(barcode => barcode.rawValue);
    if (!active.value) return;
    invalidateIfNeeded();
    if (!active.value) return;
    const payloads = new Set(visible);
    held = new Set([...held].filter(raw => payloads.has(raw)));
    guard.observe(visible);
    const lastFrame = previousFrame;
    previousFrame = payloads;
    if (busy.value || (!moving.value && (destination.value || selection.value))) return;
    const scope = inventory;
    if (!scope) return;
    const origin = window.location.origin;
    const candidates = barcodes
      .filter(b => !held.has(b.rawValue) && guard.shouldProcess(b.rawValue))
      .filter(b => !needsConfirmation(b.format) || lastFrame.has(b.rawValue))
      .map(barcode => ({
        barcode,
        label: bulkMoveLabel(barcode.rawValue, barcode.format, origin, base),
      }));
    const next =
      candidates.find(({ label }) => label.kind === "entity" || label.kind === "asset") ??
      candidates.find(({ label }) => label.kind === "printedAsset") ??
      candidates[0];
    if (!next) return;
    const { barcode, label } = next;
    const ticket = generation;
    looking.value = true;
    void (async () => {
      try {
        const result = await resolveMoveLabel(scope.api, barcode, {
          destination: !moving.value,
          origin,
          base,
        });
        if (ticket !== generation || !sameInventory(scope)) return;
        guard.markMissed(barcode.rawValue);
        if ("reason" in result) {
          report(result.reason === "invalid" ? (moving.value ? "invalid_item" : "invalid_destination") : result.reason);
        } else if (moving.value) {
          await move(result.entity, barcode, label);
        } else {
          destination.value = result.entity;
          status.value = "";
        }
      } catch {
        if (ticket !== generation) return;
        guard.markFailed(barcode.rawValue);
        report("lookup_failed");
      } finally {
        if (ticket === generation) looking.value = false;
      }
    })();
  }

  return {
    available,
    active,
    moving,
    destination,
    selection,
    moved,
    status,
    busy,
    begin,
    stop,
    changeDestination,
    startMoving,
    selectDestination,
    observe,
  };
}
