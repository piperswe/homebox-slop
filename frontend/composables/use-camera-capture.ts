import { onScopeDispose, ref, shallowRef, watch } from "vue";
import { acquireStream } from "../lib/camera/stream";

export type CameraStatus =
  "idle" | "starting" | "live" | "interrupted" | "denied" | "unsupported" | "no-camera" | "error";

/** A rear-camera stream kept open between shots. */
export function useCameraCapture() {
  const video = shallowRef<HTMLVideoElement | null>(null);
  const status = ref<CameraStatus>("idle");
  let stream: MediaStream | null = null;
  let attached: HTMLVideoElement | null = null;
  let opening: Promise<void> | undefined;
  let acquiring: Promise<MediaStream | null> | undefined;
  let generation = 0;
  let wanted = false;

  function release() {
    generation++;
    if (attached && stream && attached.srcObject === stream) attached.srcObject = null;
    stream?.getTracks().forEach(track => track.stop());
    stream = null;
    attached = null;
    opening = undefined;
  }

  async function open(element: HTMLVideoElement, current: () => boolean) {
    if (acquiring) await acquiring.catch(() => null);
    if (!current()) return;
    const acquisition = acquireStream(
      {
        video: { facingMode: { ideal: "environment" }, width: { ideal: 1920 }, height: { ideal: 1440 } },
        audio: false,
      },
      current
    );
    acquiring = acquisition;
    let acquired: MediaStream | null;
    try {
      acquired = await acquisition;
    } catch (error) {
      fail(error, current, true);
      return;
    } finally {
      if (acquiring === acquisition) acquiring = undefined;
    }
    if (!acquired || !current()) {
      acquired?.getTracks().forEach(track => track.stop());
      return;
    }

    stream = acquired;
    const track = stream.getVideoTracks()[0];
    if (!track) {
      fail(new Error("camera returned no video track"), current, false);
      return;
    }
    track.onmute = () => {
      if (current()) status.value = "interrupted";
    };
    track.onunmute = () => {
      if (current() && track.readyState === "live") status.value = "live";
    };
    track.onended = () => {
      if (current()) {
        release();
        status.value = "error";
      }
    };

    try {
      element.srcObject = acquired;
      await element.play();
      if (!current()) return;
      if (track.readyState !== "live") {
        release();
        status.value = "error";
      } else {
        status.value = track.muted ? "interrupted" : "live";
      }
    } catch (error) {
      fail(error, current, false);
    }
  }

  function fail(error: unknown, current: () => boolean, permissionStage: boolean) {
    if (!current()) return;
    console.warn("camera unavailable", error);
    release();
    const name = (error as { name?: string })?.name;
    if (permissionStage && (name === "NotAllowedError" || name === "SecurityError")) status.value = "denied";
    else if (permissionStage && (name === "NotFoundError" || name === "OverconstrainedError"))
      status.value = "no-camera";
    else status.value = "error";
  }

  function synchronize() {
    const element = video.value;
    if (!wanted || globalThis.document?.visibilityState === "hidden") return;
    if (!globalThis.navigator?.mediaDevices?.getUserMedia) {
      status.value = "unsupported";
      return;
    }
    if (!element) {
      status.value = "idle";
      return;
    }
    if (attached === element) return opening;
    attached = element;
    const attempt = ++generation;
    status.value = "starting";
    opening = open(element, () => attempt === generation && attached === element);
    return opening;
  }

  function start() {
    wanted = true;
    return synchronize();
  }

  function stop() {
    wanted = false;
    release();
    status.value = "idle";
    return acquiring?.then(
      () => {},
      () => {}
    );
  }

  /** The current frame as a JPEG, or null when there is none to be had. */
  function capture(): Promise<File> | null {
    const element = video.value;
    const track = stream?.getVideoTracks()[0];
    if (!element || !track || track.readyState !== "live" || track.muted) return null;
    if (element.readyState < 2 || !element.videoWidth) return null;

    const canvas = document.createElement("canvas");
    canvas.width = element.videoWidth;
    canvas.height = element.videoHeight;
    const context = canvas.getContext("2d");
    if (!context) return null;
    context.drawImage(element, 0, 0);

    return new Promise((resolve, reject) => {
      canvas.toBlob(
        blob => {
          canvas.width = canvas.height = 0;
          if (!blob) return reject(new Error("could not encode the photo"));
          resolve(new File([blob], `quick-add-${Date.now()}.jpg`, { type: "image/jpeg" }));
        },
        "image/jpeg",
        0.9
      );
    });
  }

  watch(
    video,
    () => {
      release();
      status.value = "idle";
      void synchronize();
    },
    { flush: "sync" }
  );

  // Phones take the camera from a hidden page; give it up and get it back.
  function onVisibility() {
    if (!wanted) return;
    if (document.visibilityState === "hidden") {
      release();
      status.value = "idle";
    } else {
      void synchronize();
    }
  }
  globalThis.document?.addEventListener("visibilitychange", onVisibility);

  onScopeDispose(() => {
    globalThis.document?.removeEventListener("visibilitychange", onVisibility);
    stop();
  });

  return { video, status, start, stop, capture };
}
