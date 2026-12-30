<template>
  <Dialog :dialog-id="DialogID.Scanner">
    <!-- On phones the dialog fills the screen so the viewfinder can be large. -->
    <DialogScrollContent
      class="max-sm:my-0 max-sm:min-h-dvh max-sm:max-w-full max-sm:content-start max-sm:p-4 max-sm:pb-[calc(1rem+env(safe-area-inset-bottom,0px))] max-sm:pt-[calc(1rem+env(safe-area-inset-top,0px))] max-sm:[&>button.absolute]:top-[calc(0.75rem+env(safe-area-inset-top,0px))]"
    >
      <DialogHeader>
        <DialogTitle>{{ t(bulkActive ? "scanner.bulk_move.title" : "scanner.title") }}</DialogTitle>
      </DialogHeader>
      <div>
        <div
          v-if="errorMessage"
          class="mb-5 flex items-center gap-2 rounded-md border border-destructive bg-destructive/10 p-4 text-foreground"
          role="alert"
        >
          <MdiAlertCircleOutline class="shrink-0 text-destructive" aria-hidden="true" />
          <span class="min-w-0 grow text-sm font-medium">{{ errorMessage }}</span>
          <Button v-if="cameraFailed" variant="outline" size="sm" class="shrink-0" @click="retryCamera">
            {{ t("scanner.retry") }}
          </Button>
        </div>
        <div v-if="bulkActive" class="mb-4 space-y-3">
          <template v-if="bulkMoving && bulkDestination">
            <p class="font-medium">
              {{
                t("scanner.bulk_move.destination", {
                  name: bulkDestination.name,
                })
              }}
            </p>
            <p class="text-sm">{{ t("scanner.bulk_move.scan_items") }}</p>
            <p role="status">
              {{ t("scanner.bulk_move.count", { count: bulkMoved }) }}
            </p>
          </template>
          <template v-else>
            <p>{{ t("scanner.bulk_move.pick_destination") }}</p>
            <LocationSelector :model-value="bulkSelection" @update:model-value="bulk.selectDestination" />
            <p v-if="bulkDestination" class="font-medium">
              {{
                t("scanner.bulk_move.destination", {
                  name: bulkDestination.name,
                })
              }}
            </p>
          </template>
          <p v-if="bulkBusy || bulkStatus" role="status" class="text-sm">
            {{ bulkBusy ? t("scanner.bulk_move.checking") : bulkStatus }}
          </p>
          <div class="flex flex-wrap gap-2">
            <Button v-if="bulkMoving" variant="outline" :disabled="bulkBusy" @click="bulk.changeDestination">
              {{ t("scanner.bulk_move.change") }}
            </Button>
            <template v-else>
              <Button :disabled="!bulkDestination || bulkBusy" @click="bulk.startMoving">
                {{ t("scanner.bulk_move.start") }}
              </Button>
              <Button v-if="bulkDestination || bulkSelection" variant="outline" @click="bulk.changeDestination">
                {{ t("scanner.bulk_move.rescan") }}
              </Button>
            </template>
            <Button variant="outline" @click="closeDialog(DialogID.Scanner)">
              {{ t("scanner.bulk_move.done") }}
            </Button>
          </div>
        </div>
        <div
          v-if="!bulkActive && detectedBarcode"
          class="mb-5 flex flex-col items-center gap-2 rounded-md border border-accent-foreground bg-accent p-4 text-accent-foreground"
          role="alert"
        >
          <div class="flex">
            <MdiBarcode class="mr-2" />
            <span class="flex-1 text-center text-sm font-medium">
              {{ detectedBarcodeType }}
              {{ $t("scanner.barcode_detected_message") }}:
              <strong>{{ detectedBarcode }}</strong>
            </span>
          </div>

          <div class="flex flex-wrap justify-center gap-2">
            <Button v-if="!draft" :disabled="loading" @click="findInInventory">
              {{ $t("scanner.barcode_find_owned") }}
            </Button>
            <Button :disabled="loading" :variant="draft ? 'default' : 'outline'" @click="handleButtonClick">
              {{ $t("scanner.barcode_fetch_data") }}
            </Button>
          </div>
        </div>
        <div class="relative overflow-hidden rounded-lg">
          <!-- eslint-disable tailwindcss/no-custom-classname -->
          <video
            ref="video"
            class="aspect-video max-sm:aspect-auto block w-full bg-muted object-contain max-sm:h-[65dvh] max-sm:object-cover"
            autoplay
            muted
            playsinline
            poster="data:image/gif,AAAA"
          />
          <!-- eslint-enable tailwindcss/no-custom-classname -->
          <ScannerScanFeedback :video="video" :frame="scanFrame" />
          <Button
            v-if="torchAvailable"
            :variant="torchOn ? 'default' : 'secondary'"
            size="icon"
            class="absolute bottom-3 right-3 size-12 rounded-full"
            :aria-pressed="torchOn"
            :aria-label="torchOn ? t('scanner.torch_off') : t('scanner.torch_on')"
            :title="torchOn ? t('scanner.torch_off') : t('scanner.torch_on')"
            @click="toggleTorch"
          >
            <MdiFlashlight v-if="torchOn" class="size-6" />
            <MdiFlashlightOff v-else class="size-6" />
          </Button>
        </div>
        <div class="mt-4 flex items-stretch gap-2">
          <Select v-model="selectedSource">
            <SelectTrigger class="min-w-0 flex-1" :aria-label="t('scanner.select_video_source')">
              <SelectValue :placeholder="t('scanner.select_video_source')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="source in sources" :key="source.deviceId" :value="source.deviceId">
                {{ source.label }}
              </SelectItem>
            </SelectContent>
          </Select>
          <Button v-if="!bulkActive && !assetScan" variant="outline" class="h-auto shrink-0" @click="openArMode">
            <MdiCameraOutline class="mr-2" />
            {{ t("scanner_ar.ar_mode") }}
          </Button>
        </div>
        <Button
          v-if="!bulkActive && !purpose && !draft && !assetScan && bulkAvailable"
          variant="outline"
          :disabled="bulkBusy"
          class="mt-3 w-full"
          @click="openBulkMove"
        >
          {{ t("scanner.bulk_move.title") }}
        </Button>
        <Button v-if="!bulkActive && !assetScan" variant="outline" class="mt-3 w-full" @click="openBoxFinder">
          <MdiCrosshairsGps class="mr-2" />
          {{ t("box_finder.title") }}
        </Button>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { computed, ref, shallowRef, watch } from "vue";
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from "@/components/ui/dialog";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import { Button } from "@/components/ui/button";
  import LocationSelector from "@/components/Location/Selector.vue";
  import ScannerScanFeedback from "@/components/Scanner/ScanFeedback.vue";
  import MdiBarcode from "~icons/mdi/barcode";
  import MdiAlertCircleOutline from "~icons/mdi/alert-circle-outline";
  import MdiCameraOutline from "~icons/mdi/camera-outline";
  import MdiCrosshairsGps from "~icons/mdi/crosshairs-gps";
  import MdiFlashlight from "~icons/mdi/flashlight";
  import MdiFlashlightOff from "~icons/mdi/flashlight-off";
  import { createScanGuard } from "~~/lib/scan/guard";
  import { useDocumentVisibility } from "@vueuse/core";
  import { isProductFormat, scanDestination, parseAssetId } from "@/lib/scan/classify";
  import { parseScanResult } from "@/composables/utils";
  import type { ScanFrame } from "@/lib/scan/result";
  import { cameraProblem, CameraPlaybackError } from "@/lib/camera/problem";
  import { setTorch, torchSupported, videoTrack } from "@/lib/camera/torch";
  import { scannerCamera } from "@/lib/camera/handoff";
  import { createScanSession } from "@/lib/camera/scan-session";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { parseProductBarcode, type ProductBarcode } from "@/lib/product-barcode";

  const { t } = useI18n();
  const router = useRouter();
  const { activeDialog, openDialog, closeDialog, registerOpenDialogCallback } = useDialog();
  const open = computed(() => activeDialog && activeDialog.value === DialogID.Scanner);

  const sources = ref<MediaDeviceInfo[]>([]);
  const selectedSource = ref<string | null>(null);
  const loading = ref(false);
  const video = ref<HTMLVideoElement>();
  const scanFrame = shallowRef<ScanFrame | null>(null);
  const scan = createScanSession(undefined, { observeEmptyFrames: true });
  let permissionRequest: Promise<void> | undefined;
  let navigationFinished: Promise<void> | undefined;
  let cameraCleanup = Promise.resolve();
  const errorMessage = ref<string | null>(null);
  const detectedBarcode = ref<string>("");
  const detectedBarcodeType = ref<string>("");
  let detected: ProductBarcode | null = null;
  // Who opened the scanner; reset by every open.
  const purpose = ref<"inventory" | "select">();
  const draft = ref(false);
  const assetScan = shallowRef<(rawValue: string, format: string) => void>();
  let onSelect: ((barcode: ProductBarcode) => void) | undefined;
  const torchAvailable = ref(false);
  const torchOn = ref(false);
  const guard = createScanGuard();
  const bulk = useBulkMoveScanner(() => closeDialog(DialogID.Scanner));
  const {
    active: bulkActive,
    available: bulkAvailable,
    busy: bulkBusy,
    destination: bulkDestination,
    moving: bulkMoving,
    moved: bulkMoved,
    selection: bulkSelection,
    status: bulkStatus,
  } = bulk;

  function openBulkMove() {
    dropLookup();
    bulk.begin();
  }

  let desiredTorch = false;
  let torchRequests = Promise.resolve();
  let torchGeneration = 0;

  const resetTorch = () => {
    torchGeneration++;
    desiredTorch = false;
    torchAvailable.value = false;
    torchOn.value = false;
  };

  const applyTorch = (on: boolean) => {
    const track = videoTrack(video.value);
    if (!track) return resetTorch();
    desiredTorch = on;
    const generation = torchGeneration;
    const current = () => torchGeneration === generation && videoTrack(video.value) === track;
    torchRequests = torchRequests.then(async () => {
      if (!current()) return;
      try {
        await setTorch(track, on);
        if (current()) torchOn.value = on;
      } catch (err) {
        console.warn("failed to set the torch", err);
        if (current()) resetTorch();
      }
    });
  };

  const toggleTorch = () => applyTorch(!desiredTorch);

  // A hidden page can lose the torch, so come back with it off.
  const visibility = useDocumentVisibility();
  watch(visibility, state => {
    if (state === "hidden") scanFrame.value = null;
    if (state === "visible" && desiredTorch) void applyTorch(false);
  });

  let permissionGeneration = 0;
  const LAST_USED_DEVICE_ID_KEY = "homebox:lastUsedDeviceId";

  // Whether opening the camera again can help, so there is a button for it.
  const cameraFailed = ref(false);

  /** `asking` is true while the browser is asked whether the page may use a camera. */
  const handleError = (error: unknown, asking = false) => {
    console.error("Scanner error:", error);
    errorMessage.value = t(cameraProblem(error, asking));
    cameraFailed.value = true;
  };

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.Scanner, params => {
      assetScan.value = params?.onAssetScan;
      purpose.value = params?.purpose;
      draft.value = !!params?.draft;
      onSelect = params?.onSelect;
    });
    onUnmounted(cleanup);
  });

  const handleButtonClick = () => {
    if (!detected) return;
    openDialog(DialogID.ProductImport, {
      params: { barcode: detected, draft: draft.value },
    });
  };

  const findInInventory = () => {
    if (!detected) return;
    openDialog(DialogID.ProductFind, { params: { barcode: detected } });
  };

  const handleProduct = (barcode: ProductBarcode) => {
    detected = barcode;
    if (purpose.value === "inventory") return findInInventory();
    if (purpose.value === "select") return onSelect?.(barcode);
    console.info("Barcode detected");
    detectedBarcode.value = barcode.raw;
    detectedBarcodeType.value = barcode.symbology;
  };

  async function leaveFor(to: Parameters<typeof navigateTo>[0]) {
    const done = Promise.withResolvers<void>();
    const from = router.currentRoute.value.fullPath;
    navigationFinished = done.promise;
    closeDialog(DialogID.Scanner);
    try {
      await cameraCleanup;
      if (navigationFinished !== done.promise || open.value || router.currentRoute.value.fullPath !== from) return;
      await scannerCamera.runNavigation(async () => await navigateTo(to));
    } finally {
      if (navigationFinished === done.promise) navigationFinished = undefined;
      done.resolve();
    }
  }

  /** Forgets the lookup in progress: its camera is gone or was swapped. */
  function dropLookup() {
    guard.reset();
    loading.value = false;
  }

  async function handleScan(raw: string, format: string) {
    if (assetScan.value) {
      const callback = assetScan.value;
      closeDialog(DialogID.Scanner);
      callback(raw, format);
      return;
    }
    const isProduct = isProductFormat(format);
    // Someone picking a product barcode, or with a form half filled, stays put:
    // no navigating away, whatever the camera sees.
    if (purpose.value || draft.value) {
      if (isProduct) {
        showProduct(raw, format);
      } else {
        errorMessage.value = t("components.item.product_import.error_invalid_barcode");
        guard.markMissed(raw);
        loading.value = false;
      }
      return;
    }
    if (isProduct) {
      showProduct(raw, format);
      return;
    }
    const url = parseScanResult(raw);
    const own = (raw.startsWith("/") && !raw.startsWith("//")) || url?.origin === window.location.origin;
    if (own || parseAssetId(raw, format)) {
      const path = scanDestination(raw, format, useAppBase());
      if (path) {
        await leaveFor(path);
        return;
      }
    }
    errorMessage.value = t("scanner.no_match");
    guard.markMissed(raw);
    loading.value = false;
  }

  /** Offers, or hands on, a scanned product barcode once its check digit holds. */
  function showProduct(raw: string, format: string, settle = true) {
    if (settle) {
      errorMessage.value = null;
      guard.markMissed(raw);
      loading.value = false;
    }
    const barcode = parseProductBarcode(raw, format);
    if (barcode) handleProduct(barcode);
    else errorMessage.value = t("components.item.product_import.error_invalid_barcode");
  }

  const openArMode = () => leaveFor("/scanner-ar");
  const openBoxFinder = () => leaveFor("/box-finder");

  const startScanner = async () => {
    const generation = ++permissionGeneration;
    const isCurrent = () => open.value && permissionGeneration === generation;
    errorMessage.value = null;
    cameraFailed.value = false;
    await scannerCamera.enter();
    if (!isCurrent()) return;
    if (!(navigator && navigator.mediaDevices && "enumerateDevices" in navigator.mediaDevices)) {
      errorMessage.value = t("scanner.unsupported");
      return;
    }

    try {
      // Request camera permission first
      try {
        const acquisition = navigator.mediaDevices.getUserMedia({ video: true }).then(stream => {
          stream.getTracks().forEach(track => track.stop());
        });
        permissionRequest = acquisition;
        try {
          await acquisition;
        } finally {
          if (permissionRequest === acquisition) permissionRequest = undefined;
        }
        if (!isCurrent()) return;
      } catch (err: unknown) {
        if (!isCurrent()) return;
        handleError(err, true);
        return;
      }

      const devices = (await navigator.mediaDevices.enumerateDevices()).filter(d => d.kind === "videoinput");
      // Closed meanwhile: choosing a camera now would keep the next open from starting it.
      if (!isCurrent()) return;
      sources.value = devices;

      if (devices.length > 0) {
        let lastUsedDeviceId: string | null = null;
        try {
          lastUsedDeviceId = localStorage.getItem(LAST_USED_DEVICE_ID_KEY);
        } catch (e) {
          console.debug("failed to read selected camera", e);
        }

        selectedSource.value = devices[0]!.deviceId;
        for (const device of devices) {
          if (device.deviceId === lastUsedDeviceId) {
            selectedSource.value = device.deviceId;
            break;
          } else if (device.label.toLowerCase().includes("back")) {
            selectedSource.value = device.deviceId;
          }
        }
      } else {
        errorMessage.value = t("scanner.no_sources");
        cameraFailed.value = true;
      }
    } catch (err) {
      if (isCurrent()) handleError(err);
    }
  };

  /** Asks for the camera again, and looks again which ones there are. */
  async function retryCamera() {
    dropLookup();
    await scan.stop();
    scanFrame.value = null;
    resetTorch();
    selectedSource.value = null;
    // The next choice must be seen as a change, also when it is the same camera.
    await nextTick();
    if (open.value) await startScanner();
  }

  const stopScanner = () => {
    permissionGeneration++;
    bulk.stop();
    dropLookup();
    const pending = scan.stop();
    cameraCleanup = scannerCamera.leave(
      Promise.allSettled([pending, permissionRequest]).then(() => {}),
      navigationFinished
    );
    scanFrame.value = null;
    resetTorch();
    sources.value = [];
    selectedSource.value = null;
  };

  watch(
    open,
    async isOpen => {
      if (isOpen) {
        navigationFinished = undefined;
        detectedBarcode.value = "";
        await startScanner();
      } else {
        stopScanner();
      }
    },
    { flush: "sync" }
  );

  watch(selectedSource, async newSource => {
    if (!open.value || !newSource) return;
    dropLookup();
    scan.stop();
    scanFrame.value = null;
    resetTorch();
    if (cameraFailed.value) {
      errorMessage.value = null;
      cameraFailed.value = false;
    }

    try {
      localStorage.setItem(LAST_USED_DEVICE_ID_KEY, newSource);
    } catch (e) {
      console.warn("failed to persist selected camera", e);
    }

    try {
      const constraints = { video: { deviceId: { exact: newSource } } };
      const element = video.value;
      if (!element) return;
      const started = await scan.start(
        constraints,
        element,
        frame => {
          if (!open.value) return;
          if (visibility.value !== "hidden") scanFrame.value = frame;
          const { barcodes } = frame;
          const wasBulkActive = bulkActive.value;
          bulk.observe(barcodes);
          if (wasBulkActive || !barcodes.length) return;
          guard.observe(barcodes.map(b => b.rawValue));
          if (loading.value || !open.value) return;
          // When picking a product barcode, prefer retail formats so an
          // adjacent non-product label does not flash "Invalid barcode".
          const ordered =
            purpose.value || draft.value
              ? [...barcodes].sort((a, b) => Number(isProductFormat(b.format)) - Number(isProductFormat(a.format)))
              : barcodes;
          const next = ordered.find(b => guard.shouldProcess(b.rawValue));
          if (!next) return;
          loading.value = true;
          handleScan(next.rawValue, next.format).catch(error => {
            // The camera is fine: it was the way to what the code stands for.
            console.error("Scanner error:", error);
            errorMessage.value = t("scanner.lookup_failed");
            loading.value = false;
          });
        },
        err => {
          scanFrame.value = null;
          resetTorch();
          handleError(err);
        }
      );
      // The stream is attached and playing now, unless the camera changed meanwhile.
      if (started) torchAvailable.value = torchSupported(videoTrack(video.value));
    } catch (err) {
      // Some browsers ask again for the camera that was chosen.
      handleError(err, !(err instanceof CameraPlaybackError));
    }
  });

  onUnmounted(() => {
    stopScanner();
  });
</script>
