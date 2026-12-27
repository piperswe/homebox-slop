import { afterEach, expect, test, vi } from "vitest";
import { effectScope, shallowRef } from "vue";
import { useBarcodeDetector } from "./use-barcode-detector";

const { acquireBarcodeDecoder } = vi.hoisted(() => ({ acquireBarcodeDecoder: vi.fn() }));
vi.mock("~~/lib/scan/decoder", () => ({
  acquireBarcodeDecoder,
  BarcodeDecoderFatalError: class extends Error {},
}));

function fakeCamera(deviceId: string) {
  const track = {
    stop: vi.fn(),
    getSettings: () => ({ deviceId }),
    getCapabilities: () => ({}),
  };
  const stream = { getTracks: () => [track], getVideoTracks: () => [track] };
  return { track, stream };
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

test("a failed AR camera switch releases the new track and decoder before retry", async () => {
  const first = fakeCamera("back");
  const second = fakeCamera("front");
  const retry = fakeCamera("back");
  const dispose = vi.fn();
  acquireBarcodeDecoder.mockImplementation(() => ({
    ready: async () => {},
    decode: async () => null,
    dispose,
  }));
  const getUserMedia = vi
    .fn()
    .mockResolvedValueOnce(first.stream)
    .mockResolvedValueOnce(second.stream)
    .mockResolvedValueOnce(retry.stream);
  vi.stubGlobal("navigator", {
    mediaDevices: {
      getUserMedia,
      enumerateDevices: async () => [
        { kind: "videoinput", deviceId: "back" },
        { kind: "videoinput", deviceId: "front" },
      ],
    },
  });
  vi.stubGlobal("requestAnimationFrame", vi.fn());
  const video = {
    setAttribute: vi.fn(),
    srcObject: null,
    readyState: 0,
    play: vi
      .fn()
      .mockResolvedValueOnce(undefined)
      .mockRejectedValueOnce(new Error("play blocked"))
      .mockResolvedValueOnce(undefined),
  };
  const scope = effectScope();
  const camera = scope.run(() => useBarcodeDetector(shallowRef(video as unknown as HTMLVideoElement)))!;
  try {
    await camera.startCamera();
    expect(camera.isScanning.value).toBe(true);
    await camera.switchCamera();
    expect(first.track.stop).toHaveBeenCalledOnce();
    expect(second.track.stop).toHaveBeenCalledOnce();
    expect(dispose).toHaveBeenCalledOnce();
    expect(video.srcObject).toBeNull();
    expect(camera.error.value).toBe("scanner.error");
    expect(camera.isScanning.value).toBe(false);
    await camera.startCamera();
    expect(camera.error.value).toBeNull();
    expect(camera.isScanning.value).toBe(true);
    expect(video.srcObject).toBe(retry.stream);
  } finally {
    camera.stopCamera();
    scope.stop();
  }
});
