import { afterEach, describe, expect, test, vi } from "vitest";
import { BarcodeDecoderFatalError, type BarcodeDecoder, type DetectedBarcode } from "../scan/decoder";
import type { ScanFrame } from "../scan/result";
import { CameraPlaybackError } from "./problem";
import { createScanSession } from "./scan-session";

const sample: DetectedBarcode = {
  rawValue: "BOX-128",
  format: "Code128",
  boundingBox: { x: 0, y: 0, width: 100, height: 20 },
  cornerPoints: [
    { x: 0, y: 0 },
    { x: 100, y: 0 },
    { x: 100, y: 20 },
    { x: 0, y: 20 },
  ],
};

function fakeStream() {
  const stop = vi.fn();
  return { stream: { getTracks: () => [{ stop }] } as unknown as MediaStream, stop };
}

function fakeVideo() {
  let resolvePlay: () => void = () => {};
  const video = {
    srcObject: null as MediaStream | null,
    muted: false,
    playsInline: false,
    readyState: 4,
    setAttribute: vi.fn(),
    play: vi.fn(
      () =>
        new Promise<void>(resolve => {
          resolvePlay = resolve;
        })
    ),
    finishPlay: () => resolvePlay(),
  };
  return video;
}

function capturedFrame(barcodes: DetectedBarcode[]): ScanFrame {
  return { width: 640, height: 480, barcodes, unreadable: [] };
}

interface FakeDecoderControl {
  decoder: BarcodeDecoder;
  dispose: ReturnType<typeof vi.fn>;
  resolveReady: () => void;
  rejectReady: (err: unknown) => void;
  nextDecode: (barcodes: DetectedBarcode[]) => void;
  failDecode: (err: unknown) => void;
  decodeCalls: number;
}

function harness(intervalMs = 10, observeEmptyFrames = false) {
  const requests: Array<{ resolve: (s: MediaStream) => void; reject: (e: unknown) => void }> = [];
  const decoders: FakeDecoderControl[] = [];
  const media = {
    getUserMedia: () => new Promise<MediaStream>((resolve, reject) => requests.push({ resolve, reject })),
  };
  const session = createScanSession(
    () => {
      let resolveReady = () => {};
      let rejectReady: (e: unknown) => void = () => {};
      const readyPromise = new Promise<void>((res, rej) => {
        resolveReady = res;
        rejectReady = rej;
      });
      let pendingDecode: { resolve: (frame: ScanFrame | null) => void; reject: (e: unknown) => void } | null = null;
      const dispose = vi.fn();
      const ctrl: FakeDecoderControl = {
        dispose,
        resolveReady,
        rejectReady,
        decodeCalls: 0,
        nextDecode(barcodes) {
          const p = pendingDecode;
          pendingDecode = null;
          p?.resolve(capturedFrame(barcodes));
        },
        failDecode(err) {
          const p = pendingDecode;
          pendingDecode = null;
          p?.reject(err);
        },
        decoder: {
          ready: () => readyPromise,
          decode: () => {
            ctrl.decodeCalls++;
            return new Promise<ScanFrame | null>((res, rej) => {
              pendingDecode = { resolve: res, reject: rej };
            });
          },
          dispose,
        },
      };
      decoders.push(ctrl);
      return ctrl.decoder;
    },
    { intervalMs, media, observeEmptyFrames }
  );
  return { session, requests, decoders };
}

const flush = async () => {
  for (let i = 0; i < 4; i++) await Promise.resolve();
};

afterEach(() => vi.useRealTimers());

