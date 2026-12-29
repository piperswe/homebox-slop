import { onScopeDispose, ref, shallowRef, watch, type Ref } from "vue";
import { useDocumentVisibility } from "@vueuse/core";
import { setTorch as applyTorch, torchSupported } from "../lib/camera/torch";
import { acquireBarcodeDecoder, BarcodeDecoderFatalError, type BarcodeDecoder } from "../lib/scan/decoder";
import { acquireStream } from "../lib/camera/stream";
import type { ScanFrame } from "../lib/scan/result";

/** Minimum time between frames sent to the shared WASM worker. */
const SCAN_INTERVAL = 100;

/**
 * Rear camera with continuous barcode decoding and, where offered, the torch.
 * `onRelease` runs while the old camera is still open, to end anything using it.
 */
export function useBoxCamera(
  videoRef: Ref<HTMLVideoElement | undefined>,
  onCodes: (values: string[]) => void,
  onRelease: () => void
) {
  const error = ref<string | null>(null);
  const isStarting = ref(false);
  const isScanning = ref(false);
  const hasTorch = ref(false);
  const scanFrame = shallowRef<ScanFrame | null>(null);
  const canSwitch = ref(false);

  let stream: MediaStream | null = null;
  let attached: HTMLVideoElement | undefined;
  let acquiring: Promise<MediaStream | null> | undefined;
  let opening: Promise<void> | undefined;
  let wanted = false;
  let decoder: BarcodeDecoder | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let session = 0;
  let cameras: MediaDeviceInfo[] = [];
  let deviceId: string | null = null;
  let observedDeviceId: string | null = null;
  const visibility = useDocumentVisibility();

  function release() {
    onRelease();
    clearTimeout(timer);
    timer = undefined;
    isStarting.value = false;
    isScanning.value = false;
    scanFrame.value = null;
    hasTorch.value = false;
    decoder?.dispose();
    decoder = null;
    if (attached && stream && attached.srcObject === stream) attached.srcObject = null;
    // Stopping the track also turns the torch off.
    stream?.getTracks().forEach(track => track.stop());
    stream = null;
    attached = undefined;
    opening = undefined;
  }

  /** Resolves once a request the browser is still answering has been given up too. */
  function stop() {
    wanted = false;
    session++;
    release();
    return acquiring?.then(
      () => {},
      () => {}
    );
  }

  function loop(mine: number, video: HTMLVideoElement) {
    timer = setTimeout(async () => {
      if (mine !== session || !decoder) return;
      try {
        if (video.readyState >= 2) {
          const frame = await decoder.decode(video);
          if (mine !== session) return;
          if (frame) {
            scanFrame.value = frame;
            if (frame.barcodes.length > 0) onCodes(frame.barcodes.map(b => b.rawValue));
          }
        }
      } catch (e) {
        if (mine !== session) return;
        if (e instanceof BarcodeDecoderFatalError) {
          console.error("[box-finder] barcode decoder failed", e);
          release();
          error.value = "scanner.error";
          return;
        }
        console.debug("[box-finder] frame skipped", e);
      }
      if (mine === session) loop(mine, video);
    }, SCAN_INTERVAL);
  }

  function cameraFailure(errorValue: unknown, current: () => boolean, permissionStage: boolean) {
    if (!current()) return;
    console.error("[box-finder] camera failed", errorValue);
    release();
    deviceId = null;
    const name = (errorValue as { name?: string })?.name;
    error.value =
      permissionStage && (name === "NotAllowedError" || name === "SecurityError")
        ? "scanner.permission_denied"
        : "scanner.error";
  }

  async function open(video: HTMLVideoElement, mine: number) {
    const current = () => mine === session && attached === video;
    if (acquiring) await acquiring.catch(() => null);
    if (!current()) return;

    let nextDecoder: BarcodeDecoder;
    try {
      nextDecoder = acquireBarcodeDecoder();
    } catch (errorValue) {
      cameraFailure(errorValue, current, false);
      return;
    }
    decoder = nextDecoder;
    const decoderReady = nextDecoder.ready();
    decoderReady.catch(() => {});

    const pending = acquireStream(
      {
        video: {
          ...(deviceId ? { deviceId: { exact: deviceId } } : { facingMode: { ideal: "environment" } }),
          width: { ideal: 1920 },
          height: { ideal: 1080 },
        },
      },
      current
    );
    acquiring = pending;
    let acquired: MediaStream | null;
    try {
      acquired = await pending;
    } catch (errorValue) {
      cameraFailure(errorValue, current, true);
      return;
    } finally {
      if (acquiring === pending) acquiring = undefined;
    }
    if (!acquired || !current()) {
      acquired?.getTracks().forEach(track => track.stop());
      return;
    }
    stream = acquired;

    try {
      video.srcObject = acquired;
      await video.play();
      if (!current()) return;
      const track = acquired.getVideoTracks()[0];
      if (track) observedDeviceId = track.getSettings().deviceId ?? deviceId;
      hasTorch.value = torchSupported(track);

      const devices = await navigator.mediaDevices.enumerateDevices();
      if (!current()) return;
      cameras = devices.filter(device => device.kind === "videoinput");
      canSwitch.value = cameras.length > 1;

      await decoderReady;
      if (!current()) return;
      isStarting.value = false;
      isScanning.value = true;
      loop(mine, video);
    } catch (errorValue) {
      cameraFailure(errorValue, current, false);
    }
  }

  function synchronize(force = false) {
    const video = videoRef.value;
    if (!wanted || !video || visibility.value === "hidden") return;
    if (!force && attached === video) return opening;
    const mine = ++session;
    release();
    error.value = null;
    if (!navigator.mediaDevices?.getUserMedia) {
      error.value = "scanner.unsupported";
      return;
    }

    attached = video;
    isStarting.value = true;
    opening = open(video, mine);
    return opening;
  }

  function start() {
    wanted = true;
    return synchronize();
  }

  function switchCamera() {
    if (cameras.length < 2) return;
    const index = cameras.findIndex(camera => camera.deviceId === (deviceId ?? observedDeviceId));
    deviceId = cameras[(index + 1) % cameras.length]!.deviceId;
    return synchronize(true);
  }

  async function setTorch(on: boolean) {
    const track = stream?.getVideoTracks()[0];
    if (!track || !hasTorch.value) return;
    try {
      await applyTorch(track, on);
    } catch (e) {
      console.debug("[box-finder] torch unavailable", e);
    }
  }

  watch(
    videoRef,
    () => {
      session++;
      release();
      void synchronize();
    },
    { flush: "sync" }
  );
  watch(visibility, value => {
    if (value === "hidden") {
      session++;
      release();
    } else {
      void synchronize();
    }
  });

  onScopeDispose(() => void stop());

  return { error, isStarting, isScanning, scanFrame, hasTorch, canSwitch, start, stop, switchCamera, setTorch };
}
