import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { CONFIRM_DELAY_MS, createMonitor, OFFLINE_INTERVAL_MS, STALE_PROBE_MS } from "./monitor";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

function monitor(options: { visible?: () => boolean; online?: boolean } = {}) {
  const server = { up: true };
  const probe = vi.fn(async () => server.up);
  const changes: string[] = [];
  const m = createMonitor({
    probe,
    browserOnline: () => options.online ?? true,
    visible: options.visible ?? (() => true),
    onChange: status => changes.push(status),
  });
  return { m, server, probe, changes };
}

describe("connectivity monitor", () => {
  test("confirms a failure shortly before believing it, then notices recovery", async () => {
    const { m, server, probe, changes } = monitor();
    server.up = false;
    await m.check();
    expect(m.status()).toBe("online");

    await vi.advanceTimersByTimeAsync(CONFIRM_DELAY_MS);
    expect(m.status()).toBe("unreachable");

    server.up = true;
    await vi.advanceTimersByTimeAsync(OFFLINE_INTERVAL_MS);
    expect(changes).toEqual(["unreachable", "online"]);
    expect(probe).toHaveBeenCalledTimes(3);
  });

  test("reports a successful probe that did not change the online status", async () => {
    const confirmed = vi.fn();
    const changed = vi.fn();
    const probe = vi.fn<() => Promise<boolean>>().mockResolvedValueOnce(false).mockResolvedValue(true);
    const m = createMonitor({
      probe,
      browserOnline: () => true,
      visible: () => false,
      onChange: changed,
      onConfirmedOnline: confirmed,
    });

    await m.check();
    expect(confirmed).not.toHaveBeenCalled();
    await m.check();
    expect(confirmed).toHaveBeenCalledTimes(1);
    expect(changed).not.toHaveBeenCalled();
    expect(m.status()).toBe("online");
  });

  test("tells a network that is back from a routine probe, also when one was already running", async () => {
    const confirmed = vi.fn();
    const probe = vi.fn<() => Promise<boolean>>().mockResolvedValue(true);
    const m = createMonitor({
      probe,
      browserOnline: () => true,
      visible: () => false,
      onChange: () => {},
      onConfirmedOnline: confirmed,
    });
    await m.check();
    expect(confirmed).toHaveBeenLastCalledWith(false);

    const running = m.check();
    m.browserChanged(true);
    await running;
    expect(probe).toHaveBeenCalledTimes(2);
    expect(confirmed).toHaveBeenLastCalledWith(true);
    await m.check();
    expect(confirmed).toHaveBeenLastCalledWith(false);

    // A probe that fails first does not use it up.
    probe.mockResolvedValueOnce(false);
    m.browserChanged(true);
    await m.check();
    expect(confirmed).toHaveBeenCalledTimes(3);
    await m.check();
    expect(confirmed).toHaveBeenLastCalledWith(true);
  });

  test("reports only once that the browser is back online", async () => {
    const confirmed = vi.fn();
    const changed = vi.fn();
    const m = createMonitor({
      probe: async () => true,
      browserOnline: () => true,
      visible: () => false,
      onChange: changed,
      onConfirmedOnline: confirmed,
    });
    m.browserChanged(false);
    m.browserChanged(true);
    expect(changed).toHaveBeenLastCalledWith("online", "offline", false);
    await m.check();
    expect(confirmed.mock.calls).toEqual([[false]]);
  });

  test("tells an answer to an ordinary request from a probe", async () => {
    const changed = vi.fn();
    const probe = vi.fn<() => Promise<boolean>>().mockResolvedValue(true);
    const m = createMonitor({
      probe,
      browserOnline: () => true,
      visible: () => false,
      startUnreachable: true,
      onChange: changed,
    });
    m.reportSuccess();
    expect(changed).toHaveBeenLastCalledWith("online", "unreachable", true);
    m.browserChanged(false);
    await m.check();
    expect(changed).toHaveBeenLastCalledWith("online", "offline", false);
  });

  test("shares one probe between concurrent callers", async () => {
    const { m, probe } = monitor();
    await Promise.all([m.check(), m.check()]);
    m.reportFailure();
    await m.check();
    expect(probe).toHaveBeenCalledTimes(2);
  });

  test("does not probe in the background", async () => {
    let visible = false;
    const { m, probe } = monitor({ visible: () => visible });
    await m.check();
    await vi.advanceTimersByTimeAsync(600_000);
    expect(probe).toHaveBeenCalledTimes(1);

    visible = true;
    m.visibilityChanged();
    expect(probe).toHaveBeenCalledTimes(2);
  });

  test("ignores probes starved by an upload", async () => {
    const { m, server } = monitor();
    server.up = false;
    m.uploadStarted();
    await m.check();
    await m.check();
    expect(m.status()).toBe("online");
  });

  test("refuses at once on old news, and looks again", async () => {
    const { m, server, probe } = monitor();
    server.up = false;
    await m.check();
    await m.check();
    expect(m.writesBlocked()).toBe(true);
    const probes = probe.mock.calls.length;

    server.up = true;
    vi.setSystemTime(Date.now() + STALE_PROBE_MS + 1);
    // This attempt is still refused; it only sets off another look.
    expect(m.writesBlocked()).toBe(true);
    expect(probe).toHaveBeenCalledTimes(probes + 1);
    await vi.advanceTimersByTimeAsync(0);
    expect(m.writesBlocked()).toBe(false);
  });

  test("refuses at once with no network", async () => {
    const { m, probe } = monitor({ online: false });
    expect(m.writesBlocked()).toBe(true);
    expect(probe).not.toHaveBeenCalled();
  });
});