describe("createScanSession", () => {
  test("resolves as soon as video plays (before decoder ready) and decodes frames", async () => {
    vi.useFakeTimers();
    const { session, requests, decoders } = harness(20);
    const video = fakeVideo();
    const onDetect = vi.fn();
    const started = session.start({}, video as unknown as HTMLVideoElement, onDetect);

    const cam = fakeStream();
    requests[0]!.resolve(cam.stream);
    await flush();
    video.finishPlay();

    // Resolves even while decoderReady is still pending so torch checks are immediate.
    await expect(started).resolves.toBe(true);
    expect(video.muted).toBe(true);
    expect(video.playsInline).toBe(true);
    expect(video.srcObject).toBe(cam.stream);

    decoders[0]!.resolveReady();
    await vi.advanceTimersByTimeAsync(25);
    expect(decoders[0]!.decodeCalls).toBe(1);
    decoders[0]!.nextDecode([sample]);
    await flush();
    expect(onDetect).toHaveBeenCalledWith(capturedFrame([sample]));

    session.stop();
    expect(cam.stop).toHaveBeenCalled();
    expect(video.srcObject).toBeNull();
    expect(decoders[0]!.dispose).toHaveBeenCalled();
  });

  test.each([true, false])("observes an empty frame only when requested (%s)", async observeEmptyFrames => {
    vi.useFakeTimers();
    const { session, requests, decoders } = harness(10, observeEmptyFrames);
    const video = fakeVideo();
    const onDetect = vi.fn();
    const started = session.start({}, video as unknown as HTMLVideoElement, onDetect);
    requests[0]!.resolve(fakeStream().stream);
    await flush();
    video.finishPlay();
    await started;

    decoders[0]!.resolveReady();
    await vi.advanceTimersByTimeAsync(15);
    decoders[0]!.nextDecode([]);
    await flush();
    expect(onDetect.mock.calls).toEqual(observeEmptyFrames ? [[capturedFrame([])]] : []);
    session.stop();
  });

  test("stops a camera that arrives after the dialog closed", async () => {
    const { session, requests, decoders } = harness();
    const video = fakeVideo();
    const camera = fakeStream();
    const started = session.start({}, video as unknown as HTMLVideoElement, vi.fn());
    session.stop();
    requests[0]!.resolve(camera.stream);
    await expect(started).resolves.toBe(false);
    expect(camera.stop).toHaveBeenCalled();
    expect(decoders[0]!.dispose).toHaveBeenCalled();
  });

  test("keeps the latest camera when requests resolve out of order", async () => {
    const { session, requests, decoders } = harness();
    const video = fakeVideo();
    const older = fakeStream();
    const newer = fakeStream();
    const first = session.start({}, video as unknown as HTMLVideoElement, vi.fn());
    const second = session.start({}, video as unknown as HTMLVideoElement, vi.fn());
    requests[1]!.resolve(newer.stream);
    await flush();
    video.finishPlay();
    requests[0]!.resolve(older.stream);
    await expect(second).resolves.toBe(true);
    await expect(first).resolves.toBe(false);
    expect(older.stop).toHaveBeenCalled();
    expect(newer.stop).not.toHaveBeenCalled();
    expect(decoders[0]!.dispose).toHaveBeenCalled();
    expect(decoders[1]!.dispose).not.toHaveBeenCalled();
  });

  test("shuts down a session overtaken during play and ignores late results", async () => {
    vi.useFakeTimers();
    const { session, requests, decoders } = harness(20);
    const video = fakeVideo();
    const cam = fakeStream();
    const onDetect = vi.fn();
    const started = session.start({}, video as unknown as HTMLVideoElement, onDetect);
    requests[0]!.resolve(cam.stream);
    await flush();
    session.stop();
    video.finishPlay();
    await expect(started).resolves.toBe(false);
    expect(cam.stop).toHaveBeenCalled();
    expect(video.srcObject).toBeNull();

    decoders[0]!.resolveReady();
    await vi.advanceTimersByTimeAsync(50);
    expect(decoders[0]!.decodeCalls).toBe(0);
    expect(onDetect).not.toHaveBeenCalled();
  });

  test("tells a picture that does not start from a camera that is refused", async () => {
    const refusal = Object.assign(new Error("no"), { name: "NotAllowedError" });
    const { session, requests } = harness();
    const video = fakeVideo();
    video.play.mockRejectedValue(refusal);
    const cam = fakeStream();
    const blocked = session.start({}, video as unknown as HTMLVideoElement, vi.fn());
    requests[0]!.resolve(cam.stream);
    const error = await blocked.catch(error => error);
    expect(error).toBeInstanceOf(CameraPlaybackError);
    expect(error).toMatchObject({ name: "NotAllowedError", cause: refusal });
    expect(cam.stop).toHaveBeenCalled();

    const refused = session.start({}, video as unknown as HTMLVideoElement, vi.fn());
    requests[1]!.reject(refusal);
    await expect(refused).rejects.toBe(refusal);
  });

  test("releases the camera and reports fatal decoder errors", async () => {
    vi.useFakeTimers();
    const { session, requests, decoders } = harness(20);
    const video = fakeVideo();
    const cam = fakeStream();
    const onError = vi.fn();
    const started = session.start({}, video as unknown as HTMLVideoElement, vi.fn(), onError);
    requests[0]!.resolve(cam.stream);
    await flush();
    video.finishPlay();
    await expect(started).resolves.toBe(true);

    decoders[0]!.resolveReady();
    await vi.advanceTimersByTimeAsync(25);
    decoders[0]!.failDecode(new BarcodeDecoderFatalError("wasm crashed"));
    await flush();

    expect(onError).toHaveBeenCalledWith(expect.any(BarcodeDecoderFatalError));
    expect(cam.stop).toHaveBeenCalled();
    expect(video.srcObject).toBeNull();
  });

  test("releases the camera when decoder startup fails", async () => {
    const { session, requests, decoders } = harness(20);
    const video = fakeVideo();
    const cam = fakeStream();
    const onError = vi.fn();
    const started = session.start({}, video as unknown as HTMLVideoElement, vi.fn(), onError);
    requests[0]!.resolve(cam.stream);
    await flush();
    video.finishPlay();
    await expect(started).resolves.toBe(true);

    decoders[0]!.rejectReady(new BarcodeDecoderFatalError("wasm 404"));
    await flush();

    expect(onError).toHaveBeenCalledWith(expect.any(BarcodeDecoderFatalError));
    expect(cam.stop).toHaveBeenCalled();
    expect(video.srcObject).toBeNull();
  });

  test("reports a failed camera request only while it is still wanted", async () => {
    const { session, requests } = harness();
    const video = fakeVideo();
    const stale = session.start({}, video as unknown as HTMLVideoElement, vi.fn());
    const current = session.start({}, video as unknown as HTMLVideoElement, vi.fn());
    requests[0]!.reject(new Error("stale"));
    requests[1]!.reject(new Error("busy"));
    await expect(stale).resolves.toBe(false);
    await expect(current).rejects.toThrow("busy");
  });
});
