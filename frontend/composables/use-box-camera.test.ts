import { afterEach, expect, it, vi } from "vitest";
import { effectScope, shallowRef } from "vue";
import { useBoxCamera } from "./use-box-camera";

vi.mock("../lib/scan/decoder", () => ({
  BarcodeDecoderFatalError: class extends Error {},
  acquireBarcodeDecoder: () => ({
    ready: async () => {},
    decode: async () => null,
    dispose: () => {},
  }),
}));

function video(play = async () => {}) {
  return { srcObject: null, play } as unknown as HTMLVideoElement;
}

function stream(deviceId?: string) {
  const track = { stop: vi.fn(), getSettings: () => ({ deviceId }) };
  return { track, media: { getTracks: () => [track], getVideoTracks: () => [track] } as unknown as MediaStream };
}

const scopes: ReturnType<typeof effectScope>[] = [];
function setup(getUserMedia: (constraints: MediaStreamConstraints) => Promise<MediaStream>) {
  vi.stubGlobal("navigator", {
    mediaDevices: {
      getUserMedia,
      enumerateDevices: async () => ["a", "b", "c"].map(deviceId => ({ deviceId, kind: "videoinput" })),
    },
  });
  const target = shallowRef<HTMLVideoElement>();
  const scope = effectScope();
  scopes.push(scope);
  return { camera: scope.run(() => useBoxCamera(target, vi.fn(), vi.fn()))!, target };
}

afterEach(() => {
  for (const scope of scopes.splice(0)) scope.stop();
  vi.unstubAllGlobals();
});

it("does not acquire before there is a video and discards the old playback after replacement", async () => {
  const first = stream("a");
  const second = stream("b");
  const acquire = vi.fn().mockResolvedValueOnce(first.media).mockResolvedValueOnce(second.media);
  const { camera, target } = setup(acquire);
  await camera.start();
  expect(acquire).not.toHaveBeenCalled();

  const playback = Promise.withResolvers<void>();
  const original = video(() => playback.promise);
  target.value = original;
  await vi.waitFor(() => expect(original.srcObject).toBe(first.media));
  const replacement = video();
  target.value = replacement;
  await vi.waitFor(() => expect(camera.isScanning.value).toBe(true));
  playback.reject(Object.assign(new Error("old playback blocked"), { name: "NotAllowedError" }));
  await playback.promise.catch(() => {});
  expect(original.srcObject).toBeNull();
  expect(first.track.stop).toHaveBeenCalled();
  expect(replacement.srcObject).toBe(second.media);
  expect(camera.error.value).toBeNull();
});

it("uses the requested device when switching again before the previous camera opens", async () => {
  const first = stream();
  const stale = stream("a");
  const latest = stream("b");
  const pending = Promise.withResolvers<MediaStream>();
  const acquire = vi
    .fn()
    .mockResolvedValueOnce(first.media)
    .mockReturnValueOnce(pending.promise)
    .mockResolvedValueOnce(latest.media);
  const { camera, target } = setup(acquire);
  target.value = video();
  await camera.start();
  expect(camera.canSwitch.value).toBe(true);
  const one = camera.switchCamera();
  const two = camera.switchCamera();
  expect(acquire.mock.calls[1]?.[0].video.deviceId).toEqual({ exact: "a" });
  pending.resolve(stale.media);
  await Promise.all([one, two]);
  expect(acquire.mock.calls[2]?.[0].video.deviceId).toEqual({ exact: "b" });
  expect(stale.track.stop).toHaveBeenCalled();
  expect(target.value.srcObject).toBe(latest.media);
});

it("reports an autoplay rejection as playback failure", async () => {
  const cameraStream = stream();
  const { camera, target } = setup(async () => cameraStream.media);
  target.value = video(async () => {
    throw Object.assign(new Error("autoplay blocked"), { name: "NotAllowedError" });
  });
  await camera.start();
  expect(camera.error.value).toBe("scanner.playback_blocked");
  expect(cameraStream.track.stop).toHaveBeenCalled();
});

it.each(["NotAllowedError", "SecurityError"])("reports acquisition %s as permission denied", async name => {
  const { camera, target } = setup(async () => {
    throw Object.assign(new Error("camera permission denied"), { name });
  });
  target.value = video();
  await camera.start();
  expect(camera.error.value).toBe("scanner.permission_denied");
});

it("reports itself stopped only once a pending camera request has been given up", async () => {
  const late = stream("a");
  const pending = Promise.withResolvers<MediaStream>();
  const { camera, target } = setup(() => pending.promise);
  target.value = video();
  const started = camera.start();
  let stopped = false;
  const stopping = Promise.resolve(camera.stop()).then(() => (stopped = true));
  await new Promise(resolve => setTimeout(resolve));
  // Whoever opens the camera next would otherwise compete with this request for it.
  expect(stopped).toBe(false);
  pending.resolve(late.media);
  await Promise.all([started, stopping]);
  expect(late.track.stop).toHaveBeenCalled();
  expect(target.value.srcObject).toBeNull();
});
