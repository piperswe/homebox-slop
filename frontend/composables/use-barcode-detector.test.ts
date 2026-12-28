import { afterEach, expect, test, vi } from "vitest";
import { effectScope, shallowRef } from "vue";
import { solveHomography, useBarcodeDetector, type Point2D } from "./use-barcode-detector";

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

const source: [Point2D, Point2D, Point2D, Point2D] = [
  { x: 0, y: 0 },
  { x: 250, y: 0 },
  { x: 250, y: 82 },
  { x: 0, y: 82 },
];

test("perspective projection maps all four corners of a non-square card", () => {
  const target: typeof source = [
    { x: 92, y: 146 },
    { x: 290, y: 160 },
    { x: 274, y: 231 },
    { x: 101, y: 218 },
  ];
  const matrix = solveHomography(source, target);
  expect(matrix).not.toBeNull();
  const [a, b, c, d, e, f, g, h] = matrix as [number, number, number, number, number, number, number, number];
  for (const [{ x, y }, destination] of source.map((point, i) => [point, target[i]!] as const)) {
    const z = g * x + h * y + 1;
    expect((a * x + b * y + c) / z).toBeCloseTo(destination.x);
    expect((d * x + e * y + f) / z).toBeCloseTo(destination.y);
  }
});

test("invalid quadrilaterals have no perspective transform", () => {
  expect(solveHomography(source, [source[0], source[2], source[1], source[3]])).toBeNull();
  expect(solveHomography(source, [source[0], source[1], source[1], source[3]])).toBeNull();
  expect(solveHomography(source, [20, 60, 120, 140].map(x => ({ x, y: 30 })) as typeof source)).toBeNull();
  expect(solveHomography(source, [source[0], { x: Infinity, y: 0 }, source[2], source[3]])).toBeNull();
});
