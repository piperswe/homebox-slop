/**
 * One camera and decode loop at a time for the scanner dialog and inline box
 * camera scan. Opening a camera and attaching it are both slow, so anything
 * overtaken by a later start or a stop is shut down instead of being left
 * running.
 */
import { acquireBarcodeDecoder, BarcodeDecoderFatalError, type BarcodeDecoder } from "../scan/decoder";
import type { ScanFrame } from "../scan/result";
import { CameraPlaybackError } from "./problem";
import { acquireStream } from "./stream";

const DEFAULT_INTERVAL = 100;

export interface ScanSessionOptions {
  intervalMs?: number;
  observeEmptyFrames?: boolean;
  media?: Pick<MediaDevices, "getUserMedia">;
}

export function createScanSession(
  createDecoder: () => BarcodeDecoder = acquireBarcodeDecoder,
  options: ScanSessionOptions = {}
) {
  const intervalMs = options.intervalMs ?? DEFAULT_INTERVAL;
  let session = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let decoder: BarcodeDecoder | null = null;
  let stream: MediaStream | null = null;
  let attachedVideo: HTMLVideoElement | null = null;
  const pendingCameras = new Set<Promise<MediaStream | null>>();

  function stop() {
    session++;
    clearTimeout(timer);
    timer = undefined;
    decoder?.dispose();
    decoder = null;
    stream?.getTracks().forEach(t => t.stop());
    stream = null;
    if (attachedVideo) {
      attachedVideo.srcObject = null;
      attachedVideo = null;
    }
    if (pendingCameras.size) return Promise.allSettled([...pendingCameras]).then(() => {});
  }

  async function runLoop(
    mine: number,
    video: HTMLVideoElement,
    activeDecoder: BarcodeDecoder,
    decoderReady: Promise<void>,
    onDetect: (frame: ScanFrame) => void,
    onError?: (error: unknown) => void
  ) {
    try {
      await decoderReady;
    } catch (error) {
      if (session !== mine) return;
      stop();
      onError?.(error);
      return;
    }

    const tick = () => {
      if (session !== mine) return;
      timer = setTimeout(async () => {
        if (session !== mine) return;
        try {
          if (video.readyState >= 2) {
            const frame = await activeDecoder.decode(video);
            if (session !== mine) return;
            if (frame && (frame.barcodes.length > 0 || options.observeEmptyFrames)) onDetect(frame);
          }
        } catch (error) {
          if (session !== mine) return;
          if (error instanceof BarcodeDecoderFatalError) {
            stop();
            onError?.(error);
            return;
          }
          console.debug("[scanner] frame skipped", error);
        }
        if (session === mine) tick();
      }, intervalMs);
    };

    if (session === mine) tick();
  }

  /**
   * Starts the camera preview and decode loop. Resolves `true` as soon as video
   * is playing (without waiting for WASM warm-up so torch detection is immediate),
   * or `false` if a later `start()` or `stop()` took over.
   */
  async function start(
    constraints: MediaStreamConstraints,
    video: HTMLVideoElement,
    onDetect: (frame: ScanFrame) => void,
    onError?: (error: unknown) => void
  ): Promise<boolean> {
    stop();
    const mine = session;
    const isCurrent = () => session === mine;

    const nextDecoder = createDecoder();
    decoder = nextDecoder;
    // Warm up WASM in parallel with camera acquisition; attach a no-op handler
    // so a failure during permission prompt is never an unhandled rejection.
    const decoderReady = nextDecoder.ready();
    decoderReady.catch(() => {});

    let acquired: MediaStream | null = null;
    try {
      const acquisition = acquireStream(constraints, isCurrent, options.media);
      pendingCameras.add(acquisition);
      try {
        acquired = await acquisition;
      } finally {
        pendingCameras.delete(acquisition);
      }
      if (!acquired || !isCurrent()) {
        acquired?.getTracks().forEach(track => track.stop());
        nextDecoder.dispose();
        return false;
      }
      stream = acquired;
      attachedVideo = video;
      // Configure inline autoplay before the source is attached, so WebKit
      // cannot start an implicitly non-inline/unmuted playback attempt.
      video.muted = true;
      video.playsInline = true;
      video.setAttribute?.("playsinline", "true");
      video.srcObject = acquired;
      try {
        await video.play();
      } catch (error) {
        throw new CameraPlaybackError(error);
      }

      if (!isCurrent()) {
        acquired.getTracks().forEach(t => t.stop());
        if (video.srcObject === acquired) video.srcObject = null;
        nextDecoder.dispose();
        return false;
      }

      void runLoop(mine, video, nextDecoder, decoderReady, onDetect, onError);
      return true;
    } catch (error) {
      if (!isCurrent()) {
        acquired?.getTracks().forEach(t => t.stop());
        if (acquired && video.srcObject === acquired) video.srcObject = null;
        nextDecoder.dispose();
        return false;
      }
      stop();
      throw error;
    }
  }

  return { start, stop };
}
